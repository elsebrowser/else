package style

import (
	"maps"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/variable"

	"golang.org/x/net/html"
)

// Script is the motion that scripts can see in a page while they run. Time
// mostly stands still for them, so only custom properties move, which scripts
// have no other way to read. The rest is seen as in a page at rest.
type Script struct {
	PositionChoice func(*html.Node, string) int // last successful fallback for this list
	// Of are the nodes of the scripts, by those of the tree that is styled,
	// which can be a new copy each time. It is nil if they are the same.
	Of     func(*html.Node) *html.Node
	Played map[*html.Node][]Played // what a script animates in an element
}

// Played is one animation that a script made, at one moment.
type Played struct {
	Pseudo      string
	Name        string // of the style's own animation that a script has taken over
	Off         bool   // which the script has stopped from showing
	Frames      parser.Frames
	At          float64 // from 0 to 1 along it
	Easing      string  // of the animation as a whole
	Composition string
	Turns       float64 // how many times over what it ends at is added
}

// Turning is a transition under way, for a script. Times are in seconds.
type Turning struct {
	Name, From, To string
	ID             int
	Began          float64 // when it was set off, before its delay
	Delay, Length  float64
	Easing         string
}

// Watch has the page styled with a clock. The styles that All gives are only
// gone on from once the caller has the motion commit them.
func (c *Compiled) Watch(m *Motion) { c.a.motion = m }

// Turns reports whether an element has transitions as it was last styled.
func (m *Motion) Turns(n *html.Node, pseudo string) bool {
	s := m.last[part{n, pseudo}]
	return s != nil && len(s.transitions) > 0
}

// VisitTransitions visits the parts whose active transitions need to be
// carried into a snapshot even if the page has no animation listeners.
func (m *Motion) VisitTransitions(visit func(*html.Node, string)) {
	for part, moves := range m.last {
		if len(moves.transitions) > 0 {
			visit(part.node, part.pseudo)
		}
	}
}

// Turning returns the transitions of an element as it was last styled.
func (m *Motion) Turning(n *html.Node, pseudo string) (out []Turning) {
	s := m.last[part{n, pseudo}]
	if s == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(s.transitions)) {
		t := s.transitions[name]
		out = append(out, Turning{Name: name, From: strings.TrimPrefix(t.from, variable.Missing), To: strings.TrimPrefix(t.to, variable.Missing), ID: t.id, Began: t.Begin - t.Delay, Delay: t.Delay, Length: t.Duration, Easing: t.Easing})
	}
	return out
}

// Turn puts a transition at a time since it was set off, or ends it if there is
// no such time. It is false if the transition is not under way.
func (m *Motion) Turn(n *html.Node, pseudo string, id int, at float64, ends bool) bool {
	s := m.last[part{n, pseudo}]
	if s == nil {
		return false
	}
	for name, t := range s.transitions {
		if t.id != id {
			continue
		}
		if t.Begin = m.Now - at + t.Delay; ends {
			delete(s.transitions, name)
		} else {
			s.transitions[name] = t
		}
		return true
	}
	return false
}

// Forget has a node and what is in it start afresh, as when it leaves the page.
func (m *Motion) Forget(n *html.Node) {
	if len(m.last) == 0 {
		return
	}
	drop := func(n *html.Node) {
		for _, pseudo := range movingParts {
			delete(m.last, part{n, pseudo})
		}
	}
	drop(n)
	for c := range n.Descendants() {
		if c.Type == html.ElementNode {
			drop(c)
		}
	}
}

// node is what stands for an element from one cascade to the next.
func (m *Motion) node(n *html.Node) *html.Node {
	if m.Script != nil && m.Script.Of != nil {
		return m.Script.Of(n)
	}
	return n
}

// played are the animations that a script made in the part being styled.
func (a *resolver) played() (out []Played) {
	if a.motion == nil || a.motion.Script == nil || a.element == nil || a.part == unwatched || len(a.motion.Script.Played) == 0 {
		return nil
	}
	for _, p := range a.motion.Script.Played[a.motion.node(a.element)] {
		if p.Pseudo == a.part {
			out = append(out, p)
		}
	}
	return out
}

// clocked is whether an animation is shown as it is at this moment.
func (a *resolver) clocked(parser.Frames) bool { return a.watched() }
