package shadow

import (
	"iter"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// assign distributes the light children of host into the slots of root.
func assign(host, root *html.Node, light []*html.Node) {
	// The first slot of each name takes the children.
	slots := map[string]*html.Node{}
	var find func(*html.Node)
	find = func(parent *html.Node) {
		for c := range parent.ChildNodes() {
			if c.DataAtom == atom.Template {
				continue
			}
			if c.DataAtom == atom.Slot && c.Namespace == "" {
				name, _ := state.Attr(c, "name")
				if slots[name] == nil {
					slots[name] = c
				}
			}
			find(c)
		}
	}
	find(root)
	var rest *html.Node
	filled := map[*html.Node]bool{}
	for _, c := range light {
		if c.Type != html.ElementNode && c.Type != html.TextNode {
			continue
		}
		name, _ := state.Attr(c, "slot")
		slot := slots[name]
		if slot == nil {
			if rest == nil {
				rest = &html.Node{Type: html.ElementNode, Data: "template", DataAtom: atom.Template, Attr: []html.Attribute{state.UnassignedMark}}
				host.AppendChild(rest)
			}
			rest.AppendChild(c)
			continue
		}
		if !filled[slot] {
			filled[slot] = true
			for slot.FirstChild != nil {
				slot.RemoveChild(slot.FirstChild)
			}
			slot.Attr = append(slot.Attr, state.AssignedMark)
		}
		slot.AppendChild(c)
	}
}

// FlattenedNodes yields assigned elements and text in order, expanding
// forwarded slots. An unassigned slot yields nothing.
func FlattenedNodes(slot *html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		var walk func(*html.Node) bool
		walk = func(n *html.Node) bool {
			for c := range n.ChildNodes() {
				if c.DataAtom == atom.Slot && c.Namespace == "" {
					if !walk(c) {
						return false
					}
				} else if (c.Type == html.ElementNode || c.Type == html.TextNode) && !yield(c) {
					return false
				}
			}
			return true
		}
		if state.HasAssignedNodes(slot) {
			walk(slot)
		}
	}
}
