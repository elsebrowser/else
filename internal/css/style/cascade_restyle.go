package style

import (
	"maps"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/memo"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Restyle is an element to style again, with what is in it unless it is Alone.
type Restyle struct {
	Node  *html.Node
	Alone bool
}

// Moving is a compiled page whose elements can be styled again a few at a time.
// It changes the styles in place.
type Moving struct {
	a   *resolver
	run func(Map, []Restyle) (Map, []FontRule)

	pointer []pointerRule
	// What selectors look at around and inside an element, see Editable.
	places, contents map[string]bool
}

// CompileMoving is CompileRenderViewport for a page with a clock. It also styles
// what is inside hidden elements if full is set.
func CompileMoving(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics, motion *Motion, full bool) (func(Fonts) (Map, []FontRule), *Moving) {
	return new(RenderCache).Compile(root, sheets, width, height, metrics, motion, full)
}

// RenderCache keeps parsed CSS and selector keys across the initial and
// measured passes of a viewport. Before fonts are bound it also tracks
// where the first measurements can affect styles.
type RenderCache struct {
	Peers   *StylePeers
	index   *documentIndex
	Hints   *memo.Hints
	sheets  parser.SheetCache
	Initial bool // first render, before fonts are bound or the page is shared
	probe   *containerProbe
}

// Index reads only the frozen DOM, so it can run while sheets are fetched.
// Join it before calling Compile. Later passes build independent buckets.
func (cache *RenderCache) Index(root *html.Node) {
	cache.index = indexDocument(root)
}

func (cache *RenderCache) Compile(root *html.Node, sheets sheet.Sheets, width, height int, metrics map[*html.Node]ContainerMetrics, motion *Motion, full bool) (func(Fonts) (Map, []FontRule), *Moving) {
	var probe *containerProbe
	if cache.Initial && !full && metrics == nil {
		probe = &containerProbe{hints: cache.Hints}
		cache.probe = probe
	}
	index := cache.index
	cache.index = nil
	run, moving := compileMoving(root, sheets, width, height, nil, metrics, nil, cascadeOptions{index: index, cache: &cache.sheets, probe: probe, record: metrics != nil, renderOnly: !full, motion: motion})
	if probe != nil && probe.limited {
		// Including conditional selectors must not crowd out base rules.
		cache.probe, probe = nil, nil
		run, moving = compileMoving(root, sheets, width, height, nil, nil, nil, cascadeOptions{cache: &cache.sheets, renderOnly: true, motion: motion})
	}
	if probe != nil {
		moving.a.peers = cache.Peers
		cache.Peers = nil
		probe.page = moving
	}
	moving.a.useSystem = cache.Initial
	if motion == nil {
		moving = nil
	}
	return run, moving
}

// Advance styles again what has moved by now, and any other elements given. It
// returns the styles that those had, unless the whole page has to be styled.
func (m *Moving) Advance(styles Map, fonts Fonts, others []Restyle) (old Map, ok bool) {
	return m.again(styles, fonts, append(m.a.motion.due(), others...))
}

func (m *Moving) again(styles Map, fonts Fonts, list []Restyle) (Map, bool) {
	if len(list) == 0 {
		return nil, true
	}
	whole := map[*html.Node]bool{}
	for _, r := range list {
		whole[r.Node] = whole[r.Node] || !r.Alone
	}
	var again []Restyle
	for n, all := range whole {
		if _, shown := styles[n]; !shown || slices.ContainsFunc(slices.Collect(n.Ancestors()), func(up *html.Node) bool { return whole[up] }) {
			continue
		}
		// Numbers depend on all that is before them in the page, which for
		// those in the body is nothing.
		if n.DataAtom != atom.Html && n.DataAtom != atom.Body || m.a.initials != nil || styles.numbered(n.Parent) {
			for k := range n.Descendants() {
				if all && styles.numbered(k) {
					return nil, false
				}
			}
		}
		if styles.numbered(n) {
			return nil, false
		}
		again = append(again, Restyle{n, !all})
	}
	if len(again) == 0 {
		return nil, true
	}
	each := func(visit func(*html.Node)) {
		for _, r := range again {
			visit(r.Node)
			if !r.Alone {
				for n := range r.Node.Descendants() {
					visit(n)
				}
			}
		}
	}
	old := Map{}
	each(func(n *html.Node) { styles.gather(old, n) })
	a := m.a
	if a.motion != nil {
		a.motion.next, a.motion.seen = nil, nil
	}
	// What is in an element that gets hidden has no styles.
	for _, r := range again {
		if !r.Alone {
			for n := range r.Node.Descendants() {
				styles.forget(n)
				delete(styles, n)
			}
		}
	}
	a.bound = fonts
	m.run(styles, again)
	if a.motion != nil {
		for n := range old {
			if _, shown := styles[n]; !shown && n.Type == html.ElementNode {
				a.motion.seen = append(a.motion.seen, n)
			}
		}
	}
	// Nothing is painted inside a fully transparent element, so what is in one
	// has to be styled as well when that changes.
	var inside []Restyle
	able := true
	for _, r := range again {
		if !r.Alone || old[r.Node].Invisible == styles[r.Node].Invisible {
			continue
		}
		able = able && old[r.Node].FirstLetter == nil
		for n := range r.Node.Descendants() {
			able = able && !styles.numbered(n)
			if _, ok := old[n]; !ok {
				styles.gather(old, n)
			}
		}
		for n := range r.Node.ChildNodes() {
			inside = append(inside, Restyle{Node: n})
		}
	}
	if len(inside) > 0 && able {
		m.run(styles, inside)
		again = append(again, inside...)
	}
	a.bound = nil
	if !able {
		return nil, false
	}
	if a.motion != nil {
		a.motion.commit(false)
	}
	done := map[*html.Node]bool{}
	each(func(n *html.Node) {
		c, ok := styles[n]
		was := old[n]
		if ok = ok && !done[n]; ok && c.letter != nil {
			made := c.letter
			if c.letter = styles.adopt(was.letter, made); c.letter != made {
				styles[n] = c
				for text := range made.Parent.ChildNodes() {
					if t := styles[text]; t.FirstLetter == made {
						t.FirstLetter = c.letter
						styles[text] = t
					}
				}
			}
		}
		if ok && (c.Before != nil || c.After != nil || c.FirstLetter != nil) {
			c.Before, c.After, c.FirstLetter = styles.adopt(was.Before, c.Before), styles.adopt(was.After, c.After), styles.adopt(was.FirstLetter, c.FirstLetter)
			styles[n] = c
		}
		done[n] = true
	})
	if len(fonts) > 0 {
		changed := Map{}
		each(func(n *html.Node) { styles.gather(changed, n) })
		changed.BindFonts(fonts)
		maps.Copy(styles, changed)
	}
	return old, true
}

// Again restyles the subtrees returned by RestyleRoot in place.
// If it returns false, discard the styles and run a full pass.
func (c *Compiled) Again(styles Map, fonts Fonts, nodes []*html.Node) bool {
	var list []Restyle
	for _, n := range nodes {
		// The first letter of an element is styled along with that element.
		for up := range n.Ancestors() {
			if styles[up].FirstLetter != nil {
				return false
			}
		}
		list = append(list, Restyle{Node: n})
	}
	if _, ok := c.some.again(styles, fonts, list); !ok {
		return false
	}
	for _, n := range nodes {
		if styles.outward(n) {
			return false
		}
		for k := range n.Descendants() {
			if styles.outward(k) {
				return false
			}
		}
	}
	return true
}

// outward is whether an element's style can change that of others outside it.
func (m Map) outward(n *html.Node) bool {
	c, ok := m[n]
	return ok && (c.SizeContainer || c.AnchorContainer || c.StateContainer || c.SelfScrollTimeline || m.numbered(n))
}

// ChildRoot covers the parent and any ancestors whose :has() matches
// may change. Check the old index for departures and the new one for
// arrivals: either index can omit a rule whose last required key is absent.
func (c *Compiled) ChildRoot(parent *html.Node) *html.Node {
	a := c.a
	if a.probe == nil || a.scopeRules != nil || a.scopes != nil || a.excluded {
		return nil
	}
	keys := c.childKeys
	if keys == nil {
		keys = map[string]bool{}
		for i := range a.rules {
			if !a.rules[i].ChildKeys(keys) {
				return nil
			}
		}
		c.childKeys = keys
	}
	root := parent
	if len(keys) == 0 {
		return root
	}
	for up := parent; up != nil && up.Type == html.ElementNode; up = up.Parent {
		hit, sideways := false, false
		check := func(key string) {
			if side, ok := keys[key]; ok {
				hit = true
				sideways = sideways || side
			}
		}
		check("")
		a.elementKeys(up, check)
		if hit {
			root = up
			if sideways {
				root = up.Parent
			}
		}
	}
	if root == nil || root.Type != html.ElementNode || root.DataAtom == atom.Html || root.DataAtom == atom.Body {
		return nil
	}
	return root
}

// Detach drops the departing subtree, including its generated content.
// Counters and container dependencies can affect nodes left behind.
func (m Map) Detach(n *html.Node) bool {
	drop := func(node *html.Node) bool {
		if m.outward(node) {
			return false
		}
		m.forget(node)
		delete(m, node)
		return true
	}
	if !drop(n) {
		return false
	}
	for child := range n.Descendants() {
		if !drop(child) {
			return false
		}
	}
	return true
}

// Inside is whether changing an attribute of an element from one value to
// another can only change the styles of that element and what is in it. It
// answers for few attributes, as others say more than selectors can see.
func (c *Compiled) Inside(n *html.Node, name, from, to string) bool {
	return c.RestyleRoot(n, name, from, to) == n
}

// Restyled is what to style again after the style attribute of an element has
// changed only in some properties. It is false if that could be the whole page.
func (m *Moving) Restyled(n *html.Node, from, to string, names []string) (Restyle, bool) {
	alone := !slices.ContainsFunc(names, func(name string) bool { return !m.a.keeps(name) })
	return Restyle{n, alone}, m.a.restyleRoot(n, "style", from, to) == n
}

// RestyleRoot returns the subtree covering an attribute edit, or nil
// when the edit needs a full pass. Call before changing the attribute.
func (c *Compiled) RestyleRoot(n *html.Node, name, from, to string) *html.Node {
	return c.a.restyleRoot(n, name, from, to)
}

func (a *resolver) restyleRoot(n *html.Node, name, from, to string) *html.Node {
	// How the page as a whole is shown depends on the styles of these two.
	if n = a.editRoot(n, name, from, to); n == nil || n.DataAtom == atom.Html || n.DataAtom == atom.Body {
		return nil
	}
	return n
}

// editRoot is restyleRoot, but can be the root element or the body.
func (a *resolver) editRoot(n *html.Node, name, from, to string) *html.Node {
	if n == nil || a.scopeRules != nil {
		return nil
	}
	if name == "checked" {
		// Radio groups and required controls can change validity elsewhere.
		kind, _ := state.Attr(n, "type")
		if _, required := state.Attr(n, "required"); required || n.DataAtom != atom.Input || !strings.EqualFold(kind, "checkbox") {
			return nil
		}
	} else if name != "style" && name != "class" && name != "inert" && !strings.HasPrefix(name, "data-") && !strings.HasPrefix(name, "aria-") {
		return nil
	}
	root := n
	height := 0
	widen := func(up *html.Node, h int) {
		if h > height {
			root, height = up, h
		}
	}
	var after *html.Node
	include := func(key string) bool {
		reach := a.editReach(key)
		if reach.out {
			return false
		}
		if reach.anchors.Empty() {
			return true
		}
		if a.scopes != nil || name == "style" || name == "inert" || n.Namespace != "" {
			return false
		}
		if reach.anchors.Siblings {
			widen(n.Parent, 1)
		}
		// An empty value can also mean removal, so keep the wider root then.
		// Test nonempty replacements on a copy without changing the live DOM.
		if after == nil && to != "" {
			next := *n
			next.Attr = slices.Clone(n.Attr)
			i := slices.IndexFunc(next.Attr, func(attr html.Attribute) bool { return attr.Key == name && attr.Namespace == "" })
			if i < 0 {
				next.Attr = append(next.Attr, html.Attribute{Key: name, Val: to})
			} else {
				next.Attr[i].Val = to
			}
			after = &next
		}
		// Read live keys, since earlier edits may still be waiting for a pass.
		// Other predicates can only narrow the set of possible anchors.
		level := 0
		for up := range n.Ancestors() {
			level++
			if up != n.Parent && !reach.anchors.AboveParent {
				break
			}
			if up.Type != html.ElementNode {
				continue
			}
			check := func(k string) {
				if hit, sideways := reach.anchors.Affected(k, up, n, after); sideways {
					widen(up.Parent, level+1)
				} else if hit {
					widen(up, level)
				}
			}
			check("")
			a.elementKeys(up, check)
		}
		return root != nil && root.Type == html.ElementNode
	}
	if !include(name) {
		return nil
	}
	if name == "class" {
		old, now := strings.Fields(from), strings.Fields(to)
		for _, class := range slices.Concat(old, now) {
			if slices.Contains(old, class) != slices.Contains(now, class) && (a.leftOut("."+class) || !include("."+class)) {
				return nil
			}
		}
	}
	return root
}

// leftOut reports whether a rule was left out for want of an element with a
// name. A filtered sheet doesn't say which names its rules lacked.
func (a *resolver) leftOut(key string) bool {
	return a.missing[key] || a.excluded && a.index[key] == nil
}

type editReach struct {
	anchors selector.Anchors
	out     bool
}

func (a *resolver) editReach(name string) editReach {
	if reach, known := a.edits[name]; known {
		return reach
	}
	var reach editReach
	for i := range a.rules {
		if _, out := a.rules[i].Reach(name, &reach.anchors); out {
			reach = editReach{out: true}
			break
		}
	}
	if a.edits == nil {
		a.edits = map[string]editReach{}
	}
	a.edits[name] = reach
	return reach
}

// made returns the nodes that the styles of an element added.
func (c *Computed) made() []*html.Node {
	return slices.DeleteFunc([]*html.Node{c.Before, c.After, c.Marker, c.FirstLetter, c.DetailsContent}, func(n *html.Node) bool { return n == nil })
}

func (m Map) gather(into Map, n *html.Node) {
	c, ok := m[n]
	if !ok {
		return
	}
	into[n] = c
	for _, n := range c.made() {
		m.gather(into, n)
	}
}

// forget removes the styles of the nodes that an element's styles added.
func (m Map) forget(n *html.Node) {
	c := m[n]
	if c.letter != nil {
		// Its text is split around another first letter once it is styled again.
		for text := range c.letter.Parent.ChildNodes() {
			if m[text].FirstLetter == c.letter {
				delete(m, text)
			}
		}
		delete(m, c.letter)
	}
	for _, n := range c.made() {
		m.forget(n)
		delete(m, n)
		for k := range n.Descendants() {
			delete(m, k)
		}
	}
}

// numbered is whether an element's look depends on counters or quotes.
func (m Map) numbered(n *html.Node) bool {
	c, ok := m[n]
	if !ok {
		return false
	}
	if c.counters != [3]string{} || c.Marker != nil {
		return true
	}
	for _, n := range []*html.Node{c.Before, c.After} {
		if n != nil && (m[n].counters != [3]string{} || strings.Contains(m[n].Content, "counter") || strings.Contains(m[n].Content, "quote")) {
			return true
		}
	}
	return false
}

// under calls a function with the cascade as it is when it gets to an element.
func (a *resolver) under(n *html.Node, styles Map, style func(parent *Computed)) {
	var above []*html.Node
	for up := range n.Ancestors() {
		if up.Type == html.ElementNode {
			above = append(above, up)
		}
	}
	parent := Computed{Inherited: Initial()}
	for _, up := range slices.Backward(above) {
		parent = styles[up]
		if a.root == nil {
			a.root = new(Computed)
			*a.root = parent
		}
		// It may have been styled itself just before.
		a.elementKeys(up, func(key string) {
			if b := a.index[key]; b != nil && b.Last == up {
				b.Last = nil
			}
		})
		a.elementKeys(up, func(key string) {
			if b := a.index[key]; b != nil && b.Last != up {
				b.Last = up
				b.Depth++
				a.path = append(a.path, b)
			}
		})
	}
	if a.root == nil { // the root element itself
		root := styles[n]
		a.root = &root
	}
	// Incremental style changes inherit through the same slots as a full walk.
	if len(above) > 0 {
		switch up := above[0]; up.DataAtom {
		case atom.Select:
			parent.setDisplay("contents")
		case atom.Details:
			if summary, _ := state.Details(up); n != summary && parent.DetailsContent != nil {
				parent = styles[parent.DetailsContent]
			}
		}
	}
	style(&parent)
	for _, b := range a.path {
		b.Depth--
		b.Last = nil // The next element may be under the same ones.
	}
	a.path = a.path[:0]
	a.root = nil
}
