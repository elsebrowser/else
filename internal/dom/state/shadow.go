package state

import (
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A composed shadow root stays in the tree as an element with this name,
// which no type selector can spell. It generates no box of its own.
const ShadowRoot = "#shadow-root"

// AssignedMark identifies a slot whose children were assigned from the host's light tree.
// Any other slot keeps its own fallback children.
var AssignedMark = html.Attribute{Namespace: "shadow", Key: "assigned"}

// UnassignedMark identifies the template holding the children of a host that no slot takes. They are never rendered,
// but selectors still see them beside the others.
var UnassignedMark = html.Attribute{Namespace: "shadow", Key: "unassigned"}

// HasAssignedNodes reports whether a slot received light-tree children.
func HasAssignedNodes(n *html.Node) bool {
	return n != nil && n.DataAtom == atom.Slot && len(n.Attr) > 0 && n.Attr[len(n.Attr)-1] == AssignedMark
}

// IsUnassignedContainer reports whether n holds the light-tree children left over after slot assignment.
func IsUnassignedContainer(n *html.Node) bool {
	return n.DataAtom == atom.Template && len(n.Attr) == 1 && n.Attr[0] == UnassignedMark
}

// TreeParent follows the original parent chain through a composed tree.
// Slotted and unassigned children belong to the host. A shadow root and
// its direct children also lead to the host.
func TreeParent(n *html.Node) *html.Node {
	p := n.Parent
	if p == nil || !HasAssignedNodes(p) && !IsUnassignedContainer(p) && p.Data != ShadowRoot {
		return p
	}
	for ; p != nil; p = p.Parent {
		if p.Data == ShadowRoot || IsUnassignedContainer(p) {
			return p.Parent
		}
	}
	return nil
}

// TreeRoot returns the shadow root of the tree that a node in a composed tree
// is from, or nil for the document's.
func TreeRoot(n *html.Node) *html.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Data == ShadowRoot {
			return p
		}
		if HasAssignedNodes(p) {
			root := TreeRoot(p)
			if root == nil {
				return nil
			}
			p = root.Parent
			if p == nil {
				return nil
			}
		}
	}
	return nil
}

// ByID finds SVG elements by their ids.
type ByID map[treeID]*html.Node

type treeID struct {
	root *html.Node
	id   string
}

// SVGByID returns those of a document that have some name, or any for none.
func SVGByID(document *html.Node, name string) ByID {
	ids := ByID{}
	for n := range document.Descendants() {
		if n.Namespace != "svg" || name != "" && n.Data != name {
			continue
		}
		if id, _ := Attr(n, "id"); id != "" {
			for _, key := range [2]treeID{{TreeRoot(n), id}, {document, id}} {
				if ids[key] == nil {
					ids[key] = n
				}
			}
		}
	}
	return ids
}

// For returns the element that an id in the style of a node means: the one in
// its shadow tree, or the first there is.
func (ids ByID) For(n *html.Node, id string, document *html.Node) *html.Node {
	if len(ids) == 0 {
		return nil
	}
	if n != nil {
		if found := ids[treeID{TreeRoot(n), id}]; found != nil {
			return found
		}
	}
	return ids[treeID{document, id}]
}

// ShadowRootOf returns the shadow root attached to an element, if any.
func ShadowRootOf(n *html.Node) *html.Node {
	if c := n.FirstChild; c != nil && c.Data == ShadowRoot && c.Type == html.ElementNode {
		return c
	}
	return nil
}
