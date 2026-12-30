// Package testutil provides fixtures shared by the rendering tests.
package testutil

import (
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// SetLineHeight keeps geometry expectations independent of font leading.
func SetLineHeight(root *html.Node) {
	for n := range root.Descendants() {
		if n.DataAtom == atom.Html {
			n.Attr = append(n.Attr, html.Attribute{Key: "style", Val: "line-height:1.5"})
			return
		}
	}
}
