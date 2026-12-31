package box

import (
	"cmp"
	"math"
	"slices"
	"unicode"
	"unicode/utf8"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/bidi"

	"golang.org/x/image/font"
)

// controls returns the characters that would give the content of a box the
// effect of its unicode-bidi, and those that end it. Any that takes its
// direction from what it holds is left to right if the box is a block, as that
// is already known.
func (b *Box) controls() (start, end []rune) {
	pick := func(ltr, rtl rune) rune {
		if b.Style.RTL {
			return rtl
		}
		return ltr
	}
	switch b.Style.Bidi {
	case "embed":
		return []rune{pick(bidi.LRE, bidi.RLE)}, []rune{bidi.PDF}
	case "bidi-override":
		return []rune{pick(bidi.LRO, bidi.RLO)}, []rune{bidi.PDF}
	case "isolate":
		return []rune{pick(bidi.LRI, bidi.RLI)}, []rune{bidi.PDI}
	case "isolate-override":
		return []rune{bidi.FSI, pick(bidi.LRO, bidi.RLO)}, []rune{bidi.PDF, bidi.PDI}
	case "plaintext":
		return []rune{bidi.FSI}, []rune{bidi.PDI}
	}
	return nil, nil
}

// edges reports whether an item is an edge of its box, and whether that is
// inside its margin.
func (it *Item) edges() (edge, inside bool) {
	edge = it.Text == "" && it.Frag == nil && it.Box.Kind == Inline
	return edge, edge && len(it.Chain) > 0 && it.Chain[len(it.Chain)-1] == it.Box
}

// isolates reports whether a box keeps what is in it apart from the order of
// what is around it.
func (b *Box) isolates() bool {
	if b.Kind == Text {
		return false
	} // Text runs share their containing element’s style.
	return b.Style.Bidi == "isolate" || b.Style.Bidi == "isolate-override" || b.Style.Bidi == "plaintext"
}

// order gives each item of a block's content its level, splitting those that
// run both ways. Each forced line break starts a new paragraph.
func (br *breaker) order() {
	block := br.parent.block()
	base := uint8(0)
	if block.Style.RTL {
		base = 1
	}
	plain := block.Style.Bidi == "plaintext"
	overridden := block.Style.Bidi == "bidi-override" || block.Style.Bidi == "isolate-override"
	var open []*Box
	var text []rune
	out := make([]Item, 0, len(br.tokens)+8)
	renumbered := make([]int, len(br.tokens)+1)
	begin := func() {
		text = text[:0]
		if overridden {
			start, _ := block.controls()
			text = append(text, start[len(start)-1])
		}
		for _, b := range open {
			start, _ := b.controls()
			text = append(text, start...)
		}
	}
	from := 0
	gaps := map[int]bool{} // places in the text where there is a space to the next letter
	for n := 0; n <= len(br.breaks); n++ {
		to := len(br.tokens)
		if n < len(br.breaks) {
			if br.breaks[n].sameParagraph {
				continue
			}
			to = br.breaks[n].at
		}
		begin()
		clear(gaps)
		at := make([]int, to-from) // where each item starts in the text
		for i := from; i < to; i++ {
			it := &br.tokens[i]
			at[i-from] = len(text)
			if it.Text == "" && it.Frag == nil && it.Width != 0 {
				gaps[len(text)] = true
			}
			switch _, inside := it.edges(); {
			case it.upright && it.Box.Style.UprightText:
				text = append(text, 'A')
			case it.upright:
				text = append(text, '\ufffc')
			case it.Text != "":
				text = append(text, []rune(it.Text)...)
			case it.Frag != nil:
				text = append(text, '\ufffc')
			case inside:
				start, end := it.Box.controls()
				if start == nil {
					break
				}
				if it.closing {
					text = append(text, end...)
					open = open[:max(0, len(open)-1)]
				} else {
					text = append(text, start...)
					open = append(open, it.Box)
				}
			}
		}
		// Upright characters resolve as strong L. Keep the original
		// text for joining and preserve its rune offsets.
		var order []rune
		if br.vertical && !br.sidewaysMode {
			for i, it := range br.tokens[from:to] {
				if it.Text == "" || it.upright || !it.Box.Style.UprightText {
					continue
				}
				if order == nil {
					order = slices.Clone(text)
				}
				j := at[i]
				for range it.Text {
					order[j] = 'A'
					j++
				}
			}
		}
		if order == nil {
			order = text
		}
		if plain {
			// One with no letters goes the way of the one before.
			if level, ok := bidi.Base(order); ok {
				base = level
			}
		}
		levels := bidi.Levels(order, base)
		joined := typography.Join(text, func(i int) bool { return gaps[i] || levels[i] != levels[i-1] })
		if joined != nil {
			typography.Ligate(joined, func(lam, alef int) font.Face {
				// The items that they are in start at or before them.
				in := func(i int) *styles.Inherited {
					n, _ := slices.BinarySearch(at, i+1)
					return &br.tokens[from+n-1].Box.Style.Inherited
				}
				a, b := in(lam), in(alef)
				if a.Style != b.Style || a.Fill() != b.Fill() || a.Style.Unligated() {
					return nil
				}
				return br.e.faces.Face(a.Style)
			})
		}
		for i := from; i < to; i++ {
			it := br.tokens[i]
			renumbered[i] = len(out)
			it.around, it.level = base, base
			if it.Text == "" || it.upright {
				if it.Frag != nil || it.upright {
					it.level = levels[at[i-from]]
				} else if _, inside := it.edges(); inside && it.Box.isolates() {
					k := at[i-from]
					if _, end := it.Box.controls(); it.closing {
						k += len(end) - 1
					}
					it.level = levels[k]
				}
				out = append(out, it)
				continue
			}
			// The characters that only set the order are left out.
			k, start := at[i-from], 0
			whole := it
			add := func(end int, last bool) {
				if start < end {
					it.cursive = false
					part := whole
					// Arabic and Syriac retain cursive joins under letter-spacing.
					// Measure and paint these runs without tracking, leaving spaces
					// as separate items with the specified spacing.
					if it.rtl() && br.tracked {
						r, _ := utf8.DecodeRuneInString(whole.Text[start:end])
						it.cursive = unicode.IsLetter(r) && unicode.In(r, unicode.Arabic, unicode.Syriac)
						part.cursive = it.cursive
					}
					if joined != nil {
						part.drawn = whole.join(joined[at[i-from]:])
					}
					if it.cursive || end-start < len(whole.Text) || part.drawn != "" {
						part = br.e.slice(part, start, end)
						it.Text, it.drawn, it.Width, it.part = part.Text, part.drawn, part.Width, part.part
						it.pull, it.kerned = 0, 0
					}
					it.hyphen = whole.hyphen && last
					if it.rtl() && it.drawn == "" {
						// Its letters are spaced in the order they are seen in.
						if turned, ok := typography.Turned(it.Text); ok && turned != it.Text {
							style, rest := it.style(), float64(0)
							_, it.Width = typography.MeasureFace(style, br.e.faces.Face(style), turned, &rest)
							it.part, it.pull, it.kerned = float32(rest), 0, 0
						}
					}
					out = append(out, it)
					it.soft, it.lead = false, 0
				}
				start = end
			}
			for j, r := range whole.Text {
				if bidi.Invisible(r) {
					add(j, false)
					start = j + utf8.RuneLen(r)
				} else if j == start {
					it.level = levels[k]
				} else if levels[k] != it.level {
					add(j, false)
					it.level = levels[k]
				}
				k++
			}
			add(len(whole.Text), true)
		}
		if br.tracked && from < to {
			markFragments(out[renumbered[from]:])
		}
		from = to
	}
	renumbered[len(br.tokens)] = len(out)
	// Text that runs the other way is not beside the letters it follows.
	var before *Item
	for i := range out {
		if it := &out[i]; it.Text != "" {
			if before != nil && before.level != it.level {
				before.kern(-before.kerned)
				before.pull = 0
			}
			before = it
		}
	}
	for i := range br.breaks {
		br.breaks[i].at = renumbered[br.breaks[i].at]
	}
	for i := range br.held {
		br.held[i].n = renumbered[br.held[i].n]
	}
	for i := range out {
		out[i].n = int32(i)
	}
	br.tokens = out
}

// A soft wrap can bring two pieces of an inline back together. Remember
// where they were separate fragments in the full paragraph so that spacing
// between them still comes from outside the fragmented inline.
func markFragments(items []Item) {
	levels := make([]uint8, 0, len(items))
	var content []int
	for i := range items {
		if trackedUnit(&items[i]) {
			levels = append(levels, items[i].level)
			content = append(content, i)
		}
	}
	var prev *Item
	for _, k := range bidi.Order(levels) {
		it := &items[content[k]]
		if prev != nil {
			for j, b := range it.Chain {
				if j >= len(prev.Chain) || prev.Chain[j] != b {
					it.fragment = uint16(j + 1)
					break
				}
			}
		}
		prev = it
	}
}

// join returns an item's text with the forms given for its letters, or nothing
// if that is the same.
func (it *Item) join(forms []rune) string {
	forms = forms[:utf8.RuneCountInString(it.Text)]
	if string(forms) == it.Text {
		return ""
	}
	return string(forms)
}

// shown returns part of an item's text as it is drawn.
func (it *Item) shown(from, to int) string {
	if it.drawn == "" {
		return it.Text[from:to]
	}
	start := utf8.RuneCountInString(it.Text[:from])
	n := utf8.RuneCountInString(it.Text[from:to])
	return string([]rune(it.drawn)[start : start+n])
}

// kern moves the text after an item towards its last letter, or away.
func (it *Item) kern(by unit) {
	it.kerned += by
	it.Width += by
}

// slice returns an item with only part of its text.
func (e *engine) slice(it Item, from, to int) Item {
	style := it.style()
	return it.slice(from, to, style, e.faces.Face(style), nil)
}

func (it Item) slice(from, to int, style typography.Style, face font.Face, widths *typography.Advances) Item {
	drawn := it.shown(from, to)
	it.Text = it.Text[from:to]
	var part float64
	drawn, it.Width = typography.MeasureCached(widths, style, face, drawn, &part)
	it.part, it.pull, it.kerned = float32(part), 0, 0
	if it.drawn = drawn; drawn == it.Text {
		it.drawn = ""
	}
	return it
}

// block returns the block that an anonymous one is part of.
func (b *Box) block() *Box {
	for b.Node == nil && b.Parent != nil && b.Parent.Format == Flow {
		b = b.Parent
	}
	return b
}

// spaces returns the space on each side of the items of a line, as seen.
func spaces(items []Item) (left, right []unit) {
	left, right = make([]unit, len(items)), make([]unit, len(items))
	solid := func(it Item) bool { return it.Text != "" || it.Frag != nil }
	before := -1
	for i, it := range items {
		if it.lead != 0 {
			next := i + max(0, slices.IndexFunc(items[i:], solid))
			// Text that runs the other way is turned round without the space
			// before it, which stays at the end of what it follows.
			at, edge, side, other := next, i, left, right
			if before >= 0 && items[before].level < items[next].level {
				at, edge, side, other = before, i-1, right, left
			}
			if items[at].rtl() {
				side = other
			}
			// It goes outside the edge of a box, if that is on the same side.
			if items[edge].Box.Style.RTL == items[at].rtl() {
				at = edge
			}
			side[at] += it.lead
		}
		if solid(it) {
			before = i
		}
	}
	return left, right
}

// reorder puts the items of a line in the order they are seen in, from start.
// They stay in the order they were written in, and only their places change.
func reorder(items []Item, start unit) { reorderTracked(items, start, nil) }
func reorderTracked(items []Item, start unit, block *Box) unit {
	// Boxes go round what is in them, wherever that ends up.
	held := map[*Box]bool{}
	for i := range items {
		if edge, _ := items[i].edges(); !edge {
			for _, b := range items[i].Chain {
				held[b] = true
			}
		}
	}
	type part struct{ before, after []int }
	parts := make([]part, len(items))
	var levels []uint8
	var content, edges []int
	for i := range items {
		it := &items[i]
		if edge, _ := it.edges(); edge && held[it.Box] {
			edges = append(edges, i)
			if _, inside := it.edges(); inside && it.Box.isolates() {
				// It keeps the text inside from being turned round with that outside.
				content, levels = append(content, i), append(levels, it.level)
			}
			continue
		}
		level := it.level
		if it.Text == "" && it.Frag == nil && len(levels) > 0 {
			level = levels[len(levels)-1]
		}
		content, levels = append(content, i), append(levels, level)
	}
	// Spaces that hang past the end keep to the direction of the paragraph. As in
	// Chrome and Firefox, those of break-spaces, which don't hang, stay by the text.
	for k := len(content) - 1; k >= 0; k-- {
		if it := &items[content[k]]; (!it.space || it.Box.Style.BreakSpaces) && !it.hangs && (it.Text != "" || it.Frag != nil) {
			break
		}
		levels[k] = items[content[k]].around
	}
	order := bidi.Order(levels)
	first, last := map[*Box]int{}, map[*Box]int{} // as seen
	for _, k := range order {
		i := content[k]
		if edge, _ := items[i].edges(); edge && held[items[i].Box] {
			continue
		}
		for _, b := range items[i].Chain {
			if _, ok := first[b]; !ok {
				first[b] = i
			}
			last[b] = i
		}
	}
	// The innermost edges go on first.
	depth := func(i int) int {
		if _, inside := items[i].edges(); inside {
			return 2 * len(items[i].Chain)
		}
		return 2*len(items[i].Chain) + 1
	}
	slices.SortStableFunc(edges, func(a, b int) int { return cmp.Compare(depth(b), depth(a)) })
	for _, i := range edges {
		it := &items[i]
		if it.closing == it.Box.Style.RTL {
			p := &parts[first[it.Box]]
			p.before = append(p.before, i)
		} else {
			p := &parts[last[it.Box]]
			p.after = append(p.after, i)
		}
	}
	left, right := spaces(items)
	var change unit
	if block != nil {
		visual := make([]int, len(order))
		for j, k := range order {
			visual[j] = content[k]
		}
		change = trackLine(items, block, visual, left)
		for _, i := range visual {
			if starts := parts[i].before; len(starts) > 0 && left[i] != 0 {
				edge := starts[len(starts)-1]
				left[edge] += left[i]
				left[i] = 0
			}
		}
	}
	x := start
	// Round where each item ends, from the exact widths of all those up to it as
	// seen. The same words then look the same whatever order they are written in,
	// and nothing comes between them.
	rest := float64(0)
	put := func(i int) {
		it := &items[i]
		if it.Text == "\t" {
			rest = 0
			it.part = 0
		}
		before := roundRest(rest)
		rest += float64(it.part)
		it.Width += roundRest(rest) - before
		it.part = 0
		it.X = x + left[i]
		x += left[i] + it.Width + right[i]
	}
	for _, k := range order {
		i := content[k]
		if edge, _ := items[i].edges(); edge && held[items[i].Box] {
			continue
		}
		for _, e := range slices.Backward(parts[i].before) {
			put(e)
		}
		put(i)
		for _, e := range parts[i].after {
			put(e)
		}
	}
	return change
}

// roundRest rounds what is left out of some widths. Half goes up, as it does when
// a run carries it from word to word, allowing for sums that come just short.
func roundRest(rest float64) unit {
	return unit(math.Floor(rest + 0.501))
}

// ends returns the sides that an inline box starts and ends at.
func (b *Box) ends() (first, last int) {
	if b.Style.Sideways {
		if startsBottom(b.Style) {
			return 2, 0
		}
		return 0, 2
	}
	if b.Style.RTL {
		return 1, 3
	}
	return 3, 1
}

// rtl reports whether an item's text runs right to left.
func (it *Item) rtl() bool { return it.level&1 == 1 }
