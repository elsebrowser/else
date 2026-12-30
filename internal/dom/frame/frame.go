// Package frame interprets HTML frame sources and origin rules.
package frame

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// IsFrame reports whether an element shows another document. An object does if
// what it names is HTML.
func IsFrame(n *html.Node) bool {
	if n.Namespace != "" {
		return false
	}
	if n.DataAtom != atom.Object {
		return n.DataAtom == atom.Iframe || n.DataAtom == atom.Frame && n.Parent != nil && n.Parent.DataAtom == atom.Frameset
	}
	kind, _ := state.Attr(n, "type")
	if kind = syntax.ASCIILower(strings.TrimSpace(kind)); kind != "" {
		return kind == "text/html" && Source(n) != ""
	}
	u, err := url.Parse(Source(n))
	return err == nil && slices.Contains([]string{".html", ".htm"}, syntax.ASCIILower(path.Ext(u.Path)))
}

// Source is the address of a frame's document, as the page gives it.
func Source(n *html.Node) string {
	key := "src"
	if n.DataAtom == atom.Object {
		key = "data"
	}
	src, _ := state.Attr(n, key)
	return strings.TrimSpace(src)
}

// Srcdoc is the document that an element has in an attribute.
func Srcdoc(n *html.Node) (string, bool) {
	if n.DataAtom != atom.Iframe {
		return "", false
	}
	return state.Attr(n, "srcdoc")
}

// HasDataURL reports whether the document has an opaque data URL. An
// iframe's srcdoc, even an empty one, takes precedence over src.
func HasDataURL(n *html.Node) bool {
	if _, ok := Srcdoc(n); ok {
		return false
	}
	src := Source(n)
	return len(src) >= 5 && strings.EqualFold(src[:5], "data:")
}

// OpaqueOrigin reports whether a frame has an opaque origin.
func OpaqueOrigin(n *html.Node) bool {
	sandbox, ok := state.Attr(n, "sandbox")
	return HasDataURL(n) || ok && n.DataAtom == atom.Iframe && !slices.Contains(strings.Fields(syntax.ASCIILower(sandbox)), "allow-same-origin")
}
