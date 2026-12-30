package box

import (
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/flex"
	"github.com/elsebrowser/else/internal/render/control"

	"golang.org/x/net/html/atom"
)

func (b *Box) emptyFlex() bool {
	return len(b.Children) == 0 && (b.Format == FlexRow || b.Format == FlexColumn)
}

// An empty editable flex container reserves a line along its block axis.
func (e *engine) emptyFlexLine(b *Box) unit {
	if b.Node != nil {
		if v, ok := state.Attr(b.Node, "contenteditable"); ok && (v == "" || strings.EqualFold(v, "true") || strings.EqualFold(v, "plaintext-only")) {
			line := e.leading(&b.Style.Inherited)
			return line.rise + line.drop
		}
	}
	return 0
}

// slot is a flex item. Its sizes along the line are those of its margin box, in
// units.
type slot struct {
	box  *Box
	in   input
	frag *Fragment
	size unit
	flex.Item
}

func cappedBasis(c *styles.Computed) bool {
	return c.Grow == 0 && c.Shrink > 0 && definite(c.Basis)
}

// item works out how a flex item wants to be sized along a row.
// The height is that of the row, or -1 if it isn't known.
func (e *engine) item(k *Box, w, h unit, indefinite bool) slot {
	c := k.Style
	u := used(k, w)
	inside := u.inner(1, 3)
	outside := u.margin[1] + u.margin[3]
	lo, hi := e.widths(k, u, w)
	across, _ := k.shrinks()
	// A resolved basis (or width) and a non-content minimum settle
	// both ends of the clamp without measuring the subtree.
	var least, most unit
	contentBasis := indefinite && c.Basis.DependsOnBase()
	if contentBasis || k.Format == Table || c.Basis.Keyword != 0 || !set(c.Basis) && !set(c.Width) || lo < 0 && !across {
		least, most = e.flexContent(k, u, w, h)
	}
	size := func(l styles.Length) unit { return borderWidth(l, w, inside, c.BorderBox) }
	base := most
	switch {
	case contentBasis: // A percentage of an indefinite block size takes the content size.
	case c.Basis.Keyword != 0:
		base = k.keyword(c.Basis, u, w, least-inside, most-inside) + inside
	case set(c.Basis):
		base = size(c.Basis)
	case set(c.Width):
		base = size(c.Width)
	case c.Width.Keyword != 0:
		base = k.keyword(c.Width, u, w, least-inside, most-inside) + inside
	}
	if lo < 0 {
		// The automatic minimum is the content, or a smaller width given.
		if lo = least; set(c.Width) {
			lo = min(lo, size(c.Width))
		} else if fills(c.Width) {
			lo = min(lo, base)
		}
		// In an intrinsic row an item that can only shrink cannot
		// request extra space beyond its definite basis.
		if k.Parent != nil && intrinsicSize(k.Parent.Style.Width) && cappedBasis(c) {
			lo = min(lo, base)
		}
		if lo = min(lo, hi); across {
			lo = 0
		}
	}
	if k.Format == Table {
		lo = max(lo, least)
	}
	lo = max(lo, inside)
	return slot{box: k, Item: flex.Item{
		Base: float64(base + outside), Pad: float64(inside + outside),
		Min: float64(lo + outside), Max: float64(max(lo, hi) + outside),
		Grow: c.Grow, Shrink: c.Shrink,
	}}
}

func (e *engine) flexContent(k *Box, u edges, w, h unit) (unit, unit) {
	c := k.Style
	inside := u.inner(1, 3)
	a, z := e.content(k)
	least, most := a+inside, z+inside

	upright := u.inner(0, 2)
	row := space(w)
	if row.height = h; h >= 0 && (k.Replaced || k.verticalFloats()) {
		if align := itemAlignment(k, k.Parent.Style.AlignItems); alignment.Stretched(align) && !k.Parent.Style.Wrap && automatic(c.Height) && !c.Margin[0].Auto && !c.Margin[2].Auto {
			// A definite stretched height determines the width of a
			// picture and how many columns vertical floats occupy.
			row.forceH = max(0, h-u.margin[0]-u.margin[2])
			if set(c.MaxHeight) {
				row.forceH = min(row.forceH, borderHeight(c.MaxHeight, h, upright, c.BorderBox))
			}
			if set(c.MinHeight) {
				row.forceH = max(row.forceH, borderHeight(c.MinHeight, h, upright, c.BorderBox))
			}
		}
	}
	if k.Replaced {
		most = e.replaced(unsized(k), row, inside, upright).X + inside
		least = most
	} else if row.forceH >= 0 {
		most = e.floatAcross(k, nil, max(0, z), max(0, row.forceH-upright)) + inside
		least = most
	}
	if k.ratio() > 0 {
		// The item's height, if it is known, gives it a width.
		tall := k.contentHeight(c.Height, h, u, -1)
		if tall < 0 && h >= 0 && !k.Parent.Style.Wrap && automatic(c.Height) && alignment.Stretched(itemAlignment(k, k.Parent.Style.AlignItems)) && !c.Margin[0].Auto && !c.Margin[2].Auto {
			tall = max(0, h-u.margin[0]-u.margin[2]-upright)
		}
		low := k.matched(a, tall, h, u)
		z = k.matched(z, tall, h, u)
		if k.holdsContent() {
			// A limit on its height is one on the width its content needs.
			a = k.matched(a, -1, h, u)
			low, z = max(low, a), max(z, a)
		}
		least, most = low+inside, z+inside
	}
	return least, most
}

// unsized is a picture without the width it was given, or the limits on it.
func unsized(k *Box) *Box {
	bare, style := *k, *k.Style
	style.Width, style.MinWidth, style.MaxWidth = styles.Length{Set: true, Auto: true}, styles.Length{}, styles.Length{}
	bare.Style = &style
	return &bare
}

// unraised is a picture without the height it was given, or the limits on it.
func unraised(k *Box) *Box {
	bare, style := *k, *k.Style
	style.Height, style.MinHeight, style.MaxHeight = styles.Length{Set: true, Auto: true}, styles.Length{}, styles.Length{}
	bare.Style = &style
	return &bare
}

func sizeLine(items []slot, space unit) {
	sizes := flex.Sizes(len(items), space, func(i int) *flex.Item { return &items[i].Item })
	for i, size := range sizes {
		items[i].size = size
	}
}

// row places flex items side by side. A wrapping row is
// broken into lines first, and each line is then sized as a row of its own.
func (e *engine) row(f *Fragment, w, h unit) unit {
	b := f.Box
	items := make([]slot, len(b.Children))
	collapse := false
	for i, k := range b.Children {
		items[i] = e.item(k, w, h, f.autoBlock)
		collapse = collapse || k.Style.Collapsed
	}
	if !collapse {
		return e.flexRows(f, items, w, h, nil, nil)
	}

	// Each collapsed item keeps the cross size of its original line,
	// including any stretch. Rewrap without it and apply that minimum
	// at its position between the remaining items.
	heights := make([]unit, len(items))
	e.flexRows(f, items, w, h, heights, nil)
	f.Children = f.Children[:0]
	f.tall = 0
	struts := make([]unit, len(items)+1)
	visible := items[:0]
	for i, it := range items {
		if it.box.Style.Collapsed {
			struts[len(visible)] = max(struts[len(visible)], heights[i])
		} else {
			visible = append(visible, it)
		}
	}
	return e.flexRows(f, visible, w, h, nil, struts)
}

// A gap along an intrinsically sized block axis has no percentage base.
func horizontalFlexGap(c *styles.Computed, w unit) unit {
	if c.Sideways && automatic(c.Width) {
		w = 0
	}
	return resolve(c.ColumnGap, w)
}

func (e *engine) flexRows(f *Fragment, items []slot, w, h unit, heightsByItem, struts []unit) unit {
	c := f.Box.Style
	gap := horizontalFlexGap(c, w)
	line := func(start, end int, least unit) unit {
		if struts != nil {
			// A zero-width item at a break fits on the preceding line.
			for i := start + 1; i <= end; i++ {
				least = max(least, struts[i])
			}
			if start == 0 {
				least = max(least, struts[0])
			}
		}
		height := e.flexLine(f, items[start:end], w, h, least)
		if heightsByItem != nil {
			for i := start; i < end; i++ {
				heightsByItem[i] = height
			}
		}
		return height
	}
	least := unit(0)
	if h < 0 {
		least = f.least
	}
	if !c.Wrap {
		return line(0, len(items), max(least, h))
	}
	sizes := make([]float64, len(items))
	for i := range items {
		sizes[i] = items[i].Clamp(items[i].Base)
	}
	ends, _ := flex.Lines(sizes, w, gap, c.FlexBalance, c.FlexLineCount)
	if len(ends) == 1 && !c.WrapReverse && alignment.Stretched(c.AlignContent) {
		return line(0, len(items), max(least, h))
	}
	down := resolve(c.RowGap, max(h, 0))
	heights := make([]unit, len(ends))
	lay := func(least []unit) {
		f.tall = down * unit(len(ends)-1)
		f.Children = f.Children[:0]
		start := 0
		for i, end := range ends {
			heights[i] = line(start, end, least[i])
			start = end
		}
	}
	lay(make([]unit, len(ends)))
	total := down * unit(len(ends)-1)
	for _, v := range heights {
		total += v
	}
	// Lines grow to fill the height there is, or are spread over it.
	avail := max(total, least)
	if h >= 0 {
		avail = h
	}
	if alignment.Stretched(c.AlignContent) && avail > total {
		taller := alignment.Portions(avail-total, make([]float64, len(ends)))
		for i, v := range heights {
			taller[i] += v
		}
		lay(taller)
	}
	start := 0
	for i, top := range alignment.LineStarts(heights, avail, down, c.AlignContent, c.WrapReverse) {
		for _, it := range items[start:ends[i]] {
			it.frag.Pos.Y += top
			it.frag.line, it.frag.end = i, i
		}
		start = ends[i]
	}
	return avail
}

// flexLine sizes the items of one flex line, lays them out and places them.
// The line is at least the given height, and the result is its height.
func (e *engine) flexLine(f *Fragment, items []slot, w, h, least unit) unit {
	c := f.Box.Style
	gap := horizontalFlexGap(c, w)
	sizeLine(items, w-gap*unit(max(0, len(items)-1)))
	height, need := e.cross(items, w, h, least, f.most, c)
	if len(items) == 0 {
		need = height
	}
	f.tall += need
	before, after := 3, 1
	if c.RTL {
		before, after = 1, 3
	}
	starts := along(items, w, gap, c, before, after)
	for i, it := range items {
		it.frag.Pos.X = starts[i]
		if c.RTL {
			it.frag.Pos.X = w - starts[i] - it.frag.Size.X
		}
		f.Children = append(f.Children, it.frag)
	}
	return height
}

// along returns the start of each item's border box on a line. Automatic
// margins take the spare space, and alignment gets it if there are none.
func along(items []slot, space, gap unit, c *styles.Computed, before, after int) []unit {
	sizes := make([]unit, len(items))
	free, autos := space-gap*unit(max(0, len(items)-1)), unit(0)
	for i := range items {
		m := items[i].box.Style.Margin
		sizes[i] = items[i].size
		free -= sizes[i]
		for _, side := range []int{before, after} {
			if m[side].Auto {
				autos++
			}
		}
	}

	if free > 0 && autos > 0 {
		for i := range items {
			m := items[i].box.Style.Margin
			for _, side := range []int{before, after} {
				if !m[side].Auto {
					continue
				}
				share := free / autos
				free, autos = free-share, autos-1
				sizes[i] += share
				items[i].frag.Margin[side] = share
			}
		}
	}
	justify := c.Justify
	if before == 0 && c.InlineUp {
		justify = alignment.FlipLogical(justify)
	}
	if before == 0 && !c.Sideways && (strings.HasSuffix(justify, "left") || strings.HasSuffix(justify, "right")) {
		justify = "start" // these have no meaning down a column
	}
	if before == 1 {
		justify = alignment.Mirror(justify)
	}
	if c.Reverse {
		// The line runs from its far end, which only the flex- values and
		// the default follow.
		slices.Reverse(sizes)
		justify = alignment.ReverseMain(justify, len(items))
	}
	out := alignment.Starts(sizes, space, gap, justify)
	if c.Reverse {
		slices.Reverse(out)
	}
	for i := range items {
		out[i] += items[i].frag.Margin[before]
	}
	return out
}

// Preserve the distributed margins for computed style as well as positioning.
func (it *slot) crossOffset(mode string, spare unit, before, after int) unit {
	offset := crossOffset(it.box, mode, spare, before, after)
	if it.box.Style.Margin[before].Auto {
		it.frag.Margin[before] = offset
	}
	if it.box.Style.Margin[after].Auto {
		it.frag.Margin[after] = max(0, spare-offset)
	}
	return offset
}

// onBaseline returns the baseline of an item's margin box, and whether its
// alignment uses it.
func onBaseline(f *Fragment, mode string) (at unit, ok bool) {
	s := f.Box.Style
	if mode != "baseline" && mode != "last baseline" || s.Margin[0].Auto || s.Margin[2].Auto {
		return 0, false
	}
	if s.Sideways {
		// Vertical lines have no horizontal baseline. Synthesize one
		// using the baseline type of the alignment context.
		y := f.Size.Y
		if p := f.Box.Parent; p != nil && centralBaseline(p.Style) {
			y /= 2
		}
		return f.Margin[0] + y, true
	}
	return f.Margin[0] + f.itemBaseline(mode == "last baseline"), true
}

// cross lays out one row of items at their chosen widths, then aligns them.
// A stretched item is laid out again with its new height, so its own
// children see a definite containing height. It returns the height of the line
// and the part of it that the items need.
func (e *engine) cross(items []slot, w, h, least, most unit, c *styles.Computed) (height, need unit) {
	align := c.AlignItems
	// A baseline can lie outside the item. Preserve negative distances
	// until a second item actually needs the space on that side.
	first, last := alignment.Baseline{Rise: -endless, Drop: -endless}, alignment.Baseline{Rise: -endless, Drop: -endless}
	var firstCount, lastCount int
	for i := range items {
		it := &items[i]
		u := used(it.box, w)
		it.frag = e.layout(it.box, input{avail: w, height: h, forceW: it.size - u.margin[1] - u.margin[3], forceH: -1})
		it.frag.Margin = u.margin
		size := it.frag.Size.Y + u.margin[0] + u.margin[2]
		need = max(need, size)
		mode := itemAlignment(it.box, align)
		if at, ok := onBaseline(it.frag, mode); ok && mode == "baseline" {
			first.Join(at, size)
			firstCount++
		} else if ok {
			last.Join(at, size)
			lastCount++
		}
	}
	need = max(need, first.Rise+first.Drop, last.Rise+last.Drop)
	height = max(least, need)
	if h >= 0 && !c.Wrap {
		height = h // items taller than the row hang over it
	} else if !c.Wrap {
		height = min(height, most)
	}
	for i := range items {
		it := &items[i]
		c := c
		if c.Wrap || h < 0 {
			it.in = input{avail: w, height: h, forceW: it.frag.Size.X, forceH: -1}
			e.refill(it, -1, height)
		}
		mode := itemAlignment(it.box, align)
		m := it.frag.Margin
		if at, ok := onBaseline(it.frag, mode); ok {
			group, count := first, firstCount
			if mode == "last baseline" {
				group, count = last, lastCount
			}
			reverse := c.WrapReverse
			if c.Sideways && it.box.Style.Sideways {
				// A lone synthesized baseline falls back to inline-start.
				// A shared group follows wrap reversal in logical coordinates.
				reverse = c.WrapReverse != c.InlineUp
				if count == 1 {
					reverse = c.InlineUp
				}
			}
			top := group.Rise - at
			if (mode == "last baseline") != reverse {
				top = height - group.Drop - at
			}
			it.frag.Pos.Y = m[0] + top
			continue
		}
		s := it.box.Style
		spare := height - it.frag.Size.Y - m[0] - m[2]
		if alignment.Stretched(mode) && (spare > 0 || spare < 0 && !c.Wrap || spare == 0 && it.box.follows()) && (automatic(s.Height) || fills(s.Height)) && !s.Margin[0].Auto && !s.Margin[2].Auto {
			e.Relayouts++
			tall := it.frag.most + used(it.box, w).inner(0, 2)
			it.frag = e.layout(it.box, input{avail: w, height: h, forceW: it.frag.Size.X, forceH: max(it.frag.least+used(it.box, w).inner(0, 2), min(tall, height-m[0]-m[2]))})
			it.frag.Margin = m
			spare = height - it.frag.Size.Y - m[0] - m[2]
		}
		if c.WrapReverse {
			mode = alignment.ReverseCross(mode)
		}
		it.frag.Pos.Y = m[0] + it.crossOffset(mode, spare, 0, 2)
	}
	return height, need
}

// column stacks flex items down the container. Each is laid out at its
// cross size first to find its height. When the container has a definite or
// minimum height the space is shared out, and an item that changes height is
// laid out again so that its own children see the new height.
func (e *engine) column(f *Fragment, w, h unit) unit {
	b := f.Box
	c := b.Style
	gap := resolve(c.RowGap, max(h, 0))
	items := make([]slot, len(b.Children))
	intrinsic := h < 0 && intrinsicSize(c.Height) && !c.Wrap
	need := gap * unit(max(0, len(items)-1))
	// Measure auto widths in the space left for one of the requested columns.
	avail := w
	if count := min(c.FlexLineCount, len(items)); c.FlexBalance && count > 1 {
		avail = max(0, w-unit(count-1)*horizontalFlexGap(c, w)) / unit(count)
	}
	// natural is the height of an item's content, or that its ratio gives it.
	natural := func(f *Fragment, u edges) unit {
		tall, inside, sideways := f.tall, u.inner(0, 2), u.inner(1, 3)
		if f.Box.ratio() > 0 {
			ratio := f.Box.heightFor(f.Size.X-sideways, sideways, inside)
			if tall = max(tall, ratio); set(f.Box.Style.MinHeight) || f.Box.Style.ScrollsY() {
				tall = ratio
			}
		}
		return max(f.least, min(tall, f.most)) + inside
	}
	for i, k := range b.Children {
		s := k.Style
		u := k.edgesAt(w, h)
		in := input{avail: w, height: h, forceW: -1, forceH: -1}
		if automatic(s.Width) {
			in.avail = avail
		}
		if !c.Wrap && alignment.Stretched(itemAlignment(k, c.AlignItems)) && automatic(s.Width) && !s.Margin[1].Auto && !s.Margin[3].Auto {
			in.forceW = e.filled(k, w)
		} else {
			in.shrink = true
		}
		// Percentages of a height the item is given count for nothing in the
		// least height its content needs.
		loose := unit(-1)
		if set(s.Height) && automatic(s.MinHeight) && !s.ScrollsY() && !k.Replaced && !k.Control && k.Format != Table && k.follows() {
			loose = e.loose(k, in)
		}
		// An item is laid out at its natural height first. A basis only
		// sets what it asks for: the content is still its minimum.
		frag := e.layout(k, in)
		frag.Margin = u.margin
		outside := u.margin[0] + u.margin[2]
		size, least := frag.Size.Y, frag.Size.Y
		inside := u.inner(0, 2)
		minimum := frag.least
		if k.Replaced {
			bare := e.replaced(unraised(k), in, u.inner(1, 3), inside).Y + inside
			// Replaced boxes resolve intrinsic limits during sizing and
			// don't store them on the fragment. Reuse the natural height.
			if hugged(s.MinHeight) {
				minimum = bare - inside
			}
			if least = min(least, bare); k.knownHeight(in, u) < 0 {
				least, size = bare, bare
			}
			if hugged(s.Basis) {
				size = bare
			}
		} else if k.Control && k.Node.DataAtom == atom.Input && s.Height.DependsOnBase() {
			// Compressible inputs retain only the fixed part of a percentage
			// size. A button must still fit its label along the inline axis.
			if control.IsButton(k.Node) {
				own, _ := e.control(k, u)
				least = min(least, own.Y+inside)
			} else {
				least = min(least, borderHeight(s.Height, 0, inside, s.BorderBox))
			}
		} else if !k.Control && (k.knownHeight(in, u) >= 0 || k.ratio() > 0) {
			// The content can need less than the height given.
			if least = min(least, natural(frag, u)); loose >= 0 {
				least = min(least, loose+inside)
			}
		}
		if h < 0 && k.basisOnly() {
			// A height the basis stands in for is still as small as it need be.
			if given := k.contentHeight(s.Height, h, u, -1); given >= 0 {
				least = min(least, given+inside)
			}
		}
		// An auto basis takes the specified height before min/max clamping.
		// The measured fragment already includes those limits, which should
		// only constrain the result when free space is distributed.
		d := s.Basis
		if automatic(d) && set(s.Height) {
			d = s.Height
		}
		if automatic(d) && automatic(s.Height) && k.ratio() > 0 && set(s.MinHeight) && automatic(s.Width) && in.shrink {
			// The flex basis ignores main-axis min/max, including limits
			// transferred to a fit-content cross size through an aspect ratio.
			bare := unraised(k)
			bare.cache = nil
			size = e.layout(bare, in).Size.Y
		}
		if automatic(d) && intrinsicSize(s.Height) && k.verticalText() {
			// An orthogonal item has its inline axis along the column.
			// Resolve intrinsic heights before the flex line shares free space.
			avail := unbounded
			if s.Height.Keyword == value.MinContent {
				avail = 0
			}
			size = e.breakLines(k, avail, nil).widest + inside
			least = min(least, size)
		} else if hugged(d) && k.verticalFloats() {
			lo, hi := e.floatHeights(k, max(0, frag.Size.X-u.inner(1, 3)))
			room := h
			if h >= 0 {
				room = max(0, h-outside-inside)
			}
			size = k.keyword(d, edges{}, room, lo, hi) + inside
		} else if hugged(d) && !k.Replaced && !k.Control {
			size = natural(frag, u)
		} else if fills(d) {
			size = k.contentHeight(d, h, u, size-inside) + inside
		} else if definite(d) || !d.Auto && d.DependsOnBase() && h >= 0 {
			size = resolve(d, max(h, 0))
			if !s.BorderBox {
				size += inside
			}
		}
		if k.Format == Table {
			// A table's specified size and basis size its grid, outside the
			// captions. An auto basis takes the rows before height clamping.
			if automatic(d) || hugged(d) {
				size = frag.tall + inside
			} else if definite(d) || d.DependsOnBase() && h >= 0 {
				size += frag.Caption[0] + frag.Caption[1]
			}
		}
		explicitMin := set(s.MinHeight) || s.MinHeight.Keyword != 0
		if k.ratio() > 0 && definite(s.MaxWidth) && automatic(s.MinHeight) {
			cross := u.inner(1, 3)
			limit := resolve(s.MaxWidth, 0)
			if s.BorderBox {
				limit = max(0, limit-cross)
			}
			least = min(least, k.heightFor(limit, cross, inside)+inside)
		}
		if _, down := k.shrinks(); down || explicitMin {
			least = inside
			if explicitMin {
				least += minimum
			}
		}
		most := endless
		if set(s.MaxHeight) && (definite(s.MaxHeight) || h >= 0) {
			most = borderHeight(s.MaxHeight, max(h, 0), inside, s.BorderBox)
		} else if s.MaxHeight.Keyword != 0 {
			most = frag.most + inside
		}
		if !definite(s.MinHeight) && !hugged(s.MinHeight) {
			least = min(least, max(most, inside)) // the automatic minimum gives way
		}
		// A table cannot shrink below its rows even with an explicit minimum.
		if k.Format == Table {
			least = max(least, frag.tall+inside)
		}
		contribution := size
		if intrinsic && !k.Replaced && !k.Control {
			// Measure the preferred height independently of the flex
			// basis, then respect the directions the item can flex.
			own := natural(frag, u)
			contribution = k.contentHeight(s.Height, h, u, own-inside) + inside
			if s.Grow > 0 {
				contribution = max(contribution, own)
			}
			if s.Grow == 0 {
				contribution = min(contribution, size)
				if automatic(s.MinHeight) && cappedBasis(s) {
					least = min(least, size)
				}
			}
			if s.Shrink == 0 {
				contribution = max(contribution, size)
			}
		}
		need += max(least, min(contribution, most)) + outside
		items[i] = slot{box: k, in: in, frag: frag, Item: flex.Item{
			Base: float64(size + outside), Pad: float64(inside + outside),
			Min: float64(least + outside), Max: float64(max(least, most) + outside),
			Grow: s.Grow, Shrink: s.Shrink,
		}}
	}
	inlineGap := h < 0 && c.Sideways && c.RowGap.DependsOnBase()
	if inlineGap {
		// Resolve the inline gap against the size measured without it.
		h = max(f.least, min(need, f.most))
		gap = resolve(c.RowGap, h)
	}
	limit := h // that the columns wrap at
	if limit < 0 && f.most < endless {
		limit = f.most
	}
	if c.Wrap {
		tall := e.columnsOf(f, items, w, h, limit, gap)
		if inlineGap {
			return max(tall, h)
		}
		return tall
	}
	if intrinsic {
		h = max(f.least, min(need, f.most))
	}
	e.tall(f, items, &h, gap)
	for i, top := range along(items, h, gap, c, 0, 2) {
		it := &items[i]
		it.frag.Pos = pt(it.across(w, c), top)
		f.Children = append(f.Children, it.frag)
	}
	columnBaselines(items, 0, w, c)
	return need
}

// loose returns the height of what is in a box when the box has no height of
// its own for that to follow.
func (e *engine) loose(b *Box, in input) unit {
	old, bare := b.Style, *b.Style
	bare.Height = styles.Length{Set: true, Auto: true}
	swap := func(c *styles.Computed) {
		b.Style, b.cache = c, nil
		delete(e.known, b)
		delete(e.sizes, b)
		e.forget(b) // widths in it can follow its height
	}
	swap(&bare)
	f := e.layout(b, in)
	swap(old)
	return max(f.least, min(f.tall, f.most))
}

// refill lays out an item again if a size of it stretches over its line, which is
// so wide or so tall. The other one is negative.
func (e *engine) refill(it *slot, w, h unit) {
	put := e.pin(it.box, used(it.box, it.in.avail), w, h)
	if put == nil {
		return
	}
	m := it.frag.Margin
	e.Relayouts++
	it.frag = e.layout(it.box, it.in)
	it.frag.Margin = m
	put()
}

// across returns the offset of an item of a column from the column's left.
func (it *slot) across(w unit, c *styles.Computed) unit {
	m := it.frag.Margin
	mode := itemAlignment(it.box, c.AlignItems)
	if c.WrapReverse {
		mode = alignment.ReverseCross(mode)
	}
	spare := w - it.frag.Size.X - m[1] - m[3]
	if c.RTL {
		return m[3] + spare - it.crossOffset(mode, spare, 1, 3)
	}
	return m[3] + it.crossOffset(mode, spare, 3, 1)
}

// tall shares the height of a column among its items, and lays out again those
// that change height. A height below zero is replaced by that of the content.
func (e *engine) tall(f *Fragment, items []slot, height *unit, gap unit) {
	h := *height
	if h < 0 {
		// With no height to share, an item is as tall as its content.
		h = 0
		for i := range items {
			it := &items[i]
			h += unit(it.Clamp(it.Base))
		}
		h += gap * unit(max(0, len(items)-1))
		h = max(f.least, min(h, f.most))
	}
	sizeLine(items, h-gap*unit(max(0, len(items)-1)))
	for i := range items {
		it := &items[i]
		m := it.frag.Margin
		// Wrapping can supply a line height without making the original
		// main size definite. An inline axis is definite after layout.
		known := it.in.height >= 0 || f.Box.Style.Sideways || it.box.Style.Sideways
		if want := it.size - m[0] - m[2]; want != it.frag.Size.Y || known && it.box.follows() && !set(it.box.Style.Height) {
			d, own := it.box.Style.Basis, it.box.Style.Height
			it.in.forceH, it.in.loose = want, !known && !definite(d) && !(automatic(d) && definite(own))
			e.Relayouts++
			it.frag = e.layout(it.box, it.in)
			it.frag.Margin = m
		}
	}
	*height = h
}

// A shared baseline can put the largest margins on opposite items.
type columnWidths [2]alignment.Baseline

func columnGroup(k *Box, c *styles.Computed) (group int, last bool) {
	s := k.Style
	mode := itemAlignment(k, c.AlignItems)
	last = mode == "last baseline"
	if !last && mode != "baseline" || s.Margin[1].Auto || s.Margin[3].Auto {
		return -1, false
	}
	right := c.RTL
	if k.Parent != nil && k.Parent.Format == Grid && c.Sideways {
		right = c.VerticalRL
	}
	if s.Sideways {
		right = s.VerticalRL
	}
	if right != last {
		group = 1
	}
	return group, last
}

func (groups *columnWidths) add(f *Fragment, c *styles.Computed, left, width unit) unit {
	group, last := columnGroup(f.Box, c)
	if group < 0 {
		return width
	}
	g := &groups[group]
	g.Join(left+f.columnOffset(c, last), width)
	return max(width, g.Rise+g.Drop)
}

func (f *Fragment) columnOffset(c *styles.Computed, last bool) unit {
	// Horizontal items share the line-under edge in a horizontal container.
	if !f.Box.Style.Sideways && (!c.Sideways || f.Box.Parent != nil && f.Box.Parent.Format == Grid && !centralBaseline(c)) {
		return 0
	}
	return f.columnBaseline(last)
}

// columnsOf breaks the items of a wrapping container into columns no taller
// than limit, and places the columns across it.
func (e *engine) columnsOf(f *Fragment, items []slot, w, h, limit, gap unit) unit {
	c := f.Box.Style
	between := horizontalFlexGap(c, w)
	sizes := make([]float64, len(items))
	for i := range items {
		sizes[i] = items[i].Clamp(items[i].Base)
	}
	ends, tallest := flex.Lines(sizes, limit, gap, c.FlexBalance, c.FlexLineCount)
	if len(items) == 0 {
		return max(h, f.least)
	}
	if h < 0 {
		h = max(f.least, min(tallest, f.most))
	}
	widths := make([]unit, len(ends))
	total := between * unit(len(ends)-1)
	start := 0
	for i, end := range ends {
		tall := h
		e.tall(f, items[start:end], &tall, gap)
		var group columnWidths
		for _, it := range items[start:end] {
			m := it.frag.Margin
			widths[i] = max(widths[i], group.add(it.frag, c, m[3], it.frag.Size.X+m[1]+m[3]))
		}
		total += widths[i]
		start = end
	}
	if alignment.Stretched(c.AlignContent) && w > total {
		for i, v := range alignment.Portions(w-total, make([]float64, len(ends))) {
			widths[i] += v
		}
	}
	bottom := unit(0)
	start = 0
	for i, left := range alignment.LineStarts(widths, w, between, c.AlignContent, c.WrapReverse) {
		column := items[start:ends[i]]
		if c.RTL {
			left = w - left - widths[i]
		}
		for j := range column {
			it := &column[j]
			s := it.box.Style
			m := it.frag.Margin
			it.in.forceH = it.frag.Size.Y
			e.refill(it, widths[i], -1)
			want := widths[i] - m[1] - m[3]
			// A wider sibling may have enlarged the column since initial
			// measurement. Refit an auto width without changing main size.
			if it.in.shrink && automatic(s.Width) && widths[i] > it.in.avail && !alignment.Stretched(itemAlignment(it.box, c.AlignItems)) {
				it.in.avail = widths[i]
				e.Relayouts++
				it.frag = e.layout(it.box, it.in)
				it.frag.Margin = m
			}
			if alignment.Stretched(itemAlignment(it.box, c.AlignItems)) && automatic(s.Width) && !s.Margin[1].Auto && !s.Margin[3].Auto && !it.box.Replaced {
				lo, hi := e.widths(it.box, used(it.box, w), w)
				if want = max(lo, min(want, hi)); want != it.frag.Size.X {
					it.in.shrink, it.in.forceW, it.in.forceH = false, want, it.frag.Size.Y
					e.Relayouts++
					it.frag = e.layout(it.box, it.in)
					it.frag.Margin = m
				}
			}
		}
		for j, top := range along(column, h, gap, c, 0, 2) {
			it := &column[j]
			it.frag.Pos = pt(left+it.across(widths[i], c), top)
			it.frag.line, it.frag.end = i, i
			bottom = max(bottom, top+it.frag.Size.Y+it.frag.Margin[2])
			f.Children = append(f.Children, it.frag)
		}
		columnBaselines(column, left, widths[i], c)
		start = ends[i]
	}
	return bottom
}

// follows reports whether anything in a box has a height that is part of the
// box's own. A flex item's height is, so what is in the item counts too.
func (b *Box) follows() bool {
	for _, k := range b.Children {
		c := k.Style
		if b.Format == FlexColumn && c.Basis.DependsOnBase() {
			return true
		}
		if relies(c.Height) || relies(c.MinHeight) || relies(c.MaxHeight) || c.Position == "relative" && (c.Top.DependsOnBase() || c.Bottom.DependsOnBase()) {
			return true
		}
		if (k.Node == nil || !k.Out && (b.Format == FlexColumn || b.Format == FlexRow && automatic(c.Height))) && k.follows() {
			return true
		}
	}
	return false
}

// columnBaselines groups first and last baselines by the physical edge
// they share. Opposite writing modes can put a first and a last baseline
// in the same group. Wrap reversal moves the group to the opposite edge.
func columnBaselines(items []slot, left, w unit, c *styles.Computed) {
	var groups [2]alignment.Baseline
	for pass := 0; pass < 2; pass++ {
		for i := range items {
			it := &items[i]
			group, last := columnGroup(it.box, c)
			if group < 0 {
				continue
			}
			f := it.frag
			x := f.columnOffset(c, last)
			g := &groups[group]
			if pass == 0 {
				g.Join(f.Margin[3]+x, f.Margin[3]+f.Size.X+f.Margin[1])
				continue
			}
			at := g.Rise
			if (group == 1) != c.WrapReverse {
				at = w - g.Drop
			}
			f.Pos.X = left + at - x
		}
	}
}

func centralBaseline(s *styles.Computed) bool {
	return s.Sideways && !s.SidewaysText && !s.SidewaysMode
}

// The central baseline runs through the middle of a vertical line.
// Synthesize one at the center of the border box if no line is available.
func (f *Fragment) columnBaseline(last bool) unit {
	if f.Box.Part == TableRow && f.columnBase > 0 {
		return f.columnBase
	}
	if f.Box.Format == Table && f.Box.verticalTable() {
		// Captions affect the location of rows but supply no baseline.
		for i := range f.Children {
			if last {
				i = len(f.Children) - 1 - i
			}
			k := f.Children[i]
			if k.Box.Part == TableRow || k.Box.Part == TableGroup && len(k.Children) > 0 {
				return k.Pos.X + k.columnBaseline(last)
			}
		}
	}
	if f.vertical && len(f.Lines) > 0 {
		l := f.Lines[0]
		if last {
			l = f.Lines[len(f.Lines)-1]
		}
		if centralBaseline(f.Box.Style) {
			return l.Left + l.Height - l.Ascent + l.central
		}
		if f.Box.Style.BottomUp {
			return l.Left + l.Ascent
		}
		return l.Left + l.Height - l.Ascent
	}
	if f.Box.Style.Sideways && len(f.Children) > 0 && !f.Box.contains(styles.ContainLayout) {
		k := f.lead(last)
		// Ruby and emphasis annotations follow the baseline of their base.
		if f.Box.base != nil {
			for _, child := range f.Children {
				if child.Box == f.Box.base {
					k = child
					break
				}
			}
		}
		if k == nil {
			k = f.Children[0]
			if last {
				k = f.Children[len(f.Children)-1]
			}
		}
		x := k.Pos.X + k.columnOffset(f.Box.Style, last)
		if f.Box.verticalColumns() {
			// Parallel columns contribute the outermost baseline.
			for _, child := range f.Children {
				at := child.Pos.X + child.columnBaseline(last)
				if last != f.Box.Style.VerticalRL {
					x = max(x, at)
				} else {
					x = min(x, at)
				}
			}
		}
		if f.Box.Style.ClipX {
			x = max(0, min(x, f.Size.X))
		}
		return x
	}
	if f.Box.Style.BottomUp {
		return f.Size.X
	}
	if f.Box.Style.Sideways && !centralBaseline(f.Box.Style) {
		return 0
	}
	return f.Size.X / 2
}

func crossOffset(k *Box, mode string, spare unit, before, after int) unit {
	m := k.Style.Margin
	return alignment.CrossOffset(mode, spare, m[before].Auto, m[after].Auto)
}
