package selector

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func (s selector) crossesSibling(k int) bool {
	return slices.ContainsFunc(s.parts[k+1:], func(p compound) bool { return p.relation == '+' || p.relation == '~' })
}

// Reach is whether a selector names an attribute, or a class after a dot, and
// whether it can use it to match something outside the element that has it.
func (s selector) Reach(name string) (found, out bool) {
	for k := range s.parts {
		if in, away := s.parts[k].reach(name); in {
			found = true
			out = out || away || s.crossesSibling(k)
		}
	}
	return found, out
}

func (p *compound) reach(name string) (found, out bool) {
	p.arguments(func(opt selector, local bool) {
		if in, away := opt.Reach(name); in {
			found = true
			out = out || away || !local
		}
	})
	return found || p.tests(name), out
}

// tests is whether a compound itself names an attribute, or a class after a dot.
func (p *compound) tests(name string) bool {
	if class, ok := strings.CutPrefix(name, "."); ok {
		return slices.Contains(p.classes, class) || slices.ContainsFunc(p.prefixes, func(start string) bool { return strings.HasPrefix(class, start) })
	}
	return slices.ContainsFunc(p.attributes, func(a attribute) bool { return strings.EqualFold(a.name, name) })
}

func pointed(states []string) bool {
	return slices.Contains(states, "hover") || slices.Contains(states, "active")
}

// ReadsChildren reports selectors whose match on an existing element can
// change when children are inserted below it, including inside :is or :not.
func (s selector) ReadsChildren() (found bool) {
	s.compounds(func(p *compound) {
		found = found || len(p.directions) > 0 || slices.Contains(p.states, "empty") ||
			slices.ContainsFunc(p.functions, func(f selectorFunction) bool { return f.name == "has" })
	})
	return found
}

// UsesDefined includes tests in selector arguments such as :not(:defined).
func (s selector) UsesDefined() (found bool) {
	s.compounds(func(p *compound) { found = found || slices.Contains(p.states, "defined") })
	return found
}

// UsesFocus includes tests inside selector arguments, such as :has(:focus).
func (s selector) UsesFocus() (found bool) {
	s.compounds(func(p *compound) {
		for _, state := range p.states {
			switch state {
			case "focus", "focus-visible", "focus-within":
				found = true
			}
		}
	})
	return found
}

// points reports whether a compound depends on the pointer, and whether it
// does so only for the elements that the pointer is on.
func (p *compound) points() (found, direct bool) {
	found, direct = pointed(p.states), true
	p.arguments(func(opt selector, local bool) {
		for i := range opt.parts {
			if in, own := opt.parts[i].points(); in {
				found = true
				direct = direct && own && local && len(opt.parts) == 1
			}
		}
	})
	return found, direct
}

// PointerParts identifies compounds affected by pointer changes and
// whether testing only the changed elements would miss a match.
func (s selector) PointerParts() (at []int, scan bool) {
	for k := range s.parts {
		if found, direct := s.parts[k].points(); found {
			at = append(at, k)
			scan = scan || !direct
		}
	}
	return at, scan
}

func (s selector) MatchesPart(k int, n *html.Node, budget *int) bool {
	return s.parts[k].matches(n, budget)
}

// PointerSubjects visits possible subjects after a pointer match changes
// at part k. A negative k means the entire selector was tested.
func (s selector) PointerSubjects(k int, n *html.Node, budget *int, visit func(*html.Node)) {
	last := len(s.parts) - 1
	if k < 0 || k == last {
		visit(n)
		return
	}
	if s.crossesSibling(k) && n.Parent != nil {
		n = n.Parent
	}
	for child := range n.Descendants() {
		if s.MatchesPart(last, child, budget) {
			visit(child)
		}
	}
}
