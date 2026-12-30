package state

import (
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Details returns the summary of a details element, which is its first
// summary child or else a default label, and whether the rest is shown.
func Details(n *html.Node) (summary *html.Node, open bool) {
	_, open = Attr(n, "open")
	for child := range n.ChildNodes() {
		if child.DataAtom == atom.Summary {
			return child, open
		}
	}
	return &html.Node{Type: html.TextNode, Data: "Details", Parent: n}, open
}

// DetailsChildren yields the children assigned to the content slot without
// moving the summary or changing the DOM used by selectors.
func DetailsChildren(slot *html.Node) func(func(*html.Node) bool) {
	return func(yield func(*html.Node) bool) {
		summary, _ := Details(slot.Parent)
		for child := range slot.Parent.ChildNodes() {
			if child != summary && !yield(child) {
				return
			}
		}
	}
}
