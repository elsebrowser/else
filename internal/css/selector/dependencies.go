package selector

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func (s selector) crossesSibling(k int) bool {
	return slices.ContainsFunc(s.parts[k+1:], func(p compound) bool { return p.relation == '+' || p.relation == '~' })
}

// Anchors records one required key per :has() anchor. An empty key
// permits any element. Keep the arguments to test the edited element.
type Anchors struct {
	keys        map[string][]anchorTest
	Siblings    bool
	AboveParent bool
}

type anchorTest struct {
	arg      *compound
	siblings bool
}

// Reach records simple :has() dependencies. Other outward dependencies
// still require a full pass. Nested arguments cannot use the outer anchor.
func (s selector) Reach(name string, anchors *Anchors) (found, out bool) {
	for k := range s.parts {
		p := &s.parts[k]
		hit := p.tests(name)
		local := hit
		p.arguments(func(opt selector, kind argumentKind) {
			in, away := opt.Reach(name, nil)
			if !in {
				return
			}
			hit = true
			if kind == localArgument && !away {
				local = true
				return
			}
			if kind != relativeArgument || anchors == nil || away || len(opt.parts) != 1 || p.tree != nil {
				out = true
				return
			}
			rel := opt.parts[0].relation
			if rel == '+' || rel == '~' {
				anchors.Siblings = true
				return
			}
			if rel != 0 && rel != '>' {
				out = true
				return
			}
			if anchors.keys == nil {
				anchors.keys = map[string][]anchorTest{}
			}
			key := p.indexKey()
			anchors.keys[key] = append(anchors.keys[key], anchorTest{&opt.parts[0], s.crossesSibling(k)})
			anchors.AboveParent = anchors.AboveParent || rel == 0
		})
		if hit {
			found = true
			if local && s.crossesSibling(k) {
				if anchors == nil || p.tree != nil {
					out = true
				} else {
					anchors.Siblings = true
				}
			}
		}
	}
	return found, out
}

func (a Anchors) Empty() bool { return len(a.keys) == 0 && !a.Siblings }

// Affected reports whether the edit can flip a :has() answer. Only use
// independent tests on one element, reading live classes even when the
// last pass cached them.
func (a Anchors) Affected(key string, anchor, edited, after *html.Node) (affected, siblings bool) {
	for _, test := range a.keys[key] {
		arg := test.arg
		if arg.relation == '>' && anchor != edited.Parent {
			continue
		}
		if !arg.unchanged(edited, after) {
			affected = true
			if test.siblings {
				return true, true
			}
		}
	}
	return affected, false
}

func (p *compound) unchanged(edited, after *html.Node) bool {
	if after == nil || p.tree != nil || p.scoped || len(p.functions)+len(p.positions)+len(p.languages)+len(p.directions)+len(p.states)+len(p.headings) != 0 || p.checked {
		return false
	}
	test := *p
	test.classLists = nil
	// These simple tests never traverse the tree.
	budget := 0
	return test.matches(edited, &budget) == test.matches(after, &budget) && budget == 0
}

// tests is whether a compound itself names an attribute, or a class after a dot.
func (p *compound) tests(name string) bool {
	if name == "checked" && (p.checked || slices.Contains(p.states, "default")) {
		return true
	}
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

// ChildKeys collects possible :has() anchors on the path from a changed
// parent to the document. A true value also covers the anchor's siblings.
// The parent covers positional and sibling changes among its children.
// The caller has already ruled out automatic direction on the path.
func (s selector) ChildKeys(keys map[string]bool) bool {
	for i := range s.parts {
		if !s.parts[i].childKeys(keys, &s.parts[i], s.crossesSibling(i)) {
			return false
		}
	}
	return true
}

func (p *compound) childKeys(keys map[string]bool, anchor *compound, sideways bool) bool {
	if sideways && slices.Contains(p.states, "empty") {
		keys[anchor.indexKey()] = true
	}
	safe := true
	p.arguments(func(opt selector, kind argumentKind) {
		if !safe {
			return
		}
		if kind != relativeArgument {
			// A single compound inside :not(), :is() or :where() tests the
			// same node, so it can use the enclosing compound's anchor key.
			if opt.ReadsChildren() {
				if kind != localArgument || len(opt.parts) != 1 {
					safe = false
					return
				}
				outer := anchor
				if outer.indexKey() == "" {
					outer = &opt.parts[0]
				}
				safe = opt.parts[0].childKeys(keys, outer, sideways)
			}
			return
		}
		first := opt.parts[0].relation
		if first == '+' || first == '~' {
			// A change below a sibling could reach an uncle of the edited node.
			safe = len(opt.parts) == 1 && !opt.ReadsChildren()
			return
		}
		key := anchor.indexKey()
		keys[key] = keys[key] || sideways
	})
	return safe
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
	p.arguments(func(opt selector, kind argumentKind) {
		for i := range opt.parts {
			if in, own := opt.parts[i].points(); in {
				found = true
				direct = direct && own && kind == localArgument && len(opt.parts) == 1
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

// PlaceKeys collects what elements can match differently when the children of
// an element change. Places has those that depend on the elements around them,
// by position or by what they follow. Contents has those that depend on what is
// in them. An empty key stands for any element.
func (s selector) PlaceKeys(places, contents map[string]bool) {
	s.compounds(func(p *compound) {
		if p.relation == '+' || p.relation == '~' || len(p.positions) > 0 {
			places[p.indexKey()] = true
		}
		if len(p.directions) > 0 || slices.Contains(p.states, "empty") ||
			slices.ContainsFunc(p.functions, func(f selectorFunction) bool { return f.name == "has" }) {
			contents[p.indexKey()] = true
		}
	})
}
