package engine

import (
	"net/url"
	"slices"
	"strings"

	domframe "github.com/elsebrowser/else/internal/dom/frame"
	parser "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// An opaque sandbox may run inline scripts in a separate VM. Never give
// the embedding document a DOM handle, even for a same-site URL.
func (d *dom) sandboxURL(n *html.Node) *url.URL {
	if n.DataAtom != atom.Iframe || !d.opaqueFrame && !domframe.OpaqueOrigin(n) {
		return nil
	}
	if _, ok := domframe.Srcdoc(n); ok {
		return nil
	}
	flags, sandboxed := state.Attr(n, "sandbox")
	if sandboxed && !slices.Contains(strings.Fields(strings.ToLower(flags)), "allow-scripts") {
		return nil
	}
	src := domframe.Source(n)
	if src == "" {
		return nil
	}
	page, _ := url.Parse(d.window.URL)
	if u := d.upgrade.Resolve(d.base, src); u != nil && u.Scheme == "https" && weburl.SameOrigin(page, u) {
		return u
	}
	return nil
}

// frameSource gives the address and any HTML of a frame's document, if the page
// may reach into it.
func (d *dom) frameSource(n *html.Node) any {
	if n.Namespace == "" && n.DataAtom == atom.Frame && domframe.Source(n) == "" {
		return []any{"about:blank", ""}
	}
	if u := d.sandboxURL(n); u != nil {
		return []any{u.String(), nil, true}
	}
	if parser.Drawing(n) && !d.opaqueFrame {
		page, err := url.Parse(d.window.URL)
		if u := d.upgrade.Resolve(d.base, domframe.Source(n)); err == nil && u != nil && u.Scheme == "https" && weburl.SameOrigin(page, u) {
			return []any{u.String(), nil, false, "image/svg+xml"}
		}
		return nil
	}
	if !domframe.IsFrame(n) || domframe.OpaqueOrigin(n) {
		return nil
	}
	if text, ok := domframe.Srcdoc(n); ok {
		return []any{"about:srcdoc", text}
	}
	page, err := url.Parse(d.window.URL)
	src := domframe.Source(n)
	if n.DataAtom == atom.Iframe && (src == "" || src == "about:blank") {
		return []any{"about:blank", ""}
	}
	if err != nil || src == "" {
		return nil
	}
	if strings.HasPrefix(src, "blob:") {
		return []any{src}
	}
	if u := d.upgrade.Resolve(d.base, src); weburl.SameOrigin(page, u) {
		return []any{u.String()}
	} else if n.DataAtom == atom.Iframe && d.window.ChallengeHosts.Allows(u) {
		return []any{u.String(), nil, true}
	} else if u != nil && d.root(n) == d.nodes[1] {
		origin := (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
		d.warn("Cross-origin frame blocked. " + origin + " is outside the iframe allow list (Settings → Additional rules).")
	}
	return nil
}
