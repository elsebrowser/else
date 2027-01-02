package style

import (
	"maps"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// Editable reports whether taking some nodes out of a parent and putting others
// in leaves the style of every other element as it is. Nothing has moved yet.
func (m *Moving) Editable(styles Map, parent *html.Node, gone, added []*html.Node) bool {
	a := m.a
	if !m.plain() {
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

// plain reports whether the page has no trees or scopes of its own, and no value
// that depends on how many siblings there are.
func (m *Moving) plain() bool {
	return m.a.scopes == nil && m.a.scopeRules == nil && m.a.trees == nil && !m.a.counted
}

// covers reports whether no rule was left out for want of an element like this.
func (m *Moving) covers(n *html.Node) bool {
	covered := true
	m.a.elementKeys(n, func(key string) { covered = covered && !m.a.leftOut(key) })
	return covered
}

// Covering returns the cascade with the rules that were left out for want of an
// element with the names that some new ones have, or an element has now. The
// styles of the page are still right, as those rules need such an element.
func (m *Moving) Covering(root *html.Node, sheets sheet.Sheets, added []*html.Node, classes []string) *Moving {
	a := m.a
	names := map[string]bool{}
	see := func(key string) {
		if a.leftOut(key) {
			names[key] = true
		}
	}
	for _, class := range classes {
		see("." + class)
	}
	for _, n := range added {
		for k := range within(n) {
			if k.Type == html.ElementNode {
				a.elementKeys(k, see)
			}
		}
	}
	if len(names) == 0 || !m.plain() {
		return m
	}
	index := indexDocument(root)
	for key := range names {
		if index.buckets[key] == nil {
			index.buckets[key] = new(cascade.Bucket)
		}
	}
	_, next := compileMoving(root, sheets, a.width, a.height, nil, a.metrics, nil, cascadeOptions{index: index, record: a.record, renderOnly: !a.whole, motion: a.motion})
	b := next.a
	b.boxless, b.initials, b.settled, b.useSystem, b.counted = a.boxless, a.initials, a.settled, a.useSystem, a.counted
	return next
}

// Reach returns the element to style again, with what is in it, after an
// attribute has changed. It is nil if more than that can look different. It has
// to be called before the change.
func (m *Moving) Reach(n *html.Node, name, from, to string) *html.Node {
	if !m.plain() {
		return nil
	}
	return m.a.editRoot(n, name, from, to)
}

// Measures returns the sizes of containers that the styles were made for.
func (m *Moving) Measures() map[*html.Node]ContainerMetrics { return m.a.metrics }

// Restyle styles elements again. It returns the styles that they had, unless the
// whole page has to be styled.
func (m *Moving) Restyle(styles Map, fonts Fonts, list []Restyle) (old Map, ok bool) {
	old, ok = m.again(styles, fonts, list)
	if m.a.metrics == nil {
		for _, r := range list {
			for n := range within(r.Node) {
				if c, shown := styles[n]; shown && (c.SizeContainer || c.AnchorContainer || c.StateContainer || c.SelfScrollTimeline) {
					return nil, false // the first ones, which nothing has measured
				}
			}
		}
	}
	return old, ok && !m.a.counted
}

// Changed returns which of some old styles are not as they were. Names and
// values that only scripts can read don't count.
func (m Map) Changed(old Map) Map {
	out, known := Map{}, Likeness{}
	for n, was := range old {
		now, ok := m[n]
		if !ok || !slices.Equal(was.made(), now.made()) || was.Behind != now.Behind || was.letter != now.letter || !was.Alike(&now, known) {
			out[n] = was
		}
	}
	return out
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
