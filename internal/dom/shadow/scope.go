package shadow

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Index maps nodes outside the document tree to their shadow roots.
// It returns nil when there are none. The roots themselves
// belong to no tree, so that no selector matches them.
func Index(root *html.Node) map[*html.Node]*html.Node {
	var of map[*html.Node]*html.Node
	nowhere := &html.Node{}
	var walk func(parent, scope *html.Node)
	walk = func(parent, scope *html.Node) {
		for c := range parent.ChildNodes() {
			if c.Type == html.ElementNode && c.Data == state.ShadowRoot {
				if of == nil {
					of = map[*html.Node]*html.Node{}
				}
				of[c] = nowhere
				walk(c, c)
				continue
			}
			if state.IsUnassignedContainer(c) {
				of[c] = nowhere
				walk(c, scope)
				continue
			}
			if scope != nil {
				of[c] = scope
			}
			inner := scope
			if scope != nil && state.HasAssignedNodes(c) {
				inner = of[scope.Parent]
				if inner == nowhere {
					inner = nil
				}
			}
			walk(c, inner)
		}
	}
	walk(root, nil)
	return of
}

// Within lists the trees whose rules can reach an element: its own, that of
// its shadow root, those of the slots it is in and those that know it as a part.
func Within(of map[*html.Node]*html.Node, n *html.Node) []*html.Node {
	trees := []*html.Node{of[n]}
	add := func(root *html.Node) {
		if !slices.Contains(trees, root) {
			trees = append(trees, root)
		}
	}
	if root := state.ShadowRootOf(n); root != nil {
		add(root)
	}
	for p := n.Parent; p != nil && p.DataAtom == atom.Slot; p = p.Parent {
		if state.HasAssignedNodes(p) {
			add(of[p])
		}
	}
	value, _ := state.Attr(n, "part")
	names := strings.Fields(value)
	for root := of[n]; len(names) > 0 && root != nil && root.Parent != nil; root = of[root.Parent] {
		add(of[root.Parent])
		names = PartNames(root.Parent, names)
	}
	return trees
}
