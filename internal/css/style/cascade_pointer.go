package style

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// pointerRule is a rule that depends on where the pointer is.
type pointerRule struct {
	*cascade.Rule
	at    []int // the compounds that do
	alone bool  // it has no effect on what is in the elements it matches
	// scan is set if only trying every element shows which ones it affects.
	scan bool
}

// Points is whether the pointer can change how the page looks.
func (m *Moving) Points() bool { return len(m.pointerRules()) > 0 }

// UsesFocus reports whether focus can change a rule's matches. A scope's
// boundaries can depend on focus independently of the rule's selector.
func (m *Moving) UsesFocus() bool {
	for i := range m.a.rules {
		if r := &m.a.rules[i]; r.Scoped() || r.UsesFocus() {
			return true
		}
	}
	return false
}

func (m *Moving) pointerRules() []pointerRule {
	if m.pointer != nil {
		return m.pointer
	}
	m.pointer = []pointerRule{}
	for i := range m.a.rules {
		r := pointerRule{Rule: &m.a.rules[i]}
		r.at, r.scan = r.PointerParts()
		if r.at == nil {
			continue
		}
		r.alone = !slices.ContainsFunc(r.Declarations, func(d parser.Declaration) bool { return !m.a.keeps(d.Name) })
		m.pointer = append(m.pointer, r)
	}
	return m.pointer
}

// chain is an element and those around it.
func chain(n *html.Node) (out []*html.Node) {
	for ; n != nil; n = n.Parent {
		if n.Type == html.ElementNode {
			out = append(out, n)
		}
	}
	return out
}

// Point moves state.HoverMark or state.ActiveMark from one element to another, either of
// which can be nil. It returns the elements that a rule now matches or no
// longer does.
func (m *Moving) Point(mark string, from, to *html.Node) []Restyle {
	return m.marked(mark, chain(from), chain(to))
}

// Marked is Point for all the elements that had the mark and all those that get
// it. It returns those to style again.
func (c *Compiled) Marked(mark string, old, now []*html.Node) []Restyle {
	return c.some.marked(mark, old, now)
}

func (m *Moving) marked(mark string, old, now []*html.Node) []Restyle {
	changed := slices.DeleteFunc(slices.Concat(old, now), func(n *html.Node) bool { return slices.Contains(old, n) && slices.Contains(now, n) })
	if len(changed) == 0 {
		return nil
	}
	type test struct {
		rule, part int
		node       *html.Node
	}
	root := changed[0]
	for root.Parent != nil {
		root = root.Parent
	}
	rules := m.pointerRules()
	try := func() map[test]bool {
		m.a.resetMatches()
		found := map[test]bool{}
		budget := 4_000_000
		for i := range rules {
			r := &rules[i]
			sel := r.ForTree()
			if r.scan {
				for n := range root.Descendants() {
					if n.Type != html.ElementNode {
						continue
					}
					if _, ok := r.Match(n, &budget); ok {
						found[test{i, -1, n}] = true
					}
				}
				continue
			}
			for _, k := range r.at {
				for _, n := range changed {
					if sel.MatchesPart(k, n, &budget) {
						found[test{i, k, n}] = true
					}
				}
			}
		}
		return found
	}
	before := try()
	for _, n := range changed {
		if slices.Contains(now, n) {
			n.Attr = append(slices.Clip(n.Attr), html.Attribute{Key: mark})
		} else {
			n.Attr = slices.DeleteFunc(slices.Clone(n.Attr), func(a html.Attribute) bool { return a.Key == mark })
		}
	}
	after := try()

	again := map[*html.Node]bool{} // to whether it is alone
	add := func(n *html.Node, alone bool) {
		if was, ok := again[n]; ok {
			alone = alone && was
		}
		again[n] = alone
	}
	// Pressed links change their default colour even without an author rule.
	if mark == state.ActiveMark {
		for _, n := range changed {
			if n.DataAtom == atom.A {
				if _, ok := state.Attr(n, "href"); ok {
					add(n, false)
				}
			}
		}
	}
	affect := func(t test) {
		r := &rules[t.rule]
		sel := r.ForTree()
		budget := 4_000_000
		sel.PointerSubjects(t.part, t.node, &budget, func(n *html.Node) { add(n, r.alone) })
	}
	for t := range before {
		if !after[t] {
			affect(t)
		}
	}
	for t := range after {
		if !before[t] {
			affect(t)
		}
	}
	var out []Restyle
	for n, alone := range again {
		out = append(out, Restyle{n, alone})
	}
	return out
}

// keeps is whether a change to a property leaves the styles of what is in an
// element as they were. It is false if that isn't certain.
func (a *resolver) keeps(name string) bool {
	name = standardName(cascade.PhysicalName(name))
	if !properties[name].Independent && !strings.HasPrefix(name, "--") {
		return false
	}
	if a.handed == nil {
		a.handed = map[string]bool{}
		for i := range a.rules {
			for _, d := range a.rules[i].Declarations {
				if v := syntax.ASCIILower(d.Value); strings.Contains(v, "inherit") {
					a.handed[standardName(cascade.PhysicalName(d.Name))] = true
				}
			}
		}
	}
	for given := range a.handed {
		if covers(given, name) || covers(name, given) {
			return false
		}
	}
	return true
}
