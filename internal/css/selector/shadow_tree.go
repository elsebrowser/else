package selector

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Tree limits a stylesheet's selectors to the tree that holds it.
type Tree struct {
	queryHost *html.Node
	root      *html.Node                // the shadow root, or nil for the document
	of        map[*html.Node]*html.Node // from a node to its shadow root
	Depth     int                       // how many shadow trees the root is within

	// A selector that reaches into another tree, or out to an ancestor of the
	// host, matches there as that tree's own rules would.
	any   bool
	cross *Tree
}

func NewTree(root *html.Node, of map[*html.Node]*html.Node, depth int) *Tree {
	cross := &Tree{any: true, of: of}
	cross.cross = cross
	return &Tree{root: root, of: of, Depth: depth, cross: cross}
}

// ShadowRoot is nil for document rules, including pages without shadow trees.
func (t *Tree) ShadowRoot() *html.Node {
	if t == nil {
		return nil
	}
	return t.root
}

func (t *Tree) host() *html.Node {
	if t.any || t.root == nil {
		return nil
	}
	if t.queryHost != nil {
		return t.queryHost
	}
	return t.root.Parent
}

// parent skips the slots and roots of other trees. A host seen from inside
// its shadow tree has no parent.
func (t *Tree) parent(n *html.Node) *html.Node {
	if n == t.host() {
		return nil
	}
	if t.queryHost != nil {
		if n.Parent == t.root {
			return t.queryHost
		}
		return n.Parent
	}
	if t.any {
		root := t.of[n]
		for p := n.Parent; p != nil && p != root; p = p.Parent {
			if t.of[p] == root {
				return p
			}
		}
		return nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p == t.root {
			return p.Parent
		}
		if t.of[p] == t.root {
			return p
		}
	}
	return nil
}

// slot finds this tree's slot that holds a node, directly or through the
// slots of the trees around it.
func (t *Tree) slot(n *html.Node) *html.Node {
	if t == nil || t.any || n.Namespace == "" && n.DataAtom == atom.Slot {
		return nil
	}
	for p := n.Parent; state.HasAssignedNodes(p) || p != nil && p.DataAtom == atom.Slot; p = p.Parent {
		if state.HasAssignedNodes(p) && t.of[p] == t.root {
			return p
		}
	}
	return nil
}

// part tests an element against ::part(), whose host is in this tree or is
// the host of it.
func (t *Tree) part(host []compound, want []string, n *html.Node, budget *int) bool {
	value, _ := state.Attr(n, "part")
	names := strings.Fields(value)
	for len(names) > 0 {
		root := t.of[n]
		if root == nil || root.Parent == nil {
			return false
		}
		n = root.Parent
		if t.of[n] == t.root || n == t.host() {
			if n != t.host() && t.root != nil && t.root.Parent != nil && matches(host, t.host(), budget) {
				names = shadow.PartNames(n, names)
				n = t.host()
			}
			for _, name := range want {
				if !slices.Contains(names, name) {
					return false
				}
			}
			return matches(host, n, budget)
		}
		names = shadow.PartNames(n, names)
	}
	return false
}

func (s selector) bindTree(t *Tree) {
	for i := range s.parts {
		p := &s.parts[i]
		for _, host := range p.hosts {
			if host.arg != nil {
				host.arg.bindTree(t.cross)
			}
		}
		// What a part or slot leads to is matched within its own tree, and
		// the relation is followed from this one.
		inside := t
		if p.relation == 'p' || p.relation == 's' {
			inside = t.cross
		}
		p.tree = inside
		for _, test := range p.positions {
			for _, opt := range test.of {
				opt.bindTree(inside)
			}
		}
		for _, fn := range p.functions {
			for _, opt := range fn.options {
				opt.bindTree(inside)
			}
		}
	}
}

// matchesHost tests the host of a tree against one of its :host rules.
func (h hostTest) matchesHost(t *Tree, n *html.Node, budget *int) bool {
	if h.arg == nil {
		return true
	}
	for n != nil && *budget > 0 {
		if h.arg.parts[0].matches(n, budget) {
			return true
		}
		if !h.context {
			break
		}
		next := t.cross.parent(n)
		if root := t.of[n]; next == nil && root != nil {
			next = root.Parent
		}
		n = next
		*budget--
	}
	return false
}

// A shadow host has no features inside its own shadow tree. Only :host
// describes it, alone or beside :has() and the logical selectors that hold
// a :host. The result is 1 for a match, 0 for none and -1 when the compound
// says nothing about the host, which stays unmatched under :not() too.
func (p compound) featureless(n *html.Node, budget *int) int {
	if p.tag != "" || p.universal || p.id != "" || len(p.classes)+len(p.attributes)+len(p.positions)+len(p.states)+len(p.languages)+len(p.directions)+len(p.prefixes)+len(p.headings) > 0 ||
		p.root || p.inactive || p.checked || p.link || p.visited || p.unvisited || p.scoped && p.scope != n {
		return -1
	}
	// A default namespace implies a universal selector, except beside :host alone.
	if p.namespace != nil && len(p.functions) > 0 {
		return -1
	}
	result, defined := 1, len(p.hosts) > 0 || p.scoped
	for _, test := range p.hosts {
		if !test.matchesHost(p.tree, n, budget) {
			result = 0
		}
	}
	for _, fn := range p.functions {
		if fn.name == "has" {
			found := false
			for _, opt := range fn.options {
				if found = relative(opt.parts, n, budget); found {
					break
				}
			}
			if !found {
				result = 0
			}
			continue
		}
		value := -1

		for _, opt := range fn.options {
			v := opt.parts[len(opt.parts)-1].featureless(n, budget)
			if v > 0 && len(opt.parts) > 1 {
				v = 0 // the host has no parent or sibling
			}
			if fn.name != "not" {
				value = max(value, v)
			} else if v > 0 {
				value = 0
				break
			} else if v == 0 {
				value = 1
			}
		}
		if value < 0 {
			return -1
		}
		defined = true
		if value == 0 {
			result = 0
		}
	}
	if !defined {
		return -1
	}
	return result
}
