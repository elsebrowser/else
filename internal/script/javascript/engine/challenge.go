package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"
	"time"

	domframe "github.com/elsebrowser/else/internal/dom/frame"
	page "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/script/prepare"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A foreign frame has its own VM and DOM. Only the two local endpoints
// know how to deliver a message, always on a later task of the page.
type frameLink struct {
	parent, child     *Session
	node              *html.Node
	src               string
	toParent, toChild ekuma.Value
	markup            string
	opaque            bool
	lastTick          float64
	told              bool            // of a message since its last turn
	pointer           *protocol.Event // what the pointer did that its page is still to hear
	last              framePointer
	size              image.Point // that it is shown at
}

// A frame shares the passage of time with its parent, even if it has
// no callbacks scheduled when a message arrives.
func (l *frameLink) advance(ctx context.Context) error {
	now := l.parent.dom.motion.Now
	if elapsed := now - l.lastTick; elapsed > 0 {
		l.lastTick = now
		return l.child.call(ctx, "animate.js", fmt.Sprintf("host.tickTimeline(%g)", elapsed*1000))
	}
	return nil
}

// runFrames gives each foreign frame with something due a turn of its own, for
// as long as the page's timers go on. It returns how long it is until the next
// is due, or 0 if there is nothing to wait for. A tab that a click in a frame
// opens is noted in the page's turn.
func (s *Session) runFrames(ctx context.Context, event protocol.Event, outer *protocol.Turn) (float64, error) {
	var next float64
	for _, l := range s.dom.challenges {
		if !l.current() {
			continue
		}
		if err := l.advance(ctx); err != nil {
			return 0, err
		}
		q := &l.child.timers
		q.until = s.timers.until
		if !event.Tick {
			q.used = 0
		}
		wake := q.wake(l.child.dom.frames).Seconds()
		if l.pointer != nil {
			l.told = false
			turn, err := l.deliverPointer(ctx)
			if err != nil {
				return 0, err
			}
			if outer.OpenTab == "" {
				outer.OpenTab = turn.OpenTab
			}
			l.snapshot()
			wake = turn.Wake
		} else if l.told || len(l.child.dom.challenges) > 0 || l.child.dom.frames || q.nextDue() == 0 {
			l.told = false
			turn, err := l.child.Turn(ctx, protocol.Event{Tick: true}, nil)
			if err != nil {
				return 0, err
			}
			l.snapshot()
			wake = turn.Wake
		}
		if wake > 0 && (next == 0 || wake < next) {
			next = wake
		}
	}
	return next, nil
}

func (l *frameLink) current() bool {
	d := l.parent.dom
	if d.challenges[l.node] != l || d.root(l.node) != d.nodes[1] || domframe.Source(l.node) != l.src {
		return false
	}
	if l.opaque {
		return d.sandboxURL(l.node) != nil
	}
	return !domframe.OpaqueOrigin(l.node)
}

func (l *frameLink) snapshot() {
	root, from := l.child.dom.snapshot()
	l.child.dom.pointerMarks(from)
	var out bytes.Buffer
	if html.Render(&out, root) == nil && int64(out.Len()) <= resource.MaxFrameBytes {
		l.markup = out.String()
	}
}

func (l *frameLink) endpoint(vm *ekuma.Realm, peer *Session) []any {
	origin, _ := url.Parse(peer.dom.window.URL)
	send := vm.FuncOf("sendMessage", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) != 1 || !l.current() {
			return nil, nil
		}
		text := args[0].String()
		if peer == l.parent {
			l.parent.dom.trace("message from a frame to the page")
		} else {
			l.parent.dom.trace("message from the page to a frame")
		}
		l.parent.timers.enqueue(&l.parent.workers.page, false, func(ctx context.Context) error {
			if !l.current() {
				return nil
			}
			if peer == l.parent {
				_, err := l.toParent.Invoke(ctx, text)
				if err == nil && l.parent.dom.window.LogResponses {
					l.parent.dom.trace("frame postMessage dispatched to parent")
				}
				return err
			}
			l.told = true
			if err := l.advance(ctx); err != nil {
				return err
			}
			if _, err := l.toChild.Invoke(ctx, text); err != nil {
				return err
			}
			if err := peer.timers.run(ctx, &peer.fetches, peer.fetch, peer.report, peer.workerThrew); err != nil {
				return err
			}
			if err := peer.modules.inserted(ctx, peer.dom, peer.report, false); err != nil {
				return err
			}
			if err := peer.animate(ctx); err != nil {
				return err
			}
			l.snapshot()
			return nil
		})
		return nil, nil
	})
	if l.opaque && peer == l.child {
		return []any{"null", send}
	}
	result := []any{location(origin)["origin"], send, l.opaque}
	if peer.dom.opaqueFrame {
		result[0] = "null"
	}
	if peer == l.parent {
		name, _ := state.Attr(l.node, "name")
		result = append(result, name)
	}
	return result
}

func (s *Session) installFrameLink(ctx context.Context, r *realm, d *dom) error {
	vm := r.vm
	loader := s
	if link := s.parentLink; link != nil {
		d.opaqueFrame = link.opaque
		err := vm.Global().Set(ctx, "connectParent", vm.FuncOf("connectParent", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			link.toChild = args[0]
			return link.endpoint(vm, link.parent), nil
		}))
		if err != nil || !link.opaque {
			return err
		}
		// Descendant documents inherit the sandbox. Only the frame loader
		// may request them, using the embedding page's shared fetch budget.
		for loader.parentLink != nil {
			loader = loader.parentLink.parent
		}
	}
	if loader.fetch == nil {
		return nil
	}
	return vm.Global().Set(ctx, "openChallenge", vm.FuncOf("openChallenge", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) != 2 || loader.fetches.remaining <= 0 {
			return nil, nil
		}
		n := d.node(args[0])
		if n == nil || n.DataAtom != atom.Iframe || d.root(n) != d.nodes[1] {
			return nil, nil
		}
		origin, _ := url.Parse(d.window.URL)
		u := d.upgrade.Resolve(d.base, domframe.Source(n))
		opaque := d.sandboxURL(n) != nil
		if d.opaqueFrame {
			if !opaque {
				return nil, nil
			}
			for ancestor := s; ancestor.parentLink != nil; ancestor = ancestor.parentLink.parent {
				if !ancestor.parentLink.current() || ancestor.dom.window.URL == u.String() {
					return nil, nil
				}
			}
		}
		if !opaque && (domframe.OpaqueOrigin(n) || !d.window.ChallengeHosts.Allows(u) || weburl.SameOrigin(origin, u)) {
			return nil, nil
		}
		if !r.modules.policies.Load(origin, u, "frame-src", "child-src", "default-src") {
			d.warn("Cross-origin frame blocked by the page’s Content Security Policy.")
			return nil, nil
		}
		loader.fetches.remaining--
		request := protocol.FetchRequest{Frame: "document", Method: "GET", URL: u.String()}
		if opaque {
			request.Frame = ""
			request.Credentials = "omit"
		}
		resp := loader.fetch(request)
		if resp == nil || resp.Status != 200 {
			d.warn("Cross-origin frame could not load. The request was blocked or did not return HTTP 200.")
			return nil, nil
		}
		if opaque {
			if int64(len(resp.Body)) > resource.MaxFrameBytes {
				return nil, nil
			}
			for _, header := range resp.Headers {
				if strings.EqualFold(header[0], "Content-Type") {
					if mime, _ := content.MediaType(header[1]); mime != "text/html" {
						return nil, nil
					}
				}
			}
		}
		final, err := url.Parse(resp.URL)
		if err != nil || !weburl.SameOrigin(u, final) || !r.modules.policies.Load(origin, final, "frame-src", "child-src", "default-src") {
			d.warn("Cross-origin frame blocked. Its final URL failed the origin or content security checks.")
			return nil, nil
		}
		if d.challenges == nil {
			d.challenges = make(map[*html.Node]*frameLink)
		}
		link := &frameLink{lastTick: d.motion.Now, opaque: opaque, parent: s, node: n, src: domframe.Source(n), toParent: args[1]}
		d.challenges[n] = link
		if err := link.start(ctx, final, resp); err != nil {
			delete(d.challenges, n)
			s.report(err)
			return nil, ctx.Err()
		}
		return link.endpoint(vm, link.child), nil
	}))
}

// Only a non-opaque challenge frame can use the parent's resource exceptions.
// Ordinary popups have no frame link.
func (l *frameLink) allowsResource(target *url.URL) bool {
	return l != nil && !l.opaque && l.parent.dom.window.ChallengeHosts.Allows(target)
}

func (l *frameLink) start(ctx context.Context, u *url.URL, resp *content.FetchResponse) error {
	root, err := html.Parse(bytes.NewReader(resp.Body))
	if err != nil {
		return err
	}
	if err = page.CheckTree(root); err != nil {
		return err
	}
	base := page.BaseURL(root, u)
	fields := append(sentPolicies(resp), page.MetaPolicies(root)...)
	policies := csp.Parse(fields)
	if l.opaque {
		for _, policy := range policies {
			if flags, ok := policy["sandbox"]; ok && !slices.ContainsFunc(flags, func(flag string) bool { return strings.EqualFold(flag, "allow-scripts") }) {
				return fmt.Errorf("frame scripts blocked by sandbox policy")
			}
		}
	}
	child := &Session{parentLink: l, report: l.parent.report, console: l.parent.console}
	l.child = child
	child.fetches.remaining = l.parent.fetches.remaining
	child.fetch = func(q protocol.FetchRequest) *content.FetchResponse {
		target := policies.Upgrade().Resolve(base, q.URL)
		// An opaque child has no ambient authority to use its parent's
		// credentials, storage, or resource loader.
		if l.opaque || !l.current() || q.Cookie != "" || q.Frame != "" {
			return nil
		}
		if !weburl.SameOrigin(u, target) && !((q.Classic || q.FrameSheet) && !q.Module && l.allowsResource(target)) {
			return nil
		}
		if q.FrameSheet {
			if !policies.Load(u, target, "style-src-elem", "style-src", "default-src") {
				return nil
			}
		} else if q.Module || q.Classic {
			if !policies.Request(u, target) {
				return nil
			}
		} else if !policies.Connect(u, target) {
			return nil
		}
		q.URL, q.Frame, q.Imports, q.Credentials, q.Font = target.String(), u.String(), nil, "omit", false
		return l.parent.fetch(q)
	}
	w := protocol.Window{ChallengeHosts: l.parent.dom.window.ChallengeHosts, URL: u.String(), Base: base.String(), UserAgent: l.parent.dom.window.UserAgent, Policies: fields, Width: 300, Height: 150}
	if l.opaque {
		if width, err := l.parent.dom.measure(l.node, "clientWidth"); err == nil {
			w.Width = width.(int)
		}
		if height, err := l.parent.dom.measure(l.node, "clientHeight"); err == nil {
			w.Height = height.(int)
		}
	}
	loader := popupLoader{s: child, origin: u, policies: policies, delays: map[string]time.Duration{}}
	w.ScriptRestrictions = l.parent.dom.window.ScriptRestrictions
	w.TrustedFontsOnly = l.parent.dom.window.TrustedFontsOnly
	w.TraceAPIs = l.parent.dom.window.TraceAPIs
	w.LogResponses = l.parent.dom.window.LogResponses
	var scripts []protocol.Script
	err = prepare.Page(ctx, root, w, loader, base, func(text string) {}, func(_ context.Context, win protocol.Window, list []protocol.Script, _ int64) error {
		w, scripts = win, list
		return nil
	})
	if err != nil {
		return err
	}
	if err = child.start(ctx, scripts, root, w); err != nil {
		return err
	}
	l.snapshot()
	return nil
}
