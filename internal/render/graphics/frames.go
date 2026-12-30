package graphics

import (
	"context"
	"encoding/json"
	"net/url"
	"sync"

	"github.com/elsebrowser/else/internal/dom/document"
	domframe "github.com/elsebrowser/else/internal/dom/frame"
	parser "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/layout"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Offline hosts can render a foreign document without network access or
// shared credentials. Its DOM remains isolated from the parent.
type offlineFrames interface {
	OfflineFrame(*url.URL) bool
	// Within loads what a document at this address asks for.
	Within(*url.URL) Loader
}

func challengeOrigin(r Loader, u *url.URL) bool {
	if policy, ok := r.(interface{ ChallengeOrigin(*url.URL) bool }); ok {
		return policy.ChallengeOrigin(u)
	}
	return weburl.ChallengeHosts(nil).Allows(u)
}

// Only offline fixtures may prepare nested frames. Bound repeated srcdoc and cached documents
// too, since neither necessarily consumes another HTTP request.
func (b *decodeBudget) frames(ctx context.Context, r Loader, p *layout.Prepared) {
	budget := frameBudget{resource.MaxFrameBytes, parser.MaxNodes, 8}
	b.frameChildren(ctx, r, p, &budget)
}

type frameBudget struct {
	bytes        int64
	nodes, slots int
}

func (b *decodeBudget) frameChildren(ctx context.Context, r Loader, p *layout.Prepared, budget *frameBudget) {
	// Keep one parsed child ready. The next srcdoc can be parsed while
	// this child loads resources, without reordering any network requests.
	var pending func()
	flush := func() {
		if pending != nil {
			if ctx.Err() == nil {
				pending()
			}
			pending = nil
		}
	}
	defer flush()
	for n := range p.Page.DOM.Descendants() {
		if ctx.Err() != nil || budget.slots == 0 || budget.bytes <= 0 || budget.nodes <= 0 {
			return
		}
		if !domframe.IsFrame(n) {
			continue
		}
		base := p.Page.BaseURL
		srcdoc, inline := domframe.Srcdoc(n)
		var body []byte
		if n.DataAtom == atom.Iframe && !domframe.OpaqueOrigin(n) && (inline || domframe.Source(n) == "" || domframe.Source(n) == "about:blank") {
			if changed, ok := state.Attr(n, state.FrameMark); ok {
				srcdoc, inline = changed, true
			}
		}
		var fields []string
		foreign := false
		if inline {
			if int64(len(srcdoc)) > budget.bytes || srcdoc == "" {
				continue
			}
			body = []byte(srcdoc)
		} else if domframe.HasDataURL(n) {
			body = content.FrameData(domframe.Source(n), budget.bytes)
			if len(body) == 0 {
				continue
			}
			base = nil
		} else {
			src := domframe.Source(n)
			if src == "" {
				continue
			}
			u := p.Page.Upgrade.Resolve(base, src)
			foreign = !weburl.SameOrigin(p.Page.URL, u)
			local, _ := r.(offlineFrames)
			if foreign && (n.DataAtom != atom.Iframe || !challengeOrigin(r, u) && (local == nil || !local.OfflineFrame(u))) {
				continue
			}
			flush()
			if ctx.Err() != nil || budget.slots <= 0 || budget.bytes <= 0 {
				return
			}
			doc := r.Load(ctx, u, resource.Frame)
			if doc == nil || !weburl.SameOrigin(u, doc.URL) || int64(len(doc.Body)) > budget.bytes {
				continue
			}
			body, base = doc.Body, doc.URL
			fields = doc.Policies
		}
		// A challenge snapshot is rendered with its isolated loader below.
		snapshot := false
		if changed, ok := state.Attr(n, state.FrameMark); ok && !domframe.OpaqueOrigin(n) && int64(len(changed)) <= budget.bytes {
			body, snapshot = []byte(changed), foreign
		}
		budget.slots--
		budget.bytes -= int64(len(body))
		var child document.Page
		var err error
		if pending == nil {
			child, err = parser.ParseAt(body, base)
		} else {
			var parsing sync.WaitGroup
			parsing.Go(func() { child, err = parser.ParseAt(body, base) })
			flush()
			parsing.Wait()
		}
		if err != nil {
			continue
		}
		if p.Page.Upgrade {
			fields = append([]string{"upgrade-insecure-requests"}, fields...)
		}
		child.SetResponsePolicies(fields)
		if snapshot {
			state.RestoreMarks(child.DOM)
		}
		// A frame's margin hints apply to its body even across opaque origins.
		for _, key := range []string{"marginwidth", "marginheight"} {
			if v, ok := state.Attr(n, key); ok {
				child.DOM.Attr = append(child.DOM.Attr, html.Attribute{Key: key, Val: v})
			}
		}
		// So does its colour scheme, as the one that its page prefers.
		state.MarkScheme(child.DOM, p.Styles[n].FrameDark)
		var highlights map[int]json.RawMessage
		if raw, ok := state.Attr(n, state.FrameHighlights); ok && !foreign && !domframe.OpaqueOrigin(n) {
			if err := json.Unmarshal([]byte(raw), &highlights); err != nil {
				return
			}
		}
		i := 0
		for part := range child.DOM.Descendants() {
			if highlights != nil && (part.Type == html.ElementNode || part.Type == html.TextNode) {
				if spans := highlights[i]; len(spans) > 0 {
					part.Attr = append(part.Attr, html.Attribute{Key: state.HighlightMark, Val: string(spans)})
				}
				i++
			}
			budget.nodes--
			if budget.nodes < 0 {
				return
			}
		}
		if inline {
			child.URL = p.Page.URL
		}
		pending = func() {
			r := r
			local, offline := r.(offlineFrames)
			if offline && child.URL != nil {
				r = local.Within(child.URL)
			}
			b.prepareFrame(ctx, r, p, n, &child, foreign && !offline)
			if frame := p.Frames[n]; offline && frame != nil {
				b.frameChildren(ctx, r, frame, budget)
			}
		}
	}
}

type frameAssets interface {
	LoadFrameAsset(context.Context, string, *url.URL, resource.ResourceKind, int) *content.Document
}

// Avoid exposing parent prefetch, decode and cache interfaces to a child.
type isolatedLoader struct {
	assets   frameAssets
	origin   *url.URL
	policies csp.List
}

func (l isolatedLoader) LoadImage(ctx context.Context, u *url.URL, pixels int) *content.Document {
	return l.get(ctx, u, resource.Image, pixels)
}
func (l isolatedLoader) Load(ctx context.Context, u *url.URL, kind resource.ResourceKind) *content.Document {
	return l.get(ctx, u, kind, content.MaxImagePixels)
}
func (l isolatedLoader) get(ctx context.Context, u *url.URL, kind resource.ResourceKind, pixels int) *content.Document {
	switch kind {
	case resource.Image, resource.SharedImage:
		if !l.policies.Load(l.origin, u, "img-src", "default-src") {
			return nil
		}
	case resource.Font:
		if !l.policies.Load(l.origin, u, "font-src", "default-src") {
			return nil
		}
	case resource.Sheet:
		if !l.policies.Load(l.origin, u, "style-src-elem", "style-src", "default-src") {
			return nil
		}
	default:
		return nil
	}
	return l.assets.LoadFrameAsset(ctx, l.origin.String(), u, kind, pixels)
}

func (b *decodeBudget) prepareFrame(ctx context.Context, r Loader, p *layout.Prepared, n *html.Node, child *document.Page, foreign bool) {
	var err error
	// Isolated documents cannot use the parent’s loader or credentials.
	var frame *layout.Prepared
	if assets, ok := r.(frameAssets); ok && foreign && child.URL != nil && !domframe.OpaqueOrigin(n) {
		previous := b.origin
		b.origin = child.URL.Scheme + "://" + child.URL.Host
		defer func() { b.origin = previous }()
		r = isolatedLoader{assets, child.URL, csp.Parse(append(child.ResponsePolicies, child.MetaPolicies...))}
		foreign = false
	}
	if foreign || domframe.OpaqueOrigin(n) {
		frame = &layout.Prepared{Page: child}
	} else {
		frame, _, err = b.prepare(ctx, r, child, 300, false, false, nil)
		if err != nil {
			return
		}
	}
	if p.Frames == nil {
		p.Frames = make(map[*html.Node]*layout.Prepared)
	}
	p.Frames[n] = frame
}
