package style

import (
	"maps"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// Editable reports whether taking some nodes out of a parent and putting others
// in leaves the style of every other element as it is. Nothing has moved yet.
func (m *Moving) Editable(styles Map, parent *html.Node, gone, added []*html.Node) bool {
	a := m.a
	if a.scopes != nil || a.scopeRules != nil || a.trees != nil || a.counted {
		return false
	}
	elements := false
	for _, n := range gone {
		elements = elements || n.Type == html.ElementNode
		if !styles.free(n) {
			return false
		}
	}
	for _, n := range added {
		elements = elements || n.Type == html.ElementNode
		for k := range within(n) {
			if k.Type == html.ElementNode && !m.covers(k) {
				return false
			}
		}
	}
	if m.places == nil {
		m.places, m.contents = map[string]bool{}, map[string]bool{}
		for i := range a.rules {
			a.rules[i].PlaceKeys(m.places, m.contents)
		}
	}
	hit := false
	check := func(keys map[string]bool) func(string) {
		hit = hit || keys[""]
		return func(key string) { hit = hit || keys[key] }
	}
	if elements {
		place := check(m.places)
		for k := range parent.ChildNodes() {
			if hit {
				return false
			}
			if k.Type == html.ElementNode {
				a.elementKeys(k, place)
			}
		}
	}
	inside := check(m.contents)
	for up := parent; up != nil && up.Type == html.ElementNode; up = up.Parent {
		a.elementKeys(up, inside)
		c := styles[up]
		// Its direction can be that of the first text in it.
		if dir, _ := state.Attr(up, "dir"); hit || strings.EqualFold(dir, "auto") || c.FirstLetter != nil || c.letter != nil || c.FirstLine != nil || c.SizeContainer || c.StateContainer {
			return false
		}
	}
	return !hit
}

// covers reports whether no rule was left out for want of an element like this.
func (m *Moving) covers(n *html.Node) bool {
	covered := true
	m.a.elementKeys(n, func(key string) { covered = covered && !m.a.missing[key] })
	return covered
}

// Style styles nodes that were put in a page. It is false if that can change
// others, in which case the whole page has to be styled.
func (m *Moving) Style(styles Map, fonts Fonts, added []*html.Node) bool {
	var list []Restyle
	for _, n := range added {
		if n.Type == html.ElementNode {
			list = append(list, Restyle{Node: n})
		}
	}
	if len(list) == 0 {
		return true
	}
	a := m.a
	if a.motion != nil {
		a.motion.next, a.motion.seen = nil, nil
	}
	a.bound = fonts
	m.run(styles, list)
	a.bound = nil
	if a.motion != nil {
		a.motion.commit(false)
	}
	made := Map{}
	for _, r := range list {
		if !styles.free(r.Node) {
			return false
		}
		for k := range within(r.Node) {
			styles.gather(made, k)
		}
	}
	if len(fonts) > 0 {
		made.BindFonts(fonts)
		maps.Copy(styles, made)
	}
	return !a.counted
}

// free reports whether no other element depends on a node or what is in it, as
// one could on a counter, a container or the name of an anchor.
func (m Map) free(n *html.Node) bool {
	for k := range within(n) {
		if m.outward(k) || m[k].Anchor != nil {
			return false
		}
	}
	return true
}

// within visits a node and all that is in it.
func within(n *html.Node) func(func(*html.Node) bool) {
	return func(yield func(*html.Node) bool) {
		if !yield(n) {
			return
		}
		for k := range n.Descendants() {
			if !yield(k) {
				return
			}
		}
	}
}
