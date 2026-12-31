package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/flex"
	"github.com/elsebrowser/else/internal/render/control"

	"golang.org/x/net/html/atom"
)

type edges struct{ pad, border, margin [4]unit }

func (e edges) inner(i, j int) unit { return e.pad[i] + e.pad[j] + e.border[i] + e.border[j] }

// room returns the width a box has for its content when it fills the space.
func (e edges) room(avail unit) unit {
	return max(0, avail-e.margin[1]-e.margin[3]-e.inner(1, 3))
}

// Percentage margins and padding are relative to the containing
// block's inline size, including in vertical writing modes.
func (b *Box) edgesAt(w, h unit) edges {
	if h >= 0 && b.Parent != nil && b.Parent.Style.Sideways {
		return used(b, h)
	}
	return used(b, w)
}

// used resolves padding, borders and margins. Auto margins are zero until
// the box's container shares out its free space.
func used(b *Box, avail unit) (e edges) {
	for i, v := range b.Style.Borders.Widths() {
		e.border[i] = px(v)
		// A picture's border occupies whole zoomed pixels. Include that
		// width when sizing its box and centring neighbouring table cells.
		if z := b.borderZoom; v > 0 && z > 0 && z != 1 {
			width := max(1, int(float64(v)*z))
			e.border[i] = units(float64(width) / z)
		}
		e.pad[i] = resolve(b.Style.Padding[i], avail)
		e.margin[i] = resolve(b.Style.Margin[i], avail)
	}
	return e
}

func set(l styles.Length) bool { return l.Set && !l.Auto }

// automatic reports whether a size is left to the kind of box.
func automatic(l styles.Length) bool { return !set(l) && l.Keyword == 0 }

// fills reports whether a size is all the space there is, and hugged whether it
// is that of the content.
func fills(l styles.Length) bool  { return l.Keyword == value.Stretch || l.Keyword == value.StretchFunc }
func hugged(l styles.Length) bool { return l.Keyword != 0 && !fills(l) }

func intrinsicSize(l styles.Length) bool {
	return l.Keyword == value.MinContent || l.Keyword == value.MaxContent
}

// relies reports whether a size follows the one around it.
func relies(l styles.Length) bool { return l.DependsOnBase() || fills(l) }

// filling returns the space that stretch takes up, margins included, or -1.
func filling(l styles.Length, avail unit) unit {
	if l.Keyword == value.StretchFunc && (avail >= 0 || !l.DependsOnBase()) {
		return max(0, resolve(l, max(0, avail)))
	}
	return avail
}

// keyword returns the content width that a keyword stands for in a box whose
// content needs from lo to hi. The space around it is negative if unknown.
func (b *Box) keyword(l styles.Length, u edges, avail, lo, hi unit) unit {
	room := unbounded
	switch {
	case l.Keyword == value.MinContent:
		return lo
	case fills(l):
		if avail = filling(l, avail); avail < 0 {
			return hi
		}
		return u.room(avail)
	case l.Keyword == value.FitContentFunc && (avail >= 0 || !l.DependsOnBase()):
		room = u.room(resolve(l, max(0, avail)))
	case l.Keyword == value.FitContent && avail >= 0:
		room = u.room(avail)
	}
	return max(lo, min(hi, room))
}

// extent returns the content widths a box needs, which its height can set if it
// has a ratio.
func (e *engine) extent(b *Box, u edges, h, base unit) (lo, hi unit) {
	least, most := e.content(b)
	if b.ratio() == 0 {
		return least, most
	}
	lo, hi = b.matched(least, h, base, u), b.matched(most, h, base, u)
	if h >= 0 && b.holdsContent() {
		lo, hi = max(lo, least), max(hi, least)
	}
	return lo, hi
}

func definite(l styles.Length) bool { return set(l) && !l.DependsOnBase() }

// given returns the content height that a box has whatever is in it, or -1.
func (e *engine) given(b *Box) unit {
	if h, ok := e.known[b]; ok {
		return h
	}
	if b.Part == TableCell {
		return -1
	}
	if b.Node == nil || b.Kind == Inline {
		if b.Parent == nil {
			return -1
		}
		h := e.given(b.Parent)
		if p := b.Parent; h > 0 && b.Kind != Inline && p.columned() && !p.verticalColumns() && p.splitVerticalColumns() {
			h, _, _ = columnWidth(p, h) // Its lines are as long as a column is tall.
		}
		return h
	}
	c, u, around := b.Style, used(b, 0), e.around(b)
	if around < 0 && b.basisOnly() {
		return -1
	}
	h := b.contentHeight(c.Height, around, u, -1)
	if h >= 0 || !automatic(c.Height) {
		return h
	}
	switch p := b.Parent; {
	case b.ratio() > 0 && definite(c.Width):
		w := resolveWidth(c.Width, 0)
		if c.BorderBox {
			w = max(0, w-u.inner(1, 3))
		}
		h = b.heightFor(w, u.inner(1, 3), u.inner(0, 2))
	case around >= 0 && p.Format == Flow && p.Style.Sideways && c.Sideways && b.Kind == Block && !floated(b) && !b.Replaced && alignment.Stretched(b.across()):
		u = used(b, around)
		h = max(0, around-u.margin[0]-u.margin[2]-u.inner(0, 2))
	case around >= 0 && p.Format == FlexRow && !p.Style.Wrap && !c.Margin[0].Auto && !c.Margin[2].Auto && alignment.Stretched(itemAlignment(b, p.Style.AlignItems)):
		h = max(0, around-u.margin[0]-u.margin[2]-u.inner(0, 2))
	case around >= 0 && p.Format == Grid && b.fillsRow(itemAlignment(b, p.Style.AlignItems)):
		return b.stretchedHeight(around, u) - u.inner(0, 2)
	default:
		return -1
	}
	return max(b.minHeight(around, u), min(h, b.contentHeight(c.MaxHeight, around, u, endless)))
}

// around returns the height that a box's percentages are of, if it is known
// before layout, or -1.
func (e *engine) around(b *Box) unit {
	if b.Parent == nil || b.Out {
		return -1
	}
	if b.Parent.Format == Grid {
		if h, ok := e.areas[b]; ok {
			return h
		}
		return -1
	}
	return e.given(b.Parent)
}

// know notes the content height that layout found for a box, or -1, for what is
// in it to have a width that follows from it.
func (e *engine) know(b *Box, h unit) {
	if b.Node == nil || h == e.given(b) {
		return
	}
	e.known[b] = h
	if b.Style.Sideways && (b.Out || b.Parent != nil && (b.Parent.Format == Flow || b.Parent.Format == Grid)) {
		delete(e.sizes, b)
	}
	e.forget(b)
}

// forget drops the measured widths of a box that a height it is given changes.
func (e *engine) forget(b *Box) bool {
	found := false
	for _, k := range b.Children {
		if c := k.Style; k.Node == nil || k.Kind == Inline || relies(c.Height) || relies(c.MinHeight) || relies(c.MaxHeight) || b.Format == FlexRow && automatic(c.Height) {
			if k.Node != nil {
				delete(e.known, k)
			}
			if k.Replaced {
				delete(e.sizes, k)
			}
			found = e.forget(k) || k.Replaced || found
		}
	}
	if found {
		delete(e.sizes, b)
		delete(e.contained, b)
	}
	return found
}

// matched returns the content width that a box with a ratio has when it isn't
// given one. It follows from the height, or is w if the height isn't known, and
// limits on the height limit it too.
func (b *Box) matched(w, h, base unit, u edges) unit {
	sideways, upright := u.inner(1, 3), u.inner(0, 2)
	least, most := b.minHeight(base, u), b.contentHeight(b.Style.MaxHeight, base, u, endless)
	if h >= 0 {
		return b.widthFor(max(least, min(h, most)), sideways, upright)
	}
	if most < endless {
		w = min(w, b.widthFor(max(least, most), sideways, upright))
	}
	if least > 0 {
		w = max(w, b.widthFor(least, sideways, upright))
	}
	return w
}

// shrinks reports which ways a box that scrolls can be smaller than its content.
// An input keeps its size, as overflow doesn't make it scroll.
func (b *Box) shrinks() (x, y bool) {
	if b.Control && b.Node.DataAtom == atom.Input {
		return false, false
	}
	return b.Style.ScrollsX(), b.Style.ScrollsY()
}

// holdsContent reports whether a box with a ratio is at least as wide as its
// content needs, as its height gives it a width.
func (b *Box) holdsContent() bool {
	return automatic(b.Style.MinWidth) && !b.Style.ScrollsX()
}

// outside returns the vertical margins that a stretched box leaves room for. One
// that can meet the margin of the block around it takes up none of its height.
func (b *Box) outside(l styles.Length, u edges) unit {
	p := b.Parent
	for p != nil && (p.Node == nil || p.Kind == Inline) && p.Format != Table {
		p = p.Parent
	}
	top, bottom := u.margin[0], u.margin[2]
	if l.Keyword != value.Stretch || p == nil || b.Kind != Block || b.Out || floated(b) || p.apart() {
		return top + bottom
	}
	if !p.edged(0) {
		top = 0
	}
	if !p.edged(2) {
		bottom = 0
	}
	return top + bottom
}

// pin replaces the sizes of a box that stretch with lengths, as they are in some
// space, margins included, that isn't all of its container. It returns a
// function that puts them back, or nil if there are none.
func (e *engine) pin(b *Box, u edges, w, h unit) func() {
	old := b.Style
	// Avoid copying a whole computed style for boxes without stretch sizes.
	width := w >= 0 && (old.Width.Keyword == value.Stretch || old.MinWidth.Keyword == value.Stretch || old.MaxWidth.Keyword == value.Stretch)
	height := h >= 0 && (old.Height.Keyword == value.Stretch || old.MinHeight.Keyword == value.Stretch || old.MaxHeight.Keyword == value.Stretch)
	if !width && !height {
		return nil
	}
	c := *old
	fix := func(l *styles.Length, space unit, i, j int) {
		if l.Keyword != value.Stretch {
			return
		}
		v := max(0, space-u.margin[i]-u.margin[j]-u.inner(i, j))
		if c.BorderBox {
			v += u.inner(i, j)
		}
		*l = styles.Length{Set: true, Value: pixels(v)}
	}
	if width {
		fix(&c.Width, w, 1, 3)
		fix(&c.MinWidth, w, 1, 3)
		fix(&c.MaxWidth, w, 1, 3)
	}
	if height {
		fix(&c.Height, h, 0, 2)
		fix(&c.MinHeight, h, 0, 2)
		fix(&c.MaxHeight, h, 0, 2)
	}
	swap := func(c *styles.Computed) {
		b.Style, b.cache = c, nil
		delete(e.sizes, b)
	}
	swap(&c)
	return func() { swap(old) }
}

// contentHeight resolves a height to that of the content area. One that is
// not set, or is a percentage of an unknown height, gives the value of
// otherwise. An unknown height is -1.
func (b *Box) contentHeight(l styles.Length, base unit, u edges, otherwise unit) unit {
	if fills(l) {
		if base = filling(l, base); base < 0 {
			return otherwise
		}
		return max(0, base-b.outside(l, u)-u.inner(0, 2))
	}
	if l.Keyword != 0 || !definite(l) && (!l.DependsOnBase() || base < 0) {
		return otherwise
	}
	// A tall block can extend well beyond the viewport.
	h := units(max(0, min(pixels(unbounded), l.Laid(pixels(max(0, base))))))
	if b.Style.BorderBox {
		h = max(0, h-u.inner(0, 2))
	}
	return h
}

// minHeight is the least height of the content area. A percentage of an unknown
// height counts as nothing, but not a length beside it.
func (b *Box) minHeight(base unit, u edges) unit {
	if b.Part == TableCell {
		return 0 // a cell has no minimum but its row's
	}
	l := b.Style.MinHeight
	if base < 0 && set(l) {
		base = 0
	}
	return b.contentHeight(l, base, u, 0)
}

// autoMargin returns the left margin that shares out the free space beside
// a box, when its margins are auto.
func autoMargin(c *styles.Computed, free unit) unit {
	switch {
	case free <= 0 || !c.Margin[3].Auto:
		return 0
	case c.Margin[1].Auto:
		return free / 2
	}
	return free
}

// resolveWidth keeps wide boxes distinct when filling and measuring a line.
// Their layout can extend up to the engine's intrinsic width limit without
// requiring an image or a viewport of that size.
func resolveWidth(l styles.Length, base unit) unit {
	v := l.Laid(pixels(base))
	if !(v > 0) {
		return 0
	}
	return min(unbounded, units(v))
}

func borderWidth(l styles.Length, base, inside unit, border bool) unit {
	return borderBoxSize(resolveWidth(l, base), inside, border)
}

func borderHeight(l styles.Length, base, inside unit, border bool) unit {
	return borderBoxSize(max(0, resolve(l, base)), inside, border)
}

func borderBoxSize(v, inside unit, border bool) unit {
	if border {
		return max(inside, v)
	}
	return v + inside
}

// widths returns the limits a box's style puts on its border-box width. The
// lower one is negative when it is left to the content.
func (e *engine) widths(b *Box, u edges, w unit) (lo, hi unit) {
	c := b.Style
	lo, hi = -1, unbounded
	inside := u.inner(1, 3)
	size := func(l styles.Length) unit { return borderWidth(l, w, inside, c.BorderBox) }
	word := func(l styles.Length, otherwise unit) unit {
		if b.Format == Table && c.Sideways && intrinsicSize(l) {
			// Intrinsic keywords in a table's block axis behave as auto.
			return otherwise
		}
		if l.Keyword == 0 || fills(l) && filling(l, w) <= 0 {
			return otherwise
		}
		least, most := e.extent(b, u, e.given(b), e.around(b))
		if w <= 0 {
			return b.keyword(l, u, -1, least, most) + inside
		}
		return b.keyword(l, u, w, least, most) + inside
	}
	if set(c.MinWidth) {
		lo = size(c.MinWidth)
	} else {
		lo = word(c.MinWidth, lo)
	}
	if set(c.MaxWidth) {
		hi = size(c.MaxWidth)
	} else {
		hi = word(c.MaxWidth, hi)
	}
	return lo, hi
}

// filled returns the border-box width of an item stretched across the space
// it is given.
func (e *engine) filled(b *Box, w unit) unit {
	u := used(b, w)
	lo, hi := e.widths(b, u, w)
	w -= u.margin[1] + u.margin[3]
	if b.ratio() > 0 {
		inside := u.inner(1, 3)
		w = b.matched(max(0, w-inside), -1, -1, u) + inside
	}
	return max(lo, 0, min(hi, w))
}

// content returns the min-content and max-content widths of a box's content
// area. Every container asks this one function, and it runs the same line
// breaker and track sizing as layout.
func (e *engine) content(b *Box) (lo, hi unit) {
	if v, ok := e.sizes[b]; ok {
		return v[0], v[1]
	}
	e.Measures++
	if b.contains(styles.ContainWidth) && !b.Replaced && !b.Control {
		lo, hi = e.containedWidth(b)
		e.sizes[b] = [2]unit{lo, hi}
		return lo, hi
	}
	if b.Replaced {
		in := space(unbounded)
		// A picture as tall as its container has a width to match.
		if p := b.Parent; p != nil && (p.Format != Grid || len(p.Children) == 1) {
			in.height = e.given(p)
		}
		// A stretched picture in a single flex row already knows its
		// height, even while the row is asking for its intrinsic width.
		if p := b.Parent; p != nil && p.Format == FlexRow && !p.Style.Wrap && in.height >= 0 && automatic(b.Style.Height) {
			if h := e.given(b); h >= 0 {
				in.forceH = h
			}
		}
		// One in fixed rows of a grid has their height, or fills it.
		if h, ok := e.areas[b]; ok && b.Parent.Format == Grid {
			if in.height = h; b.fillsRow(itemAlignment(b, b.Parent.Style.AlignItems)) {
				in.forceH = b.stretchedHeight(h, used(b, 0))
			}
		}
		size := e.replaced(b, in, 0, 0)
		lo, hi = size.X, size.X
	} else if b.Control {
		size, _ := e.control(b, used(b, 0))
		lo, hi = size.X, size.X
		if b.native() {
			lo = min(lo, px(control.MinWidth))
		}
	}
	if b.Replaced || b.Control {
		// A width that follows the container gives way to it.
		if (b.Style.MaxWidth.DependsOnBase() || b.Style.Width.DependsOnBase()) && !hugged(b.Style.MinWidth) {
			lo = 0
			if b.Control && b.Node.DataAtom == atom.Input && b.Style.Width.DependsOnBase() {
				// Buttons keep their label. Other inputs can give up the
				// percentage but keep the fixed part of a calculated width.
				if control.IsButton(b.Node) {
					lo = hi
				} else {
					inside := used(b, 0).inner(1, 3)
					lo = max(0, borderWidth(b.Style.Width, 0, inside, b.Style.BorderBox)-inside)
					hi = max(hi, lo)
				}
			}
		}
		e.sizes[b] = [2]unit{lo, hi}
		return lo, hi
	}
	if b.Style.Sideways && b.emptyFlex() {
		line := e.emptyFlexLine(b)
		return line, line
	}
	switch b.Format {
	case Lines:
		if b.verticalText() {
			lo, _ = e.verticalWidth(b, b.Style.Clamped())
			hi = lo
			break
		}
		lo = e.breakLines(b, 0, nil).widest
		hi = e.breakLines(b, unbounded, nil).widest
	case Flow:
		// Vertical floats stack up to the height there is, and then take
		// another column.
		if h := e.given(b); h >= 0 && b.verticalFloats() {
			lo = e.floatAcross(b, nil, 0, h)
			hi = lo
			break
		}
		if b.columned() && !b.verticalColumns() && b.splitVerticalColumns() && !b.Style.FillAuto && b.Style.ColumnCount > 0 {
			count := unit(b.Style.ColumnCount)
			var run, line unit
			across := false // whether something goes across the columns
			for _, k := range b.Children {
				if k.Kind == Placeholder {
					continue
				}
				_, size := e.outer(k)
				if k.Node == nil && k.verticalText() {
					if width, lines := e.verticalWidth(k, 0); lines > 0 {
						line = max(line, width/unit(lines))
					}
				}
				if k.spans() {
					across = true
					hi += (run+count-1)/count + size
					run = 0
				} else {
					run += size
				}
			}
			if line > 0 && !across {
				// Columns hold whole lines.
				run = (run + line - 1) / line
				hi = line * ((run + count - 1) / count)
			} else {
				hi += (run + count - 1) / count
			}
			lo = hi
			break
		}
		if b.balanceVerticalBlocks() {
			_, hi = e.verticalBlockBreaks(b)
			lo = hi
			break
		}
		if b.verticalColumns() {
			kids := b.Children
			if wrap := b.columnWrapper(); wrap != nil {
				kids = wrap.Children
			}
			for len(kids) > 0 {
				n := columnRun(kids)
				var minWidth, maxWidth unit
				for _, k := range kids[:n] {
					a, z := e.outer(k)
					if n == 1 && !k.spans() && len(k.Children) == 0 && !k.Style.Unbroken && b.Style.ColumnCount > 1 && !b.Style.FillAuto {
						count := unit(b.Style.ColumnCount)
						a, z = (a+count-1)/count, (z+count-1)/count
					}
					minWidth, maxWidth = max(minWidth, a), max(maxWidth, z)
				}
				lo, hi = lo+minWidth, hi+maxWidth
				kids = kids[n:]
			}
			break
		}
		base := unit(0)
		if b.Style.Sideways {
			base = max(0, e.given(b))
		}
		if b.verticalStack() && slices.ContainsFunc(b.Children, floated) {
			f := &Fragment{Box: b}
			_, lo = e.stackAcross(f, 0, base)
			hi = lo
			break
		}
		if b.verticalStack() {
			var previous strut
			remaining := b.Style.Clamped()
			for _, k := range b.Children {
				if k.Kind == Placeholder {
					continue
				}
				m := k.stackMargins(base)
				raw := used(k, base).margin
				overlap := b.adjoining(k, &previous, m) + raw[1] + raw[3] - m[1] - m[3]
				lo, hi = lo-overlap, hi-overlap
				a, z := e.outerAt(k, base)
				if !k.Style.Sideways && automatic(b.Style.Width) && set(k.Style.Width) && k.Style.Width.DependsOnBase() && e.viewport.X > 0 {
					// Match the orthogonal child's percentage basis in stackAcross.
					avail := px(e.viewport.X)
					u := used(k, base)
					z = e.chooseWidth(k, space(avail), u, -1) + u.inner(1, 3) + raw[1] + raw[3]
					a = z
				}
				if !k.Style.Sideways && automatic(k.Style.Width) && e.viewport.X > 0 {
					z = max(a, min(z, px(e.viewport.X)))
					a = z
				}
				if remaining > 0 && k.verticalText() && !independent(k) && automatic(k.Style.Width) {
					width, count := e.verticalWidth(k, remaining)
					u := used(k, base)
					z = width + u.inner(1, 3) + u.margin[1] + u.margin[3]
					a = z
					remaining -= count
					if remaining == 0 {
						lo += a
						hi += z
						break
					}
				}
				lo += a
				hi += z
			}
			break
		}
		// Floats sit side by side, with any text that follows beside them.
		beside := unit(0)
		for _, k := range b.Children {
			if k.spans() {
				beside = 0
				continue
			}
			a, z := e.outerAt(k, base)
			lo = max(lo, a)
			switch {
			case k.Kind == Placeholder:
			case floated(k):
				if k.Style.Clear != "" && k.Style.Clear != "none" {
					beside = 0
				}
				beside += z
				z = beside
			case k.Node == nil:
				z += beside
				beside = 0
			case independent(k) || k.Replaced || k.Control:
				z += beside
				beside = 0
			default:
				beside = 0
			}
			hi = max(hi, z)
		}
	case FlexColumn:
		var groups columnWidths
		base := e.columnEdgeBase(b)
		for _, k := range b.Children {
			a, z := e.outerAt(k, base)
			// With a fixed intrinsic contribution the same baseline offsets
			// determine both the minimum and maximum width of the column.
			if group, _ := columnGroup(k, b.Style); group >= 0 && !b.Style.Wrap && a == z {
				f := e.layout(k, input{avail: z, height: e.given(b), forceW: -1, forceH: -1, shrink: true})
				z = groups.add(f, b.Style, used(k, base).margin[3], z)
				a = z
			}
			lo, hi = max(lo, a), max(hi, z)
		}
		if b.Style.Wrap {
			if v, ok := e.abreast(b, base); ok {
				// A wrapping column can shrink to its widest minimum
				// contribution. Further columns may overflow that width.
				hi = max(lo, v)
			}
		}
	case FlexRow:
		children := b.Children
		collapsed := func(k *Box) bool { return k.Style.Collapsed }
		if slices.ContainsFunc(children, collapsed) {
			children = slices.DeleteFunc(slices.Clone(children), collapsed)
		}
		if b.Style.Wrap {
			// A wrapping row can be as narrow as its widest item.
			gap := resolve(b.Style.ColumnGap, 0)
			var sizes []float64
			if b.Style.FlexBalance && b.Style.FlexLineCount > 1 {
				sizes = make([]float64, len(children))
			}
			for i, k := range children {
				a, z, _ := e.along(k)
				lo, hi = max(lo, a), hi+z
				if sizes != nil {
					sizes[i] = float64(z)
				}
			}
			if sizes != nil {
				_, hi = flex.Lines(sizes, -1, gap, true, b.Style.FlexLineCount)
			} else {
				hi += gap * unit(max(0, len(children)-1))
			}
			break
		}
		gap := resolve(b.Style.ColumnGap, 0) * unit(max(0, len(children)-1))
		lo, hi = gap, gap
		// If an item needs to grow, the whole line must give it the
		// largest requested share, including when growth sums to less than one.
		var minShare, maxShare, growth float64
		for _, k := range children {
			a, z, base := e.along(k)
			lo, hi = lo+a, hi+z
			g := k.Style.Grow
			growth += g
			if g > 0 {
				// A fractional factor requests only that fraction of the difference.
				scale := min(g, 1/g)
				minShare = max(minShare, pixels(a-base)*scale)
				maxShare = max(maxShare, pixels(z-base)*scale)
			}
		}
		if maxShare > 0 {
			var small, large unit
			for _, k := range children {
				var a, z unit
				if definite(k.Style.Basis) {
					it := e.item(k, 0, -1, false)
					share := it.Grow / min(1, growth)
					a = unit(it.Clamp(it.Base + float64(units(minShare*share))))
					z = unit(it.Clamp(it.Base + float64(units(maxShare*share))))
				} else {
					a, z, _ = e.along(k)
				}
				small, large = small+a, large+z
			}
			if minShare > 0 {
				lo = gap + small
			}
			hi = gap + large
		}
	case Grid:
		lo, hi = e.gridContent(b)
	case Table:
		lo, hi = e.tableContent(b)
	}
	if b.columned() && !b.verticalColumns() && !b.splitVerticalColumns() {
		lo, hi = columnContent(b, lo, hi)
		// Spanners contribute once at the container width, even when
		// nested in ordinary flow several levels below the columns.
		var spanning func(*Box)
		spanning = func(parent *Box) {
			for _, k := range parent.Children {
				if k.spans() {
					a, z := e.outer(k)
					lo, hi = max(lo, a), max(hi, z)
				} else if k.Format == Flow && !k.columned() && !independent(k) {
					spanning(k)
				}
			}
		}
		spanning(b)
	}
	if b.Legend != nil {
		a, z := e.outer(b.Legend)
		if b.Style.Sideways {
			border := used(b, 0).border[b.legendSide()]
			lo += max(0, a-border)
			hi += max(0, z-border)
		} else {
			lo, hi = max(lo, a), max(hi, z)
		}
	}
	e.sizes[b] = [2]unit{lo, hi}
	return lo, hi
}

// outer returns the margin-box contributions of a box to its container.
func (e *engine) outer(b *Box) (lo, hi unit) { return e.outerAt(b, 0) }

func (e *engine) outerAt(b *Box, base unit) (lo, hi unit) {
	c := b.Style
	u := used(b, base)
	extra := u.inner(1, 3)
	if definite(c.Width) && !b.Replaced {
		w := resolveWidth(c.Width, 0)
		if c.BorderBox {
			w = max(0, w-extra)
		}
		lo, hi = w, w
	} else {
		lo, hi = e.extent(b, u, e.given(b), e.around(b))
	}
	// A keyword asks for the same whichever of the two is wanted, except that
	// one which follows the space around it doesn't know it yet.
	least, most := lo, hi
	word := func(l styles.Length, v unit) unit {
		if l.Keyword == value.FitContent || l.Keyword == value.FitContentFunc && l.DependsOnBase() || fills(l) && filling(l, -1) < 0 {
			return v
		}
		return b.keyword(l, u, -1, least, most)
	}
	if l := c.Width; l.Keyword != 0 && !b.Replaced {
		lo, hi = word(l, lo), word(l, hi)
	} else if (c.MinWidth.Keyword != 0 || c.MaxWidth.Keyword != 0) && definite(c.Width) {
		least, most = e.extent(b, u, e.given(b), e.around(b))
	}
	limit := func(l styles.Length) unit {
		if c.BorderBox {
			return max(0, resolveWidth(l, 0)-extra)
		}
		return resolveWidth(l, 0)
	}
	clamp := func(v, own unit) unit {
		if definite(c.MaxWidth) {
			v = min(v, limit(c.MaxWidth))
		} else if l := c.MaxWidth; l.Keyword == value.FitContent {
			v = min(v, own)
		} else if l.Keyword == value.FitContentFunc && l.DependsOnBase() {
			v = min(v, most)
		} else if l.Keyword != 0 && !b.Replaced {
			v = min(v, word(l, max(v, own)))
		}
		if set(c.MinWidth) {
			// A percentage in it counts as nothing, but not a length.
			v = max(v, limit(c.MinWidth))
		} else if l := c.MinWidth; l.Keyword == value.FitContent {
			v = max(v, own)
		} else if l.Keyword != 0 && l.Keyword != value.Stretch && !b.Replaced {
			v = max(v, word(l, least))
		}
		return v
	}
	outside := extra + u.margin[1] + u.margin[3]
	lo, hi = clamp(lo, least), clamp(hi, most)
	if b.Format == Table {
		// No limit makes a table narrower than its columns.
		least, _ := e.content(b)
		lo, hi = max(lo, least), max(hi, least)
		// A fixed-layout percentage table can fill its containing block
		// even when its cells have no intrinsic width.
		if b.fixedLayout() && c.Width.Percent && c.Width.Value > 0 {
			_, limit := e.widths(b, u, -1)
			hi = max(hi, limit-extra)
		}
	}
	return lo + outside, hi + outside
}

// along returns what an item asks for along a flex row. An item that can't
// shrink from its basis is at least that wide, and one that can't grow is no
// wider, unless its content is.
func (e *engine) along(k *Box) (lo, hi, base unit) {
	lo, hi = e.outer(k)
	c := k.Style
	// A growing item with an auto basis can ask for more than its
	// specified width when the content needs the extra space.
	growingWidth := automatic(c.Basis) && c.Grow > 0 && definite(c.Width)
	if !definite(c.Basis) && !growingWidth {
		if c.Basis.Percent && c.Basis.Value == 0 && c.Grow == 0 && !k.Parent.Style.Sideways {
			it := e.item(k, 0, -1, false)
			hi = min(hi, unit(it.Clamp(it.Base)))
			lo = min(lo, hi)
		}
		// With an auto basis and no shrink, inline content keeps its
		// unwrapped line width, even under a min-content constraint.
		if k.Format == Lines && automatic(c.Basis) && c.Shrink == 0 && automatic(c.Width) {
			lo = hi
		}
		return lo, hi, hi
	}
	it := e.item(k, 0, -1, false)
	base = unit(it.Base)
	// A specified width can increase the contribution, but cannot
	// reduce it below the content when a separate basis is used.
	if definite(c.Width) {
		a, z := e.content(k)
		lo = max(lo, unit(it.Clamp(float64(a)+it.Pad)))
		hi = max(hi, unit(it.Clamp(float64(z)+it.Pad)))
	}
	limit := unit(it.Clamp(it.Base))
	if c.Shrink == 0 {
		lo, hi = max(lo, limit), max(hi, limit)
	}
	if c.Grow == 0 {
		lo, hi = min(lo, limit), min(hi, limit)
	}
	return lo, hi, base
}

// In vertical writing, percentage margins and padding contribute to the
// column width once the inline size is known. Measure it without cyclic edges.
func (e *engine) columnEdgeBase(b *Box) unit {
	if !b.Style.Sideways {
		return 0
	}
	for _, k := range b.Children {
		c := k.Style
		if c.Padding[1].DependsOnBase() || c.Padding[3].DependsOnBase() || c.Margin[1].DependsOnBase() || c.Margin[3].DependsOnBase() {
			if h := e.given(b); h >= 0 {
				return h
			}
			_, _, sizes := e.measureColumn(b, 0)
			_, h := flex.Lines(sizes, -1, resolve(b.Style.RowGap, 0), false, 0)
			return h
		}
	}
	return 0
}

func (e *engine) measureColumn(b *Box, base unit) ([]unit, []*Fragment, []float64) {
	widths := make([]unit, len(b.Children))
	frags := make([]*Fragment, len(b.Children))
	sizes := make([]float64, len(b.Children))
	for i, k := range b.Children {
		_, z := e.outerAt(k, base)
		u := used(k, base)
		outside := u.margin[0] + u.margin[2]
		f := e.layout(k, input{avail: z, height: e.given(b), forceW: -1, forceH: -1, shrink: true})
		size := f.Size.Y
		if k.ratio() > 0 && k.Style.Width.DependsOnBase() && automatic(k.Style.Height) {
			// A percentage cannot resolve against the width we are finding.
			content := u.room(z)
			size = max(f.least, k.heightFor(content, u.inner(1, 3), u.inner(0, 2))) + u.inner(0, 2)
		}
		if definite(k.Style.Basis) {
			size = max(f.least+u.inner(0, 2), borderHeight(k.Style.Basis, 0, u.inner(0, 2), k.Style.BorderBox))
		}
		frags[i], widths[i] = f, z
		sizes[i] = float64(size + outside)
	}
	return widths, frags, sizes
}

// abreast returns the width of a wrapping column's items when its height
// breaks them into several columns.
func (e *engine) abreast(b *Box, base unit) (unit, bool) {
	limit := e.given(b)
	if limit < 0 && set(b.Style.MaxHeight) {
		limit = b.contentHeight(b.Style.MaxHeight, e.around(b), used(b, 0), -1)
	}
	if limit < 0 && !(b.Style.Sideways && b.Style.RowGap.DependsOnBase()) && b.Style.AlignItems != "baseline" && b.Style.AlignItems != "last baseline" && !(b.Style.FlexBalance && b.Style.FlexLineCount > 1) {
		return 0, false
	}
	row, gap := resolve(b.Style.ColumnGap, 0), resolve(b.Style.RowGap, 0)
	widths, frags, sizes := e.measureColumn(b, base)
	if b.Style.Sideways && b.Style.RowGap.DependsOnBase() {
		if limit < 0 {
			_, limit = flex.Lines(sizes, -1, gap, false, 0)
		}
		gap = resolve(b.Style.RowGap, limit)
	}
	ends, _ := flex.Lines(sizes, limit, gap, b.Style.FlexBalance, b.Style.FlexLineCount)
	total := unit(len(ends)-1) * row
	start := 0
	for _, end := range ends {
		var width unit
		var group columnWidths
		for i := start; i < end; i++ {
			k := b.Children[i]
			width = max(width, group.add(frags[i], b.Style, used(k, base).margin[3], widths[i]))
		}
		total += width
		start = end
	}
	return total, true
}

// ratio is the width over height that a box's style gives it, or 0.
func (b *Box) ratio() float64 {
	if b.Node == nil || b.Replaced || b.Control && b.Node.DataAtom != atom.Select || b.Part == TableCell {
		return 0
	}
	return b.Style.AspectRatio
}

// heightFor and widthFor return the content height for a content width, and the
// other way round, in a box with a ratio. The ratio is of the box that
// box-sizing names, unless it is written with auto.
func (b *Box) heightFor(w, sideways, upright unit) unit {
	if b.Style.BorderBox && !b.Style.AutoRatio {
		return max(0, units(pixels(w+sideways)/b.ratio())-upright)
	}
	return units(pixels(w) / b.ratio())
}

func (b *Box) widthFor(h, sideways, upright unit) unit {
	if b.Style.BorderBox && !b.Style.AutoRatio {
		return max(0, units(pixels(h+upright)*b.ratio())-sideways)
	}
	return units(pixels(h) * b.ratio())
}
