package style

import (
	"cmp"
	"image/color"
	"maps"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Apply lower priorities first. Invalid declarations leave the previous
// supported value intact. Inline declarations win within each importance tier.
// The rules for a first letter are returned, as its text is not known yet.
func (a *resolver) resolve(n *html.Node, c, parent *Computed, root float64, styles Map, peers *peerWalk) (letter []cascade.Rule) {
	a.element = n
	var requested, fileButton []cascade.Rule
	var details, innerBefore, innerAfter, innerLine, innerLetter []cascade.Rule
	var beforeMarker, afterMarker []cascade.Rule
	var line, highlighted, column, marked, hint, veil, transition []cascade.Rule
	groups, before, after := a.matched[:0], a.before[:0], a.after[:0]
	indices := a.index[""].Indices
	a.candidates = a.candidates[:0]
	var trees []*html.Node
	depth := 0
	if a.scopes != nil {
		trees, depth = shadow.Within(a.scopes, n), a.depth(n)
	}
	add := func(name string) {
		if bucket := a.index[name]; bucket != nil && bucket.Last != n {
			bucket.Last = n
			// Reuse these lookups when entering and leaving the subtree.
			if name != "" {
				a.path = append(a.path, bucket)
			}
			if name != "" && (trees == nil || slices.Contains(trees, nil)) {
				a.candidates = append(a.candidates, bucket.Indices...)
			}
			if bucket.Shadow != nil {
				for _, root := range trees {
					a.candidates = append(a.candidates, bucket.Shadow[root]...)
				}
			}
		}
	}
	a.elementKeys(n, add)
	if n.Parent != nil && n.Parent.Type == html.DocumentNode {
		add(":root")
	}
	if a.byAttr {
		for _, attr := range n.Attr {
			add("[" + syntax.ASCIILower(attr.Key))
		}
	}
	if trees != nil {
		add("")
		if !slices.Contains(trees, nil) {
			indices = nil
		}
	}
	if len(a.candidates) > 0 {
		// Restore cascade order, even for repeated class names.
		a.candidates = append(a.candidates, indices...)
		slices.Sort(a.candidates)
		indices = a.candidates
	}
	key := peerKey{tag: n.DataAtom}
	for _, i := range indices {
		candidate := &a.rules[i]
		if a.budget <= 0 {
			break
		}
		// The base cascade normally omits measured selectors altogether.
		// Discover dependencies without consuming its matching budget.
		if candidate.Measured && a.metrics == nil {
			if p := a.probe; p != nil && p.budget > 0 {
				if candidate.Ancestor != nil && candidate.Ancestor.Depth == 0 {
					p.budget--
				} else if _, ok := candidate.Match(n, &p.budget); ok {
					if candidate.Pseudo == "" {
						p.record(n, candidate.Query, false)
					} else {
						p.add(n)
					}
				}
			}
			continue
		}
		// A theme can set hundreds of properties on every ::backdrop. Don't
		// spend the budget on them for elements that never have one.
		has := hasPseudo(n, candidate.Pseudo)
		if !has && (a.reading == nil || a.reading.node != n) {
			continue
		}
		if candidate.Ancestor != nil && candidate.Ancestor.Depth == 0 {
			a.budget--
			continue
		}
		if hops, ok := candidate.Match(n, &a.budget); ok {
			rule := *candidate
			rule.Hops = hops
			if rule.Query != "" {
				// An element can be the container of its own pseudo-elements.
				if rule.Pseudo == "" {
					a.queryFor = c
					matched := a.containerMatches(n.Parent, nil, rule.Query, styles)
					a.queryFor = nil
					if a.probe != nil {
						a.probe.record(n, rule.Query, matched)
					}
					if !matched {
						continue
					}
				} else if a.probe != nil {
					a.probe.add(n)
				}
			}
			a.budget -= len(rule.Declarations)
			if a.budget >= 0 {
				if read := a.reading; read != nil && read.node == n && rule.Pseudo != "" {
					key := rule.Pseudo
					if read.onlyChild {
						key = strings.TrimSuffix(key, ":only-child")
					}
					key, classes, _ := strings.Cut(key, "\x00")
					if (read.name == key || read.wildcard == key) && read.image.matches(classes) {
						requested = append(requested, rule)
					}
				}
				if !has {
					continue
				}
				if peers != nil {
					if len(groups) >= len(key.rules) || !peers.safe[i] {
						key.tag = 0
					} else {
						key.rules[len(groups)] = uint32(i + 1)
					}
				}
				switch rule.Pseudo {
				case "details-content:hover":
					if summary, _ := state.Details(n); summary != nil {
						if _, onSummary := state.Attr(summary, state.HoverMark); onSummary {
							continue
						}
					}
					fallthrough
				case "details-content":
					details = append(details, rule)
				case "details-content::before":
					innerBefore = append(innerBefore, rule)
				case "details-content::after":
					innerAfter = append(innerAfter, rule)
				case "details-content::first-line":
					innerLine = append(innerLine, rule)
				case "details-content::first-letter":
					innerLetter = append(innerLetter, rule)
				case "after":
					after = append(after, rule)
				case "column":
					column = append(column, rule)
				case "before":
					before = append(before, rule)
				case "first-letter":
					// Its text might be inside a subtree a query will hide.
					if a.probe != nil {
						a.probe.full = true
					}
					letter = append(letter, rule)
				case "first-line":
					line = append(line, rule)
				case "file-selector-button":
					fileButton = append(fileButton, rule)
				case "placeholder":
					hint = append(hint, rule)
				case "view-transition":
					transition = append(transition, rule)
				case "backdrop":
					veil = append(veil, rule)
				case "before::marker":
					beforeMarker = append(beforeMarker, rule)
				case "after::marker":
					afterMarker = append(afterMarker, rule)
				case "marker":
					marked = append(marked, rule)
				case "":
					groups = append(groups, rule)
				default:
					if a.highlight != nil && (a.highlight.name == rule.Pseudo || rule.Pseudo == "highlight(*)") {
						highlighted = append(highlighted, rule)
					}
				}
			}
		}
	}
	for _, group := range [][]cascade.Rule{groups, line, letter, before, after, marked, beforeMarker, afterMarker, column, hint, fileButton, veil, transition, highlighted, details, innerBefore, innerAfter, innerLine, innerLetter} {
		cascade.OrderScopes(group)
	}
	if len(before) > 0 && n.DataAtom == atom.Body && !slices.ContainsFunc(before, func(r cascade.Rule) bool { return r.Query != "" }) {
		c.Illustration = illustration(before, root, a.width)
	}
	if inline, ok := state.Attr(n, "style"); ok {
		if len(inline) <= a.bytes {
			a.bytes -= len(inline)
			groups = append(groups, cascade.Rule{Declarations: parser.Declarations(inline), Depth: depth})
			if peers != nil && !simpleRule(&groups[len(groups)-1]) {
				key.tag = 0
			}
		} else {
			key.tag = 0
			if a.probe != nil {
				a.probe.full = true
			}
		}
	}
	if a.trace == nil {
		a.matched, a.before, a.after = groups, before, after
	}
	a.part = ""
	if peers != nil {
		if prior := peers.match(n, parent, key); prior != nil {
			*c = styles[prior]
			// The value is shared, but a later transition needs its own clock.
			if a.watched() {
				a.moves()
			}
			a.part = unwatched
			clear(groups)
			return nil
		}
	}

	// What is directly in a shadow root inherits from the host.
	from := parent
	if a.host != nil && n.Parent.Data == state.ShadowRoot {
		from = a.host
	}
	// The SVG renderer inherits paint inside the drawing. Carry paint
	// through the HTML ancestors up to the drawing's root as well.
	if n.Parent.Namespace == "" {
		c.SVGStroke, c.SVGFill = from.SVGStroke, from.SVGFill
		for key, v := range from.SVGLine {
			if strings.HasPrefix(key, "stroke-") || key == "fill-opacity" {
				if c.SVGLine == nil {
					c.SVGLine = map[string]string{}
				}
				c.SVGLine[key] = v
			}
		}
	}
	a.applyRules(c, from, root, groups, a.metrics[n].ScrollableY)
	// A fullscreen element other than the document root fills the viewport,
	// independently of its authored position and size.
	if state.Flagged(n, "fullscreen") && n.Parent != nil && n.Parent.Type != html.DocumentNode {
		c.Overlay = true
		c.Position = "fixed"
		c.BorderBox = true
		c.Margin = Edges{}
		c.MinWidth, c.MinHeight, c.MaxWidth, c.MaxHeight = Length{}, Length{}, Length{}, Length{}
		apply(c, "inset", "0", root)
		apply(c, "width", "100%", root)
		apply(c, "height", "100%", root)
		apply(c, "transform", "none", root)
	}
	if n.Namespace == "svg" {
		// Resolve font units in user space, before SVG's viewport transform.
		var geometry map[string]string
		for _, attr := range n.Attr {
			switch attr.Key {
			case "x1", "x2", "y1", "y2", "cx", "cy", "rx", "ry", "r":
				if attr.Namespace != "" || !fontRelative(attr.Val, true) {
					continue
				}
				if v, ok := a.numbers(c, from, root, attr.Key, attr.Val); ok {
					if geometry == nil {
						geometry = make(map[string]string, len(c.SVGLine)+1)
						maps.Copy(geometry, c.SVGLine)
						c.SVGLine = geometry
					}
					geometry[attr.Key] = v
				}
			}
		}
	}
	// An inline box on the first line of a block inherits the colour and font of
	// its ::first-line, which currentcolor and lengths such as 1em then follow.
	up := parent.OnFirstLine
	if up == nil && (parent.Display == Block || parent.Display == InlineBlock) {
		if up = parent.FirstLine; up == nil && parent.lineAbove != nil && parent.lineAbove.Colour != parent.Colour {
			// Only the colour comes from the line of a block further out.
			look, line := *parent, parent.lineAbove
			look.Colour, look.writtenColour, look.spacedColour = line.Colour, line.writtenColour, line.spacedColour
			up = &look
		}
	}
	if (parent.FirstLine != nil || parent.lineAbove != nil) && c.Display == Block && starts(n) {
		if c.lineAbove = parent.FirstLine; c.lineAbove == nil {
			c.lineAbove = parent.lineAbove
		}
	}
	if up != nil && (up.Colour != parent.Colour || up.Style != parent.Style || len(up.Lines) != len(parent.Lines)) {
		from := parent.Inherited
		from.Style, from.Families, from.Weight, from.Line = up.Style, up.Families, up.Weight, up.Line
		first := defaults(n, from)
		first.viewport, first.viewportHeight = c.viewport, c.viewportHeight
		if first.Colour == parent.Colour {
			first.Colour, first.writtenColour, first.spacedColour = up.Colour, up.writtenColour, up.spacedColour
		}
		a.applyRules(&first, up, root, groups, false)
		if first.Display == Inline && (first.Colour != c.Colour || first.Style != c.Style || len(first.Lines) != len(c.Lines)) {
			c.OnFirstLine = &first
		}
	}
	if c.SelfScrollTimeline && a.probe != nil {
		a.probe.add(n)
	}
	if c.Vertical == "" && c.Raise == 0 && n.Namespace == "" {
		switch n.DataAtom {
		case atom.Thead, atom.Tbody, atom.Tfoot:
			c.Vertical = "middle"
		case atom.Tr, atom.Td, atom.Th:
			// In XML a row may be a direct child of an inline table.
			// The table's own baseline alignment applies outside the grid.
			if n.DataAtom == atom.Tr && n.Parent != nil && n.Parent.DataAtom == atom.Table {
				c.Vertical = "middle"
			} else {
				c.Vertical = cmp.Or(parent.Vertical, "middle")
			}
		}
	}
	if !a.xmlDocument && n.DataAtom == atom.Form && n.Namespace == "" && n.Parent != nil {
		switch n.Parent.DataAtom {
		case atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr:
			c.setDisplay("none")
		}
	}
	if n.DataAtom == atom.Select && c.BaseSelect {
		if !c.DisplaySet {
			c.setDisplay("inline-flex")
		}
		if !c.MinWidth.Set && c.Width.Set && !c.Width.Auto {
			c.MinWidth = Length{Set: true, Value: 24}
		}
		if !c.MinHeight.Set {
			c.MinHeight = Length{Set: true, Value: 24}
		}
	}
	if n.DataAtom == atom.Select && !c.NoAppearance && !c.BaseSelect {
		if _, multiple := state.Attr(n, "multiple"); !multiple {
			if size, _ := state.Attr(n, "size"); size == "" || size == "1" {
				c.Line = Length{}
			}
		}
	}
	c.settleDisplay(n, parent)
	c.settleContainment(n)
	if c.Sideways {
		c.QueryPaddingBasis = a.metrics[n].PaddingBasis
	}
	if c.SizeContainer {
		c.QueryFloatBands = a.metrics[n].FloatBands
	}
	a.part = unwatched
	for _, group := range []*[]cascade.Rule{&line, &letter, &before, &after, &marked, &beforeMarker, &afterMarker, &column, &hint, &fileButton, &highlighted, &requested, &veil, &details} {
		*group = slices.DeleteFunc(*group, func(r cascade.Rule) bool {
			return r.Query != "" && !a.containerMatches(n, c, r.Query, styles)
		})
	}
	if c.Contents {
		c.Picture, c.Drawn = ImageSource{}, nil
	}
	if !c.JustifyStated && parent.JustifyLegacy {
		c.JustifyItems, c.JustifyLegacy = parent.JustifyItems, true
	}
	// The parent's alignment, with its start and end as the sides they are there.
	for _, align := range []*string{&c.Align, &c.AlignLast} {
		if *align != "match-parent" {
			continue
		}
		side := cmp.Or(parent.Align, "start")
		if align == &c.AlignLast {
			c.matchLast = true
			if parent.AlignLast != "" {
				side = parent.AlignLast
			} else if side == "justify" {
				side = "start"
			}
		}
		switch {
		case a.root == nil: // the root has no parent to match
		case side == "start" && parent.RTL || side == "end" && !parent.RTL:
			side = "right"
		case side == "start" || side == "end":
			side = "left"
		}
		*align = side
	}
	if c.Quotes == "match-parent" {
		if c.Quotes = parent.Quotes; c.Quotes == "" {
			var pairs []string
			for _, pair := range languageQuotes(state.Language(state.TreeParent(state.TreeParent(n)), &a.budget)) {
				pairs = append(pairs, syntax.StringText(pair[0]), syntax.StringText(pair[1]))
			}
			c.Quotes = strings.Join(pairs, " ")
		}
	}
	if a.trace == nil {
		clear(groups)
	}
	if a.highlight != nil {
		a.highlight.add(a, n, c, root, highlighted)
	}
	if a.trace != nil && a.trace.node == n {
		a.trace.done = true
		a.trace.groups = groups
		a.trace.vars = c.vars
		a.trace.parentSize = parent.Size
		a.trace.root = root
		a.trace.numbers = func(name, value string) (string, bool) { return a.numbers(c, parent, root, name, value) }
	}
	if read := a.reading; read != nil && read.node == n {
		if read.parent != nil {
			c = read.parent
		}
		cascade.OrderScopes(requested)
		node := &html.Node{Type: html.ElementNode, Data: "::" + read.name, Parent: n}
		sc := defaults(node, c.Inherited)
		sc.viewport, sc.viewportHeight = a.width, a.height
		a.part = node.Data
		if c.Display == None {
			a.part = unwatched
		}
		a.applyRules(&sc, c, root, requested, false)
		a.part = unwatched
		sc.settleDisplay(node, c)
		if read.name == "marker" && !c.ListInside && c.Display != Inline {
			sc.setDisplay("inline-block")
		}
		if (read.name == "before" || read.name == "after") && contentText(sc.Content) == "normal" {
			sc.Content = "none" // as they compute it
		}
		read.style = &sc
		return nil
	}
	if c.Display == None {
		return nil
	}
	control := n.DataAtom == atom.Input || n.DataAtom == atom.Textarea || n.DataAtom == atom.Select
	if control || c.Display != Block && c.Display != InlineBlock || c.Contents {
		letter, line = nil, nil
	}
	if len(column) > 0 {
		look := Computed{Inherited: c.Inherited}
		a.applyRules(&look, c, root, column, false)
		c.ColumnSnap = look.Snap
	}
	a.part = "::first-line"
	if len(line) > 0 || len(a.played()) > 0 {
		first := defaults(&html.Node{Type: html.ElementNode, Data: a.part, Parent: n}, c.Inherited)
		first.viewport, first.viewportHeight = a.width, a.height
		a.applyRules(&first, c, root, line, false)
		first.setDisplay("inline")
		c.FirstLine = &first
	}
	a.part = unwatched
	if len(fileButton) > 0 && n.DataAtom == atom.Input {
		look := Computed{Inherited: c.Inherited}
		look.button() // turned around by a direction of right to left
		look.Margin[1] = Length{Set: true, Value: 4}
		a.applyRules(&look, c, root, fileButton, false)
		if look.Display != None {
			look.setDisplay("inline-block") // it is always in line with the name of the file
		}
		look.Float, look.Position = "", ""
		c.FileButton = &look
	}
	if len(hint) > 0 {
		look := Computed{Inherited: c.Inherited}
		look.Colour = color.RGBA{117, 117, 117, 255}
		previous := a.part
		a.part = "::placeholder"
		a.applyRules(&look, c, root, hint, false)
		a.part = previous
		c.Placeholder = &look.Inherited
	}
	generated := func(c *Computed, kind string, group []cascade.Rule) *html.Node {
		if n.DataAtom != atom.Q && (len(group) == 0 || !a.whole && !cascade.GeneratesContent(group)) {
			return nil
		}
		marker := beforeMarker
		if kind == "::after" {
			marker = afterMarker
		}
		node := &html.Node{Type: html.ElementNode, Data: kind, Parent: n}
		sc := defaults(node, c.Inherited)
		sc.viewport = a.width
		sc.viewportHeight = a.height
		a.part = kind
		content := a.applyRules(&sc, c, root, group, false)
		sc.settleDisplay(node, c)
		sc.settleContainment(node)
		a.part = unwatched
		// One with no box still has a style that scripts can read.
		unboxed := func() *html.Node {
			if a.motion != nil {
				delete(a.motion.next, part{a.motion.node(n), kind}) // which ends what moved it
			}
			if a.whole {
				// On ::before and ::after normal computes to none.
				if sc.Content == "" || strings.EqualFold(sc.Content, "normal") {
					sc.Content = "none"
				}
				c.unboxed[map[string]int{"::before": 0, "::after": 1}[kind]] = &sc
			}
			return nil
		}
		if sc.Display == None {
			return unboxed()
		}
		if content == "" && n.DataAtom == atom.Q {
			content = map[string]string{"::before": "open-quote", "::after": "close-quote"}[kind]
		}
		// One with no content has no box, and so does nothing to counters.
		if v := syntax.ASCIILower(strings.TrimSpace(content)); v == "" || v == "none" || v == "normal" {
			return unboxed()
		}
		// Counters in ::after see what the children did to them.
		if kind == "::after" && a.none == 0 && (sc.counters != [3]string{} || sc.ListItem || strings.Contains(content, "counter") || strings.Contains(content, "quote")) {
			quoted := a.quoted
			_, ok := a.generated(n, &sc, content, a.budget)
			a.quoted = quoted
			if !ok {
				return nil
			}
			if a.late == nil {
				a.late = map[*html.Node]func(){}
			}
			a.late[n] = func() {
				a.count(node, &sc)
				if sc.ListItem {
					a.marker(node, &sc, root, marker, styles)
				}
				items, _ := a.generated(n, &sc, content, a.budget)
				a.fill(node, &sc, items, styles)
				styles[node] = sc
			}
			styles[node] = sc
			return node
		}
		a.count(node, &sc)
		if sc.ListItem && a.none == 0 {
			a.marker(node, &sc, root, marker, styles)
		}
		items, ok := a.generated(n, &sc, content, a.budget)
		if !ok {
			return nil
		}
		a.fill(node, &sc, items, styles)
		styles[node] = sc
		return node
	}
	a.count(n, c)
	if c.Within&ContainStyle != 0 {
		a.fence = len(a.counters)
	}
	if c.ListItem && n.DataAtom != atom.Fieldset && a.none == 0 {
		a.marker(n, c, root, marked, styles)
		if a.probe != nil && c.Marker != nil {
			a.probe.markers = true
		}
	}
	if c.Illustration == nil {
		c.Before = generated(c, "::before", before)
	}
	c.After = generated(c, "::after", after)
	if n.DataAtom == atom.Details {
		node := &html.Node{Type: html.ElementNode, Data: "::details-content", Parent: n}
		sc := defaults(node, c.Inherited)
		sc.viewport, sc.viewportHeight = a.width, a.height
		sc.setDisplay("block")
		if _, open := state.Attr(n, "open"); !open {
			sc.Visibility = "hidden"
		}
		a.part = node.Data
		a.applyRules(&sc, c, root, details, false)
		sc.settleDisplay(node, c)
		sc.settleContainment(node)
		if len(innerLine) > 0 {
			first := Computed{Inherited: sc.Inherited}
			a.applyRules(&first, &sc, root, innerLine, false)
			first.setDisplay("inline")
			sc.FirstLine = &first
		}
		a.part = unwatched
		sc.Before = generated(&sc, "::before", innerBefore)
		sc.After = generated(&sc, "::after", innerAfter)
		c.DetailsContent = node
		styles[node] = sc
		if len(innerLetter) > 0 {
			if a.late == nil {
				a.late = map[*html.Node]func(){}
			}
			prior := a.late[n]
			a.late[n] = func() {
				a.firstLetter(node, innerLetter, root, styles)
				if prior != nil {
					prior()
				}
			}
		}
	}
	if len(transition) > 0 {
		sc := defaults(&html.Node{Type: html.ElementNode, Data: "::view-transition", Parent: n}, c.Inherited)
		sc.viewport, sc.viewportHeight = a.width, a.height
		a.part = "::view-transition"
		a.applyRules(&sc, c, root, transition, false)
		a.part = unwatched
		if sc.Display != None && !sc.Invisible {
			c.TransitionBackground = sc.Background
		}
	}
	if c.Overlay && c.Display != None {
		// What is in the top layer has a box behind it that fills the window.
		node := &html.Node{Type: html.ElementNode, Data: "::backdrop", Parent: n}
		sc := defaults(node, c.Inherited)
		sc.viewport, sc.viewportHeight = a.width, a.height
		apply(&sc, "display", "block", root)
		apply(&sc, "position", "fixed", root)
		apply(&sc, "inset", "0", root)
		sc.Overlay = true
		_, popover := state.Attr(n, "popover")
		popover = popover && !state.Flagged(n, "modal")
		// A popover backdrop lets clicks reach the page underneath.
		sc.Untouchable = popover
		if state.Flagged(n, "fullscreen") {
			apply(&sc, "background-color", "black", root)
		} else if n.DataAtom == atom.Dialog && !popover {
			apply(&sc, "background-color", "rgba(0, 0, 0, 0.1)", root)
		}
		a.part = "::backdrop"
		a.applyRules(&sc, c, root, veil, false)
		a.part = unwatched
		sc.settleDisplay(node, c)
		sc.settleContainment(node)
		if sc.Display != None {
			styles[node] = sc
			c.Behind = node
		}
	}
	return letter
}

// hasPseudo reports whether an element can have a pseudo-element, for those
// that only some have.
func hasPseudo(n *html.Node, name string) bool {
	if strings.HasPrefix(name, "details-content") {
		return n.DataAtom == atom.Details
	}
	switch name {
	case "placeholder":
		return n.DataAtom == atom.Input || n.DataAtom == atom.Textarea
	case "view-transition":
		return state.Flagged(n, "active-view-transition")
	case "backdrop":
		_, popover := state.Attr(n, "popover")
		return popover || n.DataAtom == atom.Dialog || state.Flagged(n, "modal") || state.Flagged(n, "fullscreen")
	}
	return true
}
