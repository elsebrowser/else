package shadow

import (
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Compose attaches each declarative shadow root to its host and moves the
// host's children into its slots, leaving the tree that is laid out. Run it
// after scripts, which expect the template. A host child without a slot is
// set aside in a template. Children sharing a slot keep their order but lose
// the siblings assigned elsewhere.
func Compose(n *html.Node) {
	if n.DataAtom == atom.Template {
		return
	}
	var root *html.Node
	if CanHost(n) {
		for c := range n.ChildNodes() {
			mode, _ := state.Attr(c, "shadowrootmode")
			if c.DataAtom == atom.Template && c.Namespace == "" && (mode == "open" || mode == "closed") {
				root = c
				break
			}
		}
	}
	if root != nil {
		root.Data, root.DataAtom, root.Attr = state.ShadowRoot, 0, nil
		var light []*html.Node
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c != root {
				n.RemoveChild(c)
				light = append(light, c)
			}
			c = next
		}
		assign(n, root, light)
	}
	for c := range n.ChildNodes() {
		Compose(c)
	}
}
