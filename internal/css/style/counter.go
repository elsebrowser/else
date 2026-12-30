package style

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	counters "github.com/elsebrowser/else/internal/css/style/counter"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A counter is visible to the element that made it, to that element's
// descendants, and to its later siblings and their descendants.
// https://drafts.csswg.org/css-lists-3/#counters-without-boxes
type counter struct {
	name     string
	owner    *html.Node
	value    int
	reversed bool
	// For a reversed counter that has no first value yet.
	key         reversal
	known       bool
	total, last int
}

// counterChange is one item of counter-reset, counter-increment or counter-set.
type counterChange struct {
	name            string
	value           int
	given, reversed bool
}

// counterList reads the value of a counter property.
func counterList(value string, missing int) ([]counterChange, bool) {
	fields := syntax.SplitValues(value, false)
	if len(fields) == 1 && syntax.ASCIILower(fields[0]) == "none" {
		return nil, true
	}
	var out []counterChange
	for i := 0; i < len(fields); i++ {
		change := counterChange{value: missing}
		if name, rest := syntax.IdentPrefix(fields[i]); syntax.ASCIILower(name) == "reversed" && strings.HasPrefix(rest, "(") {
			inside, _, _ := syntax.FunctionArgs(rest)
			fields[i], change.reversed = strings.TrimSpace(inside), true
		}
		name, rest := syntax.IdentPrefix(fields[i])
		switch syntax.ASCIILower(name) {
		case "", "none", "initial", "inherit", "unset", "default":
			return nil, false
		}
		if rest != "" {
			return nil, false
		}
		change.name = name
		if i+1 < len(fields) {
			if v, err := cssvalue.Number(fields[i+1]); err == nil {
				if v != math.Trunc(v) || strings.ContainsAny(fields[i+1], ".eE") {
					return nil, false
				}
				change.value, change.given = int(max(math.MinInt32, min(math.MaxInt32, v))), true
				i++
			}
		}
		out = append(out, change)
	}
	return out, len(out) > 0
}

func (a *resolver) counter(name string) *counter {
	for i := len(a.counters) - 1; i >= 0; i-- {
		if a.counters[i].name == name {
			return &a.counters[i]
		}
	}
	return nil
}

// The counter that numbers the items of lists.
const listItem = "list-item"

// changes returns what an element does to its counters. A list resets the
// counter of its items and each item adds one, unless a property says otherwise.
func (a *resolver) changes(n *html.Node, c *Computed) (resets, increments, sets []counterChange) {
	resets, _ = counterList(c.counters[0], 0)
	increments, _ = counterList(c.counters[1], 1)
	sets, _ = counterList(c.counters[2], 0)
	mentions := func(list []counterChange) bool {
		return slices.ContainsFunc(list, func(change counterChange) bool { return change.name == listItem })
	}
	switch n.DataAtom {
	case atom.Ol, atom.Ul, atom.Menu, atom.Dir:
		// A list resets its counter by the browser's own rule, which gives
		// way to any reset that the page's rules set.
		if mentions(resets) || c.counters[0] != "" {
			break
		}
		reset := counterChange{name: listItem}
		if n.DataAtom == atom.Ol {
			start, given := cascade.CountAttr(n, "start")
			_, reset.reversed = state.Attr(n, "reversed")
			if reset.given = given; given && reset.reversed {
				reset.value = start + 1
			} else if given {
				reset.value = start - 1
			}
		}
		resets = append([]counterChange{reset}, resets...)
	}
	if c.ListItem {
		if !mentions(increments) {
			step := 1
			reversed := func(change counterChange) bool { return change.name == listItem && change.reversed }
			if list := a.inner(listItem); mentions(resets) && slices.ContainsFunc(resets, reversed) || !mentions(resets) && list != nil && list.reversed {
				step = -1
			}
			increments = append([]counterChange{{name: listItem, value: step}}, increments...)
		}
		if value, given := cascade.CountAttr(n, "value"); given && n.DataAtom == atom.Li && !mentions(sets) {
			sets = append([]counterChange{{name: listItem, value: value}}, sets...)
		}
	}
	return resets, increments, sets
}

// inner finds a counter that the nearest style containment lets change.
func (a *resolver) inner(name string) *counter {
	if i := slices.IndexFunc(a.counters[min(a.fence, len(a.counters)):], func(c counter) bool { return c.name == name }); i < 0 {
		return nil
	}
	return a.counter(name)
}

// count applies an element's counter properties, in the order reset,
// increment, set.
func (a *resolver) count(n *html.Node, c *Computed) {
	list := n.DataAtom == atom.Ol || n.DataAtom == atom.Ul || n.DataAtom == atom.Menu || n.DataAtom == atom.Dir
	if c.Contents {
		if a.boxless == nil {
			a.boxless = map[*html.Node]bool{}
		}
		a.boxless[n] = true
		return
	}
	if a.none > 0 || !list && !c.ListItem && c.counters == [3]string{} {
		return
	}
	resets, increments, sets := a.changes(n, c)
	for _, change := range resets {
		made := counter{name: change.name, owner: n, value: change.value, reversed: change.reversed}
		if change.reversed && !change.given {
			made.key = reversal{n, "", change.name}
			if n.DataAtom == 0 {
				made.key.node, made.key.pseudo = n.Parent, n.Data
			}
			if a.settled {
				made.value, made.known = a.initials[made.key], true
			}
		} else {
			made.known = true
		}
		// A reset replaces the counter that an earlier sibling made.
		if old := a.counter(change.name); old != nil && (old.owner == n || old.owner.Parent == n.Parent) {
			*old = made
		} else {
			a.counters = append(a.counters, made)
		}
	}
	find := func(name string) *counter {
		// One from outside a contained element can be read there, not changed.
		if a.inner(name) == nil {
			a.counters = append(a.counters, counter{name: name, owner: n, known: true})
		}
		return a.counter(name)
	}
	for _, change := range increments {
		c := find(change.name)
		if sum := c.value + change.value; sum >= math.MinInt32 && sum <= math.MaxInt32 {
			c.value = sum
		}
		if c.known {
			continue
		}
		// The start of a reversed counter is such that it ends at the size of
		// its last step, or is what an element that sets it says.
		if change.value != 0 {
			c.last = -change.value
		}
		if !slices.ContainsFunc(sets, func(set counterChange) bool { return set.name == change.name }) {
			c.total -= change.value
		}
		a.settle(c)
	}
	for _, change := range sets {
		c := find(change.name)
		c.value = change.value
		if !c.known {
			c.total += change.value
			a.settle(c)
			c.known = true
		}
	}
}

// reversal names a counter that a reset made, whose first value is only known
// once everything that counts has been seen.
type reversal struct {
	node         *html.Node
	pseudo, name string
}

func (a *resolver) settle(c *counter) {
	if a.initials == nil {
		a.initials = map[reversal]int{}
	}
	a.initials[c.key] = c.total + c.last
}

// leave ends the counters that the children of n made.
func (a *resolver) leave(n *html.Node) {
	for len(a.counters) > 0 {
		at := a.counters[len(a.counters)-1].owner.Parent
		// Children of an element with no box are those of its parent.
		for at != n && at != nil && a.boxless[at] {
			at = state.TreeParent(at)
		}
		if at != n {
			return
		}
		a.counters = a.counters[:len(a.counters)-1]
	}
}

// counterText formats counter(name, style) or counters(name, "sep", style).
func (a *resolver) counterText(args string, nested bool, node *html.Node, flow *Computed) (string, bool) {
	parts := syntax.SplitValues(args, true)
	if len(parts) == 0 {
		return "", false
	}
	name, rest := syntax.IdentPrefix(parts[0])
	if name == "" || rest != "" || name == "none" || syntax.WideKeyword(name) {
		return "", false
	}
	separator, kind := "", "decimal"
	parts = parts[1:]
	if nested {
		if len(parts) == 0 || len(parts[0]) < 2 || parts[0][0] != '"' && parts[0][0] != '\'' || parts[0][len(parts[0])-1] != parts[0][0] {
			return "", false
		}
		separator, parts = parts[0][1:len(parts[0])-1], parts[1:]
	}
	if len(parts) > 1 {
		return "", false
	}
	if len(parts) == 1 {
		if kind = parts[0]; !styleName(kind) {
			return "", false
		}
	}
	if !nested {
		if c := a.counter(name); c != nil {
			return a.counterValue(c.value, kind, node, flow), true
		}
		return a.counterValue(0, kind, node, flow), true
	}
	var out []string
	for _, c := range a.counters {
		if c.name == name {
			out = append(out, a.counterValue(c.value, kind, node, flow))
		}
	}
	if out == nil {
		out = []string{a.counterValue(0, kind, node, flow)}
	}
	return strings.Join(out, separator), true
}

// PageCounters carries document counters through successive page contexts.
// A local reset shadows the preceding value for that page alone.
type PageCounters map[string]int

func (c Computed) PageCounters() PageCounters {
	values := PageCounters{"page": 0}
	changes, _ := counterList(c.counters[0], 0)
	for _, ch := range changes {
		values[ch.name] = ch.value
	}
	delete(values, "pages")
	return values
}

func (values PageCounters) Apply(reset, increment, set string, page bool) PageCounters {
	local := make(PageCounters)
	changes, _ := counterList(reset, 0)
	for _, ch := range changes {
		local[ch.name] = ch.value
	}
	changes, _ = counterList(increment, 1)
	if page && !slices.ContainsFunc(changes, func(c counterChange) bool { return c.name == "page" }) {
		changes = append(changes, counterChange{name: "page", value: 1})
	}
	for _, ch := range changes {
		if ch.name == "pages" {
			continue
		}
		if _, ok := local[ch.name]; ok {
			local[ch.name] += ch.value
		} else {
			values[ch.name] += ch.value
		}
	}
	changes, _ = counterList(set, 0)
	for _, ch := range changes {
		if ch.name == "pages" {
			continue
		}
		if _, ok := local[ch.name]; ok {
			local[ch.name] = ch.value
		} else {
			values[ch.name] = ch.value
		}
	}
	for name, v := range values {
		if _, ok := local[name]; !ok {
			local[name] = v
		}
	}
	delete(local, "pages")
	return local
}

// styled returns the counter style with a name. A rule replaces a predefined
// style, except those that every page may rely on.
func (a *resolver) styled(name string, tree *html.Node) *counters.Style {
	folded := syntax.ASCIILower(name)
	if a != nil && !counters.Fixed(folded) {
		if counters.Predefined(folded) != nil {
			name = folded
		}
		for ; tree != nil; tree = a.scopes[tree.Parent] {
			if s := a.counterTrees[tree][name]; s != nil {
				return s
			}
		}
		if s := a.counterTrees[nil][name]; s != nil {
			return s
		}
	}
	return counters.Predefined(folded)
}

func (a *resolver) written(v int, kind string, tree *html.Node, flow *Computed) (text, prefix, suffix string) {
	var direction counters.Direction
	if flow != nil {
		direction = counters.Direction{Sideways: flow.Sideways, RTL: flow.RTL, BottomUp: flow.BottomUp, VerticalRL: flow.VerticalRL}
	}
	return counters.Lookup(a.styled).Format(v, kind, tree, direction)
}

func (a *resolver) counterValue(v int, kind string, node *html.Node, flow *Computed) string {
	var tree *html.Node
	if a != nil {
		tree = a.scopes[node]
	}
	text, _, _ := a.written(v, kind, tree, flow)
	return text
}

// CounterStyleName is the name in an @counter-style rule, if a page may
// define a style with it. Predefined names are lower case.
func CounterStyleName(text string) (string, bool) {
	name, ok, _ := standardValue("@counter-style/fallback", text)
	return name, ok && !syntax.WideKeyword(name) && !counters.Fixed(syntax.ASCIILower(name))
}
