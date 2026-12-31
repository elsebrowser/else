package engine

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	page "github.com/elsebrowser/else/internal/dom/html"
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

// Auxiliary documents share the host's request allowance. Check both ends
// of each transfer before exposing any source to the opener's VM.
type popupLoader struct {
	s        *Session
	origin   *url.URL
	policies csp.List
	delays   map[string]time.Duration
}

func (l popupLoader) Prefetch(context.Context, []resource.Transfer) {}

func (l popupLoader) Load(ctx context.Context, u *url.URL, kind resource.ResourceKind) *content.Document {
	if ctx.Err() != nil || l.s.fetches.remaining <= 0 {
		return nil
	}
	frameSheet := kind == resource.Sheet && l.s.parentLink != nil
	if !weburl.SameOrigin(l.origin, u) && !((kind == resource.Script || frameSheet) && l.s.parentLink.allowsResource(u)) {
		return nil
	}
	if kind == resource.Sheet && !l.policies.Load(l.origin, u, "style-src-elem", "style-src", "default-src") {
		return nil
	}
	l.s.fetches.remaining--
	res := l.s.fetch(protocol.FetchRequest{Method: "GET", URL: u.String(), FrameSheet: frameSheet, Classic: kind == resource.Script, Module: kind == resource.Module})
	if res == nil || res.Status < 200 || res.Status >= 300 || res.Status == 204 || res.Status == 205 {
		return nil
	}
	final, err := url.Parse(res.URL)
	if err != nil || !weburl.SameOrigin(u, final) {
		return nil
	}
	if kind == resource.Frame {
		for _, h := range res.Headers {
			if strings.EqualFold(h[0], "Content-Type") {
				if kind, _ := content.MediaType(h[1]); kind != "text/html" {
					return nil
				}
			}
		}
	}
	if res.DelayMS > 0 && kind == resource.Script {
		l.delays[final.String()] = time.Duration(res.DelayMS) * time.Millisecond
	}
	return &content.Document{URL: final, Body: res.Body, Policies: sentPolicies(res)}
}

func (s *Session) installPopup(ctx context.Context, r *realm, w protocol.Window, d *dom) error {
	if r.parent != nil || r.shared {
		return nil
	}
	vm := r.vm
	if r.popup {
		var frozen []timer
		var since time.Time
		release := vm.FuncOf("releaseDocument", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			switch args[0].String() {
			case "freeze":
				since = s.timers.now()
				for _, t := range s.timers.pending {
					if t.realm == r && t.task == nil {
						frozen = append(frozen, t)
					}
				}
				s.timers.drop(r)
				s.fetches.drop(r)
			case "resume":
				elapsed := s.timers.now().Sub(since)
				for _, t := range frozen {
					t.due = t.due.Add(elapsed)
					s.timers.pending = append(s.timers.pending, t)
				}
				frozen = nil
			case "close":
				frozen = nil
				s.stopWorker(r)
				delete(s.popups, vm)
			}
			return nil, nil
		})
		if err := vm.Global().Set(ctx, "releaseDocument", release); err != nil {
			return err
		}
	}
	// The initial about:blank shares DOM wrappers with its creator (including
	// scoped custom element registries), but has its own globals and timers.
	blank := vm.FuncOf("blankPopup", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		var frame *childPage
		if len(args) > 0 {
			if r.closed || s.fetch == nil {
				return nil, nil
			}
			var err error
			frame, err = s.childPage(ctx, w, args[0].String(), r.modules.policies)
			if err != nil || frame == nil {
				return nil, err
			}
			// A shared DOM cannot enforce a separate realm's Trusted Types policy.
			if len(frame.scripts) == 0 || csp.Parse(frame.window.Policies).RequiresTrustedTypes() {
				return []any{nil, nil, string(frame.doc.Body), nil, frame.window.URL}, nil
			}
		}
		b := &realm{machine: r.machine, vm: r.machine.NewRealm(), popup: true}
		if err := builtin(ctx, b.vm, "limits.js", limitsAPI); err != nil {
			return nil, err
		}
		if err := s.timers.install(ctx, b); err != nil {
			return nil, err
		}
		if w.ScriptRestrictions.DynamicCode || r.modules.policies.RequiresTrustedTypes() || !r.modules.policies.Eval() || frame != nil && !csp.Parse(frame.window.Policies).Eval() {
			if err := builtin(ctx, b.vm, "eval.js", noEval); err != nil {
				return nil, err
			}
		}
		discard := vm.FuncOf("discard", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			s.stopWorker(b)
			return nil, nil
		})
		runScripts := vm.FuncOf("runScripts", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			if f := d.framed[d.node(args[0])]; f != nil {
				f.realm, f.policies = b, r.modules.policies
				if frame != nil {
					f.policies = csp.Parse(frame.window.Policies)
				} else if f.srcdoc {
					root := d.node(args[0])
					meta := csp.Parse(page.MetaPolicies(root))
					if meta.RequiresTrustedTypes() {
						return nil, nil
					}
					f.policies = append(slices.Clone(f.policies), meta...)
					if r.modules.policies.Eval() && !f.policies.Eval() {
						if err := builtin(ctx, b.vm, "eval.js", noEval); err != nil {
							return nil, err
						}
					}
					// Run parser scripts in the live child realm after its styles
					// are ready and before firing the frame's load event. Reuse the
					// parser queue's policy checks and shared script budget.
					var scripts []*html.Node
					for n := range root.Descendants() {
						if n.DataAtom == atom.Script && n.Namespace == "" && len(scripts) < r.modules.remaining {
							scripts = append(scripts, n)
						}
					}
					if len(scripts) > 0 {
						return vm.FuncOf("startSrcdoc", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
							if b.closed || d.frameOf(root) != f {
								return nil, nil
							}
							pending, current := d.writtenScripts, d.script
							d.writtenScripts, scripts = scripts, nil
							defer func() { d.writtenScripts, d.script = pending, current }()
							return nil, r.modules.inserted(ctx, d, s.report, true)
						}), nil
					}
				}
			}
			return nil, nil
		})
		if frame != nil {
			// Install the frame's document and styles before running classic scripts.
			scripts := frame.scripts
			start := vm.FuncOf("startFrame", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
				for _, src := range scripts {
					if !src.Module && !src.ImportMap {
						if err := evaluate(ctx, b.vm, src.Name, src.Code); err != nil {
							s.report(err)
						}
					}
				}
				scripts = nil
				return nil, nil
			})
			return []any{b.vm.Global(), discard, string(frame.doc.Body), start, frame.window.URL, runScripts}, nil
		}
		return []any{b.vm.Global(), discard, nil, nil, nil, runScripts}, nil
	})
	if err := vm.Global().Set(ctx, "blankPopup", blank); err != nil {
		return err
	}
	load := vm.FuncOf("loadPopup", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if s.fetch == nil || r.closed || len(args) != 5 {
			return nil, nil
		}
		// Module evaluation requires a fresh host turn, outside the caller's
		// JavaScript stack. Keep the arguments alive until that turn.
		args = append([]ekuma.Value(nil), args...)
		promise, resolver := vm.NewPromise()
		s.timers.enqueue(r, false, func(ctx context.Context) error {
			current, err := args[4].Invoke(ctx)
			if err != nil {
				return err
			}
			if !current.Bool() {
				return resolver.Resolve(ctx, false)
			}
			ok, err := s.loadPopup(ctx, w, args)
			if err != nil {
				return err
			}
			return resolver.Resolve(ctx, ok)
		})
		return promise, nil
	})
	return vm.Global().Set(ctx, "loadPopup", load)
}

type childPage struct {
	doc     *content.Document
	root    *html.Node
	window  protocol.Window
	scripts []protocol.Script
	loader  popupLoader
}

func (s *Session) childPage(ctx context.Context, w protocol.Window, raw string, policies csp.List) (*childPage, error) {
	origin, _ := url.Parse(w.URL)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !policies.Load(origin, u, "frame-src", "child-src", "default-src") {
		return nil, nil
	}
	loader := popupLoader{s: s, origin: origin, delays: map[string]time.Duration{}}
	doc := loader.Load(ctx, u, resource.Frame)
	if doc == nil || !policies.Load(origin, doc.URL, "frame-src", "child-src", "default-src") {
		return nil, nil
	}
	loader.origin = doc.URL
	loader.policies = csp.Parse(doc.Policies)
	// Sandboxed documents without allow-same-origin have opaque origins.
	for _, policy := range loader.policies {
		if flags, ok := policy["sandbox"]; ok && !slices.ContainsFunc(flags, func(flag string) bool { return strings.EqualFold(flag, "allow-same-origin") }) {
			return nil, nil
		}
	}

	root, err := html.Parse(bytes.NewReader(bytes.TrimPrefix(doc.Body, []byte("\xef\xbb\xbf"))))
	if err != nil {
		return nil, err
	}
	doc.Policies = append(doc.Policies, page.MetaPolicies(root)...)
	loader.policies = csp.Parse(doc.Policies)
	base := page.BaseURL(root, doc.URL)
	child := protocol.Window{
		URL: doc.URL.String(), Base: base.String(), Policies: doc.Policies,
		ChallengeHosts: w.ChallengeHosts, UserAgent: w.UserAgent, TraceAPIs: w.TraceAPIs, TrustedFontsOnly: w.TrustedFontsOnly, ScriptRestrictions: w.ScriptRestrictions, ReducedMotion: w.ReducedMotion, Driver: w.Driver,
		FetchLimit: w.FetchLimit, ImportLimit: w.ImportLimit,
	}
	var scripts []protocol.Script
	if loader.policies.Blocked() == "" {
		err = prepare.Page(ctx, root, child, loader, base, func(string) {}, func(_ context.Context, win protocol.Window, list []protocol.Script, _ int64) error {
			child, scripts = win, list
			return nil
		})
	}
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, prepare.ErrPolicy) {
		child.Policies = append(child.Policies, "script-src 'none'")
	} else if err != nil {
		s.report(err)
	}
	return &childPage{doc, root, child, scripts, loader}, nil
}

func (s *Session) loadPopup(ctx context.Context, w protocol.Window, args []ekuma.Value) (bool, error) {
	p, err := s.childPage(ctx, w, args[0].String(), nil)
	if err != nil || p == nil {
		return false, err
	}
	child, root, doc, scripts, loader := p.window, p.root, p.doc, p.scripts, p.loader
	size, err := args[3].Invoke(ctx, child.URL)
	if err != nil || size.IsNull() {
		return false, err
	}
	for key, dst := range map[string]*int{"width": &child.Width, "height": &child.Height} {
		v, err := size.Get(ctx, key)
		if err != nil {
			return false, err
		}
		*dst = v.Int()
	}
	if s.popups == nil {
		s.popups = make(map[*ekuma.Realm]*realm)
	}
	next := &realm{machine: &s.vm, vm: s.vm.NewRealm(), popup: true}
	for key, value := range map[string]ekuma.Value{"popupContext": args[1], "popupEntry": args[2]} {
		if err := next.vm.Global().Set(ctx, key, value); err != nil {
			return false, err
		}
	}
	d := newDOM(root, child)
	if err := s.install(ctx, next, child, d); err != nil {
		return false, err
	}
	// The host has the opener's policy. Check requests from this module
	// graph against the destination as well, including redirected responses.
	next.modules.fetch = func(req protocol.FetchRequest) *content.FetchResponse {
		allowed := func(raw string) bool {
			u, err := url.Parse(raw)
			return err == nil && weburl.SameOrigin(doc.URL, u) && next.modules.policies.Request(doc.URL, u)
		}
		if next.closed || !allowed(req.URL) {
			return nil
		}
		req.Imports = nil
		res := s.fetch(req)
		if res == nil || !allowed(res.URL) {
			return nil
		}
		return res
	}
	proxy, err := args[1].Get(ctx, "proxy")
	if err != nil {
		return false, err
	}
	if err := next.vm.Global().Set(ctx, "globalThis", proxy); err != nil {
		return false, err
	}
	if err := s.runScripts(ctx, next, d, scripts, loader.delays); err != nil {
		return false, err
	}
	return true, nil
}
