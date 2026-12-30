package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/flex"
)

// Text and atomic inlines can use the line breaker in logical coordinates.
// The atomic boxes themselves keep their physical orientation.
func (b *Box) verticalText() bool {
	if !b.Style.Sideways || b.Format != Lines || b.Control || b.Replaced || len(b.Children) == 0 {
		return false
	}
	return verticalInlines(b.Children) && !b.verticalFloats()
}

func verticalInlines(children []*Box) bool {
	for _, k := range children {
		if floated(k) {
			continue
		}
		switch k.Kind {
		case Text, Break, Placeholder:
		case Inline:
			if !verticalInlines(k.Children) {
				return false
			}
		case Atomic:
		default:
			return false
		}
	}
	return true
}

// orthogonalHeight supplies the inline constraint for a vertical block
// in horizontal flow. A definite containing block wins. Otherwise use
// the parent's limits and the nearest scrollport, capped by the viewport.
func (e *engine) orthogonalHeight(parent *Box, h unit) unit {
	if h >= 0 {
		return h
	}
	limit := unbounded
	if e.viewport.Y > 0 {
		limit = px(e.viewport.Y)
	}
	for p := parent; p != nil; p = p.Parent {
		scroll := p.Style.ScrollsY()
		if p != parent && !scroll {
			continue
		}
		u, base := used(p, 0), e.around(p)
		available := p.contentHeight(p.Style.MaxHeight, base, u, unbounded)
		if scroll {
			if size := e.given(p); size >= 0 {
				available = min(available, size)
			}
		}
		limit = min(limit, max(p.minHeight(base, u), available))
		if scroll {
			break
		}
	}
	if limit == unbounded {
		return -1
	}
	return limit
}

// fitHeight fits a vertical line between its min-content and max-content
// advances. The available space includes the edges of the box.
func (e *engine) fitHeight(b *Box, avail, base unit, u edges, width unit) unit {
	measure := func(length unit) unit {
		var room *shape
		if set(b.Style.Width) {
			w := resolveWidth(b.Style.Width, width)
			if b.Style.BorderBox {
				w = max(0, w-u.inner(1, 3))
			}
			room = &shape{ctx: context{floats: b.verticalContext()}, width: length, height: w}
		}
		return e.breakLines(b, length, room).widest
	}
	hi := measure(unbounded)
	room := avail - u.inner(0, 2) - u.margin[0] - u.margin[2]
	if room < hi {
		hi = min(hi, max(room, measure(0)))
	}
	return max(b.minHeight(base, u), min(hi, b.contentHeight(b.Style.MaxHeight, base, u, endless)))
}

// leastHeight is the min-content height of a laid out vertical block, with its
// edges. Lines wrap as tightly as they can and blocks stack across the page, so
// the tallest child sets it. A box in another direction keeps its own height.
func (e *engine) leastHeight(f *Fragment, base unit) unit {
	b := f.Box
	if !b.Style.Sideways || b.Replaced || b.Control {
		return f.Size.Y
	}
	u := used(b, 0)
	edge := u.inner(0, 2)
	if h := b.contentHeight(b.Style.Height, base, u, -1); h >= 0 {
		return max(b.minHeight(base, u), min(h, b.contentHeight(b.Style.MaxHeight, base, u, endless))) + edge
	}
	if b.verticalText() {
		return e.fitHeight(b, 0, base, u, 0) + edge
	}
	var least unit
	if !b.contains(styles.ContainHeight) {
		for _, k := range f.Children {
			if k.Box == nil || k.Box.Out {
				continue
			}
			size := e.leastHeight(k, -1) + k.Margin[0] + k.Margin[2]
			if b.Format == FlexColumn && !b.Style.Wrap {
				least += size
			} else {
				least = max(least, size)
			}
		}
	}
	return max(b.minHeight(base, u), min(least, b.contentHeight(b.Style.MaxHeight, base, u, endless))) + edge
}

// verticalWidth counts lines before turning them into physical columns.
// A clamp can end partway through a child block.
func (e *engine) verticalWidth(b *Box, limit int) (unit, int) {
	avail := b.contentHeight(b.Style.Height, -1, used(b, 0), unbounded)
	if b.Out || b.Parent != nil && (b.Parent.Format == Flow || b.Parent.Format == Grid) {
		if h := e.given(b); h >= 0 {
			avail = h
		} else if b.Parent != nil && b.Parent.Format == Grid && automatic(b.Style.Height) {
			if room := e.around(b); room >= 0 {
				avail = e.fitHeight(b, room, room, used(b, 0), 0)
			}
		}
	}
	// A single flex line gives stretched items a definite inline size
	// before measuring their block-axis contribution.
	if p := b.Parent; p != nil && p.Format == FlexRow && !p.Style.Wrap && automatic(b.Style.Height) {
		if h := e.given(b); h >= 0 {
			avail = h
		}
	}
	u := used(b, 0)
	avail = max(b.minHeight(-1, u), min(avail, b.contentHeight(b.Style.MaxHeight, -1, u, unbounded)))
	return e.verticalWidthAt(b, avail, limit)
}

func (e *engine) verticalWidthAt(b *Box, avail unit, limit int) (unit, int) {
	fs := b.verticalContext()
	lines := e.breakLines(b, avail, &shape{ctx: context{floats: fs}, width: avail, height: -1}).lines
	if len(lines) == 0 {
		return max(0, fs.clear("both")), 0
	}
	if limit > 0 && limit < len(lines) {
		lines = lines[:limit]
	}
	last := lines[len(lines)-1]
	before, after := e.lineTrim(b, lines)
	width := max(0, last.Top+last.Height-before-after)
	if independent(b) || b.Parent == nil || !b.Parent.Style.Sideways {
		width = max(width, fs.clear("both"))
	}
	return width, len(lines)
}

// verticalContext is where the floats among vertical lines go.
func (b *Box) verticalContext() *floats {
	return &floats{vertical: true, rl: b.Style.VerticalRL, up: b.Style.BottomUp}
}

// Place each line in its own column. The text runs keep their logical
// advances, so painting only turns the individual line, not the whole box.
func (e *engine) verticalLines(f *Fragment, ctx context, w, h unit) unit {
	b := f.Box
	if h < 0 {
		h = max(f.least, min(f.most, e.breakLines(b, unbounded, nil).widest))
	}
	if ctx.floats == nil || !ctx.floats.vertical {
		ctx = context{floats: b.verticalContext()}
	}
	fs := ctx.floats
	t := e.breakLines(b, h, &shape{ctx: ctx, width: h, height: w})
	for _, k := range t.floats {
		fs.upright(k, w, h)
	}
	// Static positions come from the same logical lines as the text.
	for i := range t.pending {
		p := &t.pending[i]
		x, y := p.at.Y, p.at.X
		if b.Style.VerticalRL {
			x = w - x
		}
		if b.Style.BottomUp {
			y = h - y
		}
		p.at = pt(x, y)
		p.up, p.rtl = p.rtl != b.Style.BottomUp, b.Style.VerticalRL
	}
	f.Pending = t.pending
	f.Children = t.floats
	f.vertical = true
	f.Lines = t.lines
	before, _ := e.lineTrim(b, f.Lines)
	for i := range f.Lines {
		l := &f.Lines[i]
		x := l.Top - before
		if b.Style.VerticalRL {
			x = w - x - l.Height
		}
		l.Left, l.Top = x, l.Left
		if b.Style.BottomUp {
			_, end := l.span()
			l.Top = h - l.Top - end
		}
	}
	// The line origins are physical now. Turn the inline boxes around
	// those origins too, so anchors, hit testing and painting agree.
	f.Inlines = e.inlineRects(f.Lines, w, h, true)
	for inlines := f.Inlines; len(inlines) > 0; {
		i := inlines[0].Line
		l := &f.Lines[i]
		var end unit
		if b.Style.BottomUp {
			_, end = l.span()
		}
		for len(inlines) > 0 && inlines[0].Line == i {
			inlines[0].Rect = l.verticalRect(inlines[0].Rect, b.Style.BottomUp, end)
			inlines = inlines[1:]
		}
	}
	e.positionInlines(f)
	return t.widest
}

// verticalRect turns a box around the physical line origin, using the
// same rotation as verticalLine uses for the glyphs.
func (l *Line) verticalRect(r rect, up bool, end unit) rect {
	at := pt(l.Left, l.Top)
	a, z := r.Min.Sub(at), r.Max.Sub(at)
	if up {
		return box(a.Y, end-z.X, z.Y, end-a.X).Add(at)
	}
	return box(l.Height-z.Y, a.X, l.Height-a.Y, z.X).Add(at)
}

func (s spot) verticalLine(l Line, up bool) spot {
	m := affine.Matrix{0, -1, pixels(l.Height), 1, 0, 0}
	if up {
		_, end := l.span()
		m = affine.Matrix{0, 1, 0, -1, 0, pixels(end)}
	}
	m = m.Around(pixels(s.at.X+l.Left), pixels(s.at.Y+l.Top))
	if s.m != nil {
		m = s.m.Mul(m)
	}
	s.m = &m
	return s
}

// A plain auto-sized block can itself split around a spanner or a
// forced column break. Retain a fragment of the wrapper in each column.
func (b *Box) columnWrapper() *Box {
	if len(b.Children) != 1 {
		return nil
	}
	k := b.Children[0]
	if k.Kind != Block || k.Format != Flow || k.Out || floated(k) || independent(k) || !k.Style.Sideways || !automatic(k.Style.Height) {
		return nil
	}
	if len(k.Children) == 1 && definite(k.Style.Width) && !k.Style.ClipX {
		child := k.Children[0]
		if definite(child.Style.Width) && resolve(child.Style.Width, 0) > resolve(k.Style.Width, 0) {
			return k
		}
	}
	if !automatic(k.Style.Width) || len(k.Children) < 2 {
		return nil
	}
	for _, child := range k.Children {
		if child.spans() || child.Style.BreakAfter == styles.BreakForced || child.Style.BreakBefore == styles.BreakForced {
			return k
		}
	}
	return nil
}

// With an unconstrained inline size, vertical text blocks can be
// measured at their natural width and balanced at block boundaries.
func (b *Box) balanceVerticalBlocks() bool {
	c := b.Style
	if !c.Sideways || b.Format != Flow || c.ColumnCount < 2 || c.FillAuto || !automatic(c.Width) || !automatic(c.Height) || set(c.ColumnWidth) || set(c.ColumnHeight) || len(b.Children) < 2 {
		return false
	}
	for _, k := range b.Children {
		if k.Kind != Block || floated(k) || !k.verticalText() || k.spans() || k.Style.BreakAfter == styles.BreakForced || k.Style.BreakBefore == styles.BreakForced {
			return false
		}
	}
	return true
}

func (e *engine) verticalBlockBreaks(b *Box) ([]int, unit) {
	sizes := make([]float64, len(b.Children))
	for i, k := range b.Children {
		_, w := e.outer(k)
		sizes[i] = float64(w)
	}
	return flex.Lines(sizes, -1, 0, true, b.Style.ColumnCount)
}

// When breaks already separate the children, vertical columns can be
// placed directly. Each run between spanners shares a block-start edge.
func (b *Box) verticalColumns() bool {
	if !b.Style.Sideways || b.Format != Flow || !b.columned() || b.Style.ColumnCount < 1 && !definite(b.Style.Height) || set(b.Style.ColumnHeight) || len(b.Children) == 0 {
		return false
	}
	if b.balanceVerticalBlocks() {
		return true
	}
	var prev *Box
	kids := b.Children
	if wrap := b.columnWrapper(); wrap != nil {
		kids = wrap.Children
	}
	for _, k := range kids {
		if k.Kind != Block || floated(k) || !k.verticalText() && !(k.Style.Sideways && (len(k.Children) == 0 || k.contains(styles.ContainHeight)) && definite(k.Style.Width) && !k.Replaced && !k.Control) {
			return false
		}
		if prev != nil && !prev.spans() && !k.spans() && prev.Style.BreakAfter != styles.BreakForced && k.Style.BreakBefore != styles.BreakForced {
			// A block filling the entire column also forces its successor
			// into the next one, even without an explicit column break.
			if !definite(b.Style.Width) || !definite(prev.Style.Width) || resolve(prev.Style.Width, 0) < resolve(b.Style.Width, 0) && !(k.Style.Unbroken && definite(k.Style.Width) && resolve(prev.Style.Width, 0)+resolve(k.Style.Width, 0) > resolve(b.Style.Width, 0)) {
				return false
			}
		}
		prev = k
	}
	return true
}

// A spanner occupies a run by itself.
func columnRun(kids []*Box) int {
	if kids[0].spans() {
		return 1
	}
	for i, k := range kids[1:] {
		if k.spans() {
			return i + 1
		}
	}
	return len(kids)
}

func (e *engine) verticalColumnLayout(f *Fragment, w, h unit) unit {
	b := f.Box
	if wrap := b.columnWrapper(); wrap != nil {
		copyBox := *b
		copyBox.Children = wrap.Children
		part := &Fragment{Box: &copyBox}
		height := e.verticalColumnLayout(part, w, h)
		f.columnAreas, f.rules = part.columnAreas, part.rules
		for _, child := range part.Children {
			if child.Box.spans() {
				f.Children = append(f.Children, child)
				continue
			}
			piece := &Fragment{Box: wrap, Pos: child.Pos, Size: child.Size, Children: []*Fragment{child}}
			child.Pos = point{}
			if definite(wrap.Style.Width) {
				piece.Size.X = min(child.Size.X, resolve(wrap.Style.Width, 0))
				if b.Style.VerticalRL {
					piece.Pos.X += child.Size.X - piece.Size.X
					child.Pos.X = piece.Size.X - child.Size.X
				}
			}
			f.Children = append(f.Children, piece)
		}
		return height
	}
	if h < 0 {
		for _, k := range b.Children {
			size := e.breakLines(k, unbounded, nil).widest
			if !k.spans() {
				n := unit(b.Style.ColumnCount)
				size = size*n + columnGap(b, 0)*(n-1)
			}
			h = max(h, size)
		}
	}
	each, count, step := columnWidth(b, h)
	f.columnAreas = nil
	var ends []int
	if b.balanceVerticalBlocks() {
		ends, _ = e.verticalBlockBreaks(b)
	}
	var x unit
	for kids := b.Children; len(kids) > 0; {
		n := columnRun(kids)
		start := len(f.Children)
		var width, offset unit
		col := 0
		for i, k := range kids[:n] {
			if i > 0 && (ends == nil || i == ends[col]) {
				col++
				offset = 0
			}
			y, height := unit(col)*step, each
			if k.spans() {
				height = h
			}
			m := used(k, w).margin
			in := input{avail: w, height: height, forceW: -1, forceH: -1, shrink: true}
			if automatic(k.Style.Height) {
				in.forceH = max(0, height-m[0]-m[2])
			}
			kid := e.layout(k, in)
			// A single breakable block before a spanner is balanced
			// along the block axis, even with column-fill:auto.
			if n == 1 && !k.spans() && len(k.Children) == 0 && !k.Style.Unbroken && count > 1 && kid.Size.X > 0 {
				size := max(px(1), w-x)
				if len(kids) > 1 || !b.Style.FillAuto {
					size = min(size, max(px(1), (kid.Size.X+unit(count-1))/unit(count)))
				}
				left := kid.Size.X
				for j := 0; left > 0 && j < mostColumns; j++ {
					part := *kid
					part.Size.X = min(left, size)
					part.Pos = pt(x+m[3], unit(j)*step+m[0])
					if b.Style.VerticalRL {
						part.Pos.X = w - x - m[1] - part.Size.X
					}
					if startsBottom(b.Style) {
						part.Pos.Y = h - unit(j)*step - m[2] - part.Size.Y
					}
					f.Children = append(f.Children, &part)
					width = max(width, m[3]+part.Size.X+m[1])
					left -= part.Size.X
				}
				continue
			}
			kid.Pos = pt(x+offset+m[3], y+m[0])
			if b.Style.VerticalRL {
				kid.Pos.X = w - x - offset - m[1] - kid.Size.X
			}
			if startsBottom(b.Style) {
				kid.Pos.Y = h - y - m[2] - kid.Size.Y
			}
			if offset == 0 && !k.spans() && b.Style.ColumnSnap != nil {
				top := y
				if startsBottom(b.Style) {
					top = h - y - each
				}
				f.columnAreas = append(f.columnAreas, box(x, top, w, top+each))
			}
			offset += m[3] + kid.Size.X + m[1]
			width = max(width, offset)
			f.Children = append(f.Children, kid)
		}
		if b.ruled() {
			left := x
			if b.Style.VerticalRL {
				left = w - x - width
			}
			columns := len(f.Children) - start
			if ends != nil {
				columns = len(ends)
			}
			for j := 1; j < columns; j++ {
				top := unit(j) * step
				if startsBottom(b.Style) {
					top = h - top + step - each
				}
				f.rules = append(f.rules, box(left, top-step+each, left+width, top))
			}
		}
		x += width
		kids = kids[n:]
	}
	return h
}

// When the only content is floats, place their margin boxes with the
// ordinary float algorithm in logical coordinates. The inline axis runs
// down the page and block progression determines the physical X origin.
func (b *Box) verticalFloats() bool {
	if !b.Style.Sideways || b.Format != Flow && b.Format != Lines || b.columned() || len(b.Children) == 0 {
		return false
	}
	hasFloat := false
	for _, k := range b.Children {
		if floated(k) {
			hasFloat = true
		} else if k.Kind != Placeholder && (k.Kind != Text || !blank(k)) {
			return false
		}
	}
	return hasFloat
}

func (e *engine) floatAcross(b *Box, f *Fragment, w, h unit) unit {
	return e.placeVerticalFloats(b, f, w, h, context{floats: b.verticalContext()})
}

func (e *engine) placeVerticalFloats(b *Box, f *Fragment, w, h unit, ctx context) unit {
	for _, k := range b.Children {
		if k.Kind == Placeholder && f != nil {
			start := unit(0)
			if b.Style.VerticalRL {
				start = w
			}
			f.Pending = append(f.Pending, pending{box: k.Held, at: pt(start, 0), rtl: b.Style.VerticalRL})
		}
		if !floated(k) {
			continue
		}
		kid := e.float(k, w, h).turned().settle(ctx, h, 0)
		if f != nil {
			ctx.floats.upright(kid, w, h)
			f.Children = append(f.Children, kid)
		}
	}
	return max(0, ctx.floats.clear("both")-ctx.y)
}

// Floats can stack one per line at min-content, or share the inline
// axis until a clearance forces a new line at max-content.
func (e *engine) floatHeights(b *Box, w unit) (lo, hi unit) {
	var line unit
	for _, k := range b.Children {
		if !floated(k) {
			continue
		}
		if k.Style.Clear != "" && k.Style.Clear != "none" {
			line = 0
		}
		size := e.float(k, w, -1).size.Y
		line += size
		lo, hi = max(lo, size), max(hi, line)
	}
	return lo, hi
}

func (b *Box) verticalAutoWidth() bool {
	return b.verticalText() || b.verticalColumns() || b.columned() && b.splitVerticalColumns() || b.Style.Sideways && b.Format == Lines && len(b.Children) == 0 && !b.Control && !b.Replaced
}

// Block children progress horizontally, including nested formatting
// contexts and children with an orthogonal writing mode.
func (b *Box) verticalStack() bool {
	if !b.Style.Sideways || b.Format != Flow || b.columned() || len(b.Children) == 0 {
		return false
	}
	blocks := false
	for _, k := range b.Children {
		if k.Kind == Placeholder {
			continue
		}
		if floated(k) {
			continue
		}
		if k.Kind != Block {
			return false
		}
		blocks = true
	}
	return blocks
}

// blockExtent is how far the contents of a vertical box w wide reach from the
// side that its blocks or lines start at.
func (f *Fragment) blockExtent(w unit) unit {
	var extent unit
	if f.vertical {
		for _, line := range f.Lines {
			extent += line.Height
		}
	}
	for _, k := range f.Children {
		// Only a formatting context root encloses its own floats.
		if floated(k.Box) && !independent(f.Box) && f.Box.Parent != nil && f.Box.Parent.Style.Sideways {
			continue
		}
		if f.Box.Style.VerticalRL {
			extent = max(extent, w-k.Pos.X+k.Margin[3])
		} else {
			extent = max(extent, k.Pos.X+k.Size.X+k.Margin[1])
		}
	}
	return extent
}

// besideFloats reports whether the lines of a box in a vertical stack make room for
// the floats of the stack.
func (b *Box) besideFloats() bool {
	p := b.Parent.Style
	return b.verticalText() && !independent(b) && b.Style.VerticalRL == p.VerticalRL && b.Style.BottomUp == p.BottomUp
}

// Through an unbordered block the first and last margins meet the
// parent's own margins. Stop at the edge of the formatting context.
func (b *Box) adjoiningChild(side int) *Box {
	if b.Kind != Block || b.Parent == nil || !b.Parent.Style.Sideways || b.Parent.Format != Flow ||
		b.Style.VerticalRL != b.Parent.Style.VerticalRL || independent(b) || b.edged(side) || !b.Style.Sideways || b.Format != Flow || len(b.Children) == 0 || b.columned() {
		return nil
	}
	i := 0
	if (side == 3) == b.Style.VerticalRL {
		if !automatic(b.Style.Width) || set(b.Style.MinWidth) {
			return nil
		}
		i = len(b.Children) - 1
	}
	k := b.Children[i]
	if k.Kind != Block || floated(k) || clears(k) {
		return nil
	}
	return k
}

// An empty block can collapse through both block edges. Floating
// children do not give it an in-flow width.
func (k *Box) collapsesAcross() bool {
	width := k.Style.Width
	return (automatic(width) || definite(width) && resolve(width, 0) == 0) &&
		!set(k.Style.MinWidth) && !k.edged(1) && !k.edged(3) && !independent(k) &&
		(k.verticalAutoWidth() && !slices.ContainsFunc(k.Children, func(child *Box) bool { return !blank(child) }) || k.verticalFloats())
}

// stackMargins assigns each collapsed margin to the outermost block.
// Use the same margins for intrinsic sizing and final placement.
func (b *Box) stackMargins(base unit) [4]unit {
	m := used(b, base).margin
	for _, side := range []int{1, 3} {
		if b.Parent.adjoiningChild(side) == b {
			m[side] = 0
			if b.collapsesAcross() {
				m[4-side] = 0
				break
			}
			continue
		}
		s := strut{}.with(m[side])
		for k := b.adjoiningChild(side); k != nil; k = k.adjoiningChild(side) {
			s = s.with(resolve(k.Style.Margin[side], base))
			if k.collapsesAcross() {
				s = s.with(resolve(k.Style.Margin[4-side], base))
			}
		}
		m[side] = s.sum()
	}
	return m
}

// A vertical stack counts adjacent margins once, both when measuring
// its intrinsic width and when placing the blocks.
func (b *Box) adjoining(k *Box, previous *strut, m [4]unit) unit {
	before, after := 3, 1
	if b.Style.VerticalRL {
		before, after = 1, 3
	}
	joined := previous.with(m[before])
	overlap := previous.sum() + m[before] - joined.sum()
	*previous = strut{}.with(m[after])
	// Both sides of an empty block join the same set of margins.
	if k.collapsesAcross() {
		*previous = joined.with(m[after])
		overlap += joined.sum() + m[after] - previous.sum()
	}
	return overlap
}

// verticalContext is where a box starts in the float context of a vertical
// stack, whose axes are those of its lines.
func (in input) verticalContext(b *Box, u edges) context {
	before := 3
	if b.Style.VerticalRL {
		before = 1
	}
	return context{floats: in.floats, x: in.x + u.border[0] + u.pad[0], y: in.y + u.border[before] + u.pad[before]}
}

// besideWidth is how wide the lines of a box are between the floats of its
// vertical stack, which is w wide, with its padding and border.
func (e *engine) besideWidth(k *Box, in input, w unit) unit {
	u := used(k, w)
	high := in.forceH - u.inner(0, 2)
	if in.forceH < 0 {
		high = k.contentHeight(k.Style.Height, in.height, u, in.height)
	}
	high = max(0, high)
	// The floats in its own lines are placed again when it is laid out.
	trial := *in.floats
	trial.list = slices.Clone(trial.list)
	ctx := in.verticalContext(k, u)
	ctx.floats = &trial
	width := u.inner(1, 3)
	if lines := e.breakLines(k, high, &shape{ctx: ctx, width: high, height: -1}).lines; len(lines) > 0 {
		last := lines[len(lines)-1]
		width += last.Top + last.Height
	}
	lo, hi := e.widths(k, u, w)
	return max(lo, min(hi, width))
}

// stackAcross returns the inline size and the block extent including
// collapsed margins. Adding the trailing margin to each child's border
// position would count it twice for a block that collapses through.
func (e *engine) stackAcross(f *Fragment, w, h unit) (unit, unit) {
	c := f.Box.Style
	// Flex and grid items get their available width from the parent
	// layout even when their own width is auto.
	fallback := automatic(c.Width) && e.viewport.X > 0 && (f.Box.Parent == nil || !f.Box.Parent.arranges())
	fs := f.Box.verticalContext()
	var x, tall unit
	var previous strut
	for _, k := range f.Box.Children {
		if floated(k) {
			kid := e.float(k, w, h).turned().settle(context{floats: fs}, h, x)
			fs.upright(kid, w, h)
			f.Children = append(f.Children, kid)
			continue
		}
		if k.Kind == Placeholder {
			left := x
			if c.VerticalRL {
				left = w - x
			}
			at := pt(left, 0)
			if startsBottom(c) {
				at.Y = max(h, 0)
			}
			f.Pending = append(f.Pending, pending{box: k.Held, at: at, rtl: c.VerticalRL, up: startsBottom(c)})
			continue
		}
		m := k.stackMargins(max(h, 0))
		in := input{shrink: !k.Style.Sideways && !fills(k.Style.MaxWidth) || k.verticalAutoWidth() || k.verticalFloats(), avail: w, height: h, forceW: -1, forceH: -1}
		mode := k.across()
		up := startsBottom(c)
		if (k.Format != Table || !k.verticalTable()) && (k.Style.Sideways || mode == "stretch") && h >= 0 && automatic(k.Style.Height) && !k.Replaced && alignment.Stretched(mode) {
			in.forceH = k.stretchedHeight(h, used(k, h))
		}
		before, after := m[3], m[1]
		if c.VerticalRL {
			before, after = after, before
		}
		// Clearance is determined at the hypothetical border edge,
		// before a zero-width block's end margin collapses through it.
		border := x - previous.sum() + previous.with(before).sum()
		if clears(k) && fs.clear(k.Style.Clear) > border {
			border = fs.clear(k.Style.Clear)
			x = border - before
			previous = strut{}.with(after)
		} else {
			x -= f.Box.adjoining(k, &previous, m)
		}
		// Floats in ordinary blocks belong to the enclosing formatting
		// context and can share a column with floats in later siblings.
		if k.verticalFloats() && !independent(k) && k.Style.VerticalRL == c.VerticalRL && k.Style.BottomUp == c.BottomUp && (h >= 0 || definite(k.Style.Height)) {
			in.floats, in.x, in.y = fs, m[0], border
			if automatic(k.Style.Width) {
				u := used(k, max(0, h))
				minimum, _ := e.widths(k, u, w)
				in.forceW = max(minimum, u.inner(1, 3))
			}
		}
		if len(fs.list) > 0 && k.besideFloats() {
			in.floats, in.x, in.y = fs, m[0], border
			if automatic(k.Style.Width) {
				in.forceW = e.besideWidth(k, in, w)
			}
		}
		if fallback && !k.Style.Sideways && (automatic(k.Style.Width) || k.Style.Width.DependsOnBase()) {
			in.avail = px(e.viewport.X)
		}
		var kid *Fragment
		if w > 0 && h > 0 && k.nestedVertical(f.Box) {
			kid = e.nestedAcross(k, w, h, border)
		} else {
			kid = e.layout(k, in)
		}
		// Once an auto inline size is known, resolve percentage padding
		// against it instead of the physical width of the vertical stack.
		if h < 0 && in.floats == nil && k.Style.Sideways && automatic(k.Style.Height) && (k.Style.Padding[1].DependsOnBase() || k.Style.Padding[3].DependsOnBase()) {
			in.height = kid.Size.Y
			// The query-dependent descendants can shrink at the narrower
			// width. Keep the original intrinsic basis for this layout.
			if k.Style.QueryPaddingBasis > 0 {
				in.height = units(k.Style.QueryPaddingBasis)
				in.forceH = in.height
			}
			kid = e.layout(k, in)
			kid.paddingBasis = in.height
		}
		kid.Margin = m
		// An orthogonal formatting context must fit beside prior floats
		// over its entire block extent, or move to the next free band.
		if len(fs.list) > 0 && !k.Style.Sideways && h >= 0 {
			for {
				start, end := fs.band(0, h, border, kid.Size.X)
				next, more := fs.below(border)
				if end-start >= kid.Size.Y+m[0]+m[2] || !more {
					if up {
						m[2] += h - end
					} else {
						m[0] += start
					}
					break
				}
				border = next
				x = next - before
			}
		}
		kid.Pos = pt(border, m[0])
		if c.VerticalRL {
			kid.Pos.X = w - border - kid.Size.X
		}
		if h >= 0 {
			free := h - m[0] - m[2] - kid.Size.Y
			if free > 0 && k.Style.Margin[0].Auto {
				if k.Style.Margin[2].Auto {
					free /= 2
				}
				kid.Pos.Y += free
			} else if up && !k.Style.Margin[2].Auto {
				kid.Pos.Y = h - m[2] - kid.Size.Y - alignment.Offset(alignment.Mirror(mode), free)
			} else {
				kid.Pos.Y += alignment.Offset(mode, free)
			}
		}
		x += m[3] + kid.Size.X + m[1]
		tall = max(tall, m[0]+kid.Size.Y+m[2])
		f.Children = append(f.Children, kid)
	}
	if independent(f.Box) || f.Box.Parent == nil || !f.Box.Parent.Style.Sideways {
		x = max(x, fs.clear("both"))
	}
	return tall, max(0, x)
}

// fillStack makes the blocks of a vertical stack as tall as it is, once that
// is known to be h from the tallest of them.
func (e *engine) fillStack(f *Fragment, w, h unit) {
	for i, old := range f.Children {
		k := old.Box
		m := old.Margin
		if floated(k) || k.Kind != Block || !k.Style.Sideways || !automatic(k.Style.Height) || k.Replaced || k.Format == Table || k.nestedVertical(f.Box) ||
			k.verticalFloats() || old.paddingBasis > 0 || k.Style.Margin[0].Auto || k.Style.Margin[2].Auto || !alignment.Stretched(k.across()) {
			continue
		}
		full := k.stretchedHeight(h, used(k, h))
		if full <= old.Size.Y {
			continue
		}
		e.Relayouts++
		kid := e.layout(k, input{avail: w, height: h, forceW: old.Size.X, forceH: full})
		kid.Margin, kid.Pos = m, old.Pos
		f.Children[i] = kid
	}
}

func (b *Box) splitVerticalColumns() bool {
	if b.Format != Flow || !b.Style.Sideways {
		return false
	}
	split := false
	for _, k := range b.Children {
		if k.Kind == Placeholder {
			continue
		}
		if k.Kind != Block || floated(k) {
			return false
		}
		if k.verticalStack() && k.Style.VerticalRL == b.Style.VerticalRL {
			split = true
		}
		if k.Node == nil && k.verticalText() || b.Style.FillAuto && (k.Format == Table && k.verticalTable() || k.nestedVertical(b)) {
			split = true
		}
	}
	return split
}

// Split a continuous block strip at each column spanner, then balance
// each intervening row separately. Anchor queries inside the strip have
// already been resolved in its unfragmented coordinates.
func (f *Fragment) verticalRows(w, h, each, step, total unit, n int) bool {
	type span struct {
		k     *Fragment
		start unit
	}
	var spans []span
	rl := f.Box.Style.VerticalRL
	var collect func(*Fragment, unit)
	collect = func(parent *Fragment, x unit) {
		for _, k := range parent.Children {
			left := x + k.Pos.X
			if k.Box.spans() {
				if rl {
					left = w - left - k.Size.X
				}
				spans = append(spans, span{k, left})
			} else if k.Box.Format == Flow && !k.Box.columned() && !k.Box.Out {
				collect(k, left)
			}
		}
	}
	collect(f, 0)
	if len(spans) == 0 {
		return false
	}
	strip := *f
	f.Children = nil
	var from, used unit
	row := func(to unit) {
		length := to - from
		if length <= 0 {
			return
		}
		width := (length + unit(n) - 1) / unit(n)
		left := used
		if rl {
			left = w - used - width
		}
		for i := unit(0); i < unit(min(n, mostColumns)) && i*width < length; i++ {
			start := from + i*width
			if rl {
				start = w - start - width
			}
			part := strip
			part.Size.X = width
			part.sliceAcross(start, rl)
			y := i * step
			if startsBottom(f.Box.Style) {
				y = h - each - y
			}
			for _, kid := range part.Children {
				kid.Pos = kid.Pos.Add(pt(left, y))
				f.Children = append(f.Children, kid)
			}
		}
		used += width
	}
	for _, s := range spans {
		row(s.start)
		piece := *s.k
		piece.Pos = pt(used, 0)
		if rl {
			piece.Pos.X = w - used - piece.Size.X
		}
		piece.Size.Y = h - piece.Margin[0] - piece.Margin[2]
		piece.Pos.Y = piece.Margin[0]
		f.Children = append(f.Children, &piece)
		used += piece.Size.X
		from = s.start + piece.Size.X
	}
	row(total)
	return true
}

// flowVerticalColumns distributes vertical lines along the inline axis.
// Resolve positioned inlines on the continuous strip first, then fragment
// their boxes at the same column boundaries as the lines.
func (f *Fragment) flowVerticalColumns(w, h, each, step unit, n int) {
	c := f.Box.Style
	extent := w
	if !c.FillAuto && n > 0 {
		// Balance whole lines, including anonymous runs following blocks.
		var total, largest unit
		measure := func(lines []Line) {
			for _, l := range lines {
				total += l.Height
				largest = max(largest, l.Height)
			}
		}
		measure(f.Lines)
		for _, k := range f.Children {
			if k.Box.Node == nil && len(k.Lines) > 0 {
				measure(k.Lines)
			} else if !k.Box.Out {
				total += k.Size.X
			}
		}
		if largest == 0 && total > 0 {
			extent = min(w, (total+unit(n)-1)/unit(n))
		}
		if largest > 0 {
			lines := (total + largest - 1) / largest
			extent = min(w, largest*((lines+unit(n)-1)/unit(n)))
		}
	}
	offset := func(i unit) point {
		x, y := -i*extent, i*step
		if c.VerticalRL {
			x = -x
			if automatic(c.Width) {
				x += extent - w
			}
		}
		if startsBottom(c) {
			y = h - each - y
		}
		return pt(x, y)
	}
	column := func(x unit) unit {
		if c.VerticalRL {
			x = w - x
		}
		return max(0, x/extent)
	}
	moveLines := func(f *Fragment, x unit) {
		for i := range f.Lines {
			l := &f.Lines[i]
			by := offset(column(x + l.Left + l.Height/2))
			l.Left += by.X
			l.Top += by.Y
		}
		for i := range f.Inlines {
			in := &f.Inlines[i]
			in.Rect = in.Rect.Add(offset(column(x + (in.Rect.Min.X+in.Rect.Max.X)/2)))
		}
	}
	moveLines(f, 0)
	kids := f.Children
	f.Children = nil
	for _, kid := range kids {
		if kid.Box.Node == nil && len(kid.Lines) > 0 {
			moveLines(kid, kid.Pos.X)
			f.Children = append(f.Children, kid)
			continue
		}
		start, end := kid.Pos.X, kid.Pos.X+max(0, kid.Size.X-1)
		if c.VerticalRL {
			start++
			end++
		}
		first, last := column(start), column(end)
		if first > last {
			first, last = last, first
		}
		for i := first; i <= min(last, first+mostColumns-1); i++ {
			by := offset(i)
			part := *kid
			part.Pos = kid.Pos.Add(by)
			part.acrossTail = part.acrossTail || i > first
			left := unit(0)
			if c.VerticalRL {
				left = w - extent
				if automatic(c.Width) {
					left = 0
				}
			}
			if first != last {
				end := min(left+extent, part.Pos.X+part.Size.X)
				part.Pos.X = max(left, part.Pos.X)
				part.Size.X = max(0, end-part.Pos.X)
				part.sliceAcrossWidth(part.Pos.X-by.X-kid.Pos.X, kid.Size.X, c.VerticalRL)
			}
			f.Children = append(f.Children, &part)
		}
	}
}

// sliceAcross copies the descendants intersecting this vertical fragment.
func (f *Fragment) sliceAcross(start unit, rl bool) {
	f.sliceAcrossWidth(start, 0, rl)
}

func (f *Fragment) sliceAcrossWidth(start, whole unit, rl bool) {
	if f.vertical && len(f.Lines) > 0 {
		lines := f.Lines
		f.Lines = nil
		for _, line := range lines {
			middle := line.Left + line.Height/2
			if middle >= start && middle < start+f.Size.X {
				line.Left -= start
				f.Lines = append(f.Lines, line)
			}
		}
		inlines := f.Inlines
		f.Inlines = nil
		for _, in := range inlines {
			middle := (in.Rect.Min.X + in.Rect.Max.X) / 2
			if middle >= start && middle < start+f.Size.X {
				in.Rect = in.Rect.Add(pt(-start, 0))
				f.Inlines = append(f.Inlines, in)
			}
		}
	}
	kids := f.Children
	f.Children = nil
	for _, k := range kids {
		lo, hi := max(start, k.Pos.X), min(start+f.Size.X, k.Pos.X+k.Size.X)
		// Only a column break clips an overflowing positioned child.
		// Keep overflow beyond the original block-start edge.
		if k.Box.Out && whole > 0 && !f.Box.Style.ClipX {
			if rl && start+f.Size.X == whole {
				hi = k.Pos.X + k.Size.X
			}
			if !rl && start == 0 {
				lo = k.Pos.X
			}
		}
		if hi <= lo {
			continue
		}
		part := *k
		part.Pos.X, part.Size.X = lo-start, hi-lo
		if part.Size.X != k.Size.X {
			part.acrossTail = lo > k.Pos.X
			if rl {
				part.acrossTail = hi < k.Pos.X+k.Size.X
			}
			part.sliceAcrossWidth(lo-k.Pos.X, k.Size.X, rl)
		}
		f.Children = append(f.Children, &part)
	}
}

func (b *Box) nestedVertical(parent *Box) bool {
	return parent.columned() && parent.Style.FillAuto && b.columned() && b.Style.FillAuto && b.Style.Sideways && b.Style.VerticalRL == parent.Style.VerticalRL && b.Format == Flow && automatic(b.Style.Width) && automatic(b.Style.Height)
}

// The first set of inner columns only has the unused part of the
// outer column available. Later sets start with its full block size.
func (e *engine) nestedAcross(b *Box, w, h, before unit) *Fragment {
	each, n, step := columnWidth(b, h)
	strip := &Fragment{Box: b}
	_, total := e.stackAcross(strip, w, each)
	f := &Fragment{Box: b, Size: pt(0, h)}
	rl := b.Style.VerticalRL
	room := w - max(0, before)%w
	for at, i := unit(0), 0; at < total && i < mostColumns; i++ {
		start := at
		if rl {
			start = w - at - room
		}
		piece := *strip
		piece.Size = pt(room, each)
		piece.sliceAcross(start, rl)
		for _, kid := range piece.Children {
			x, y := f.Size.X, unit(i%n)*step
			if rl {
				x = -x - room
			}
			if startsBottom(b.Style) {
				y = h - each - y
			}
			kid.Pos = kid.Pos.Add(pt(x, y))
			f.Children = append(f.Children, kid)
		}
		at += room
		if i%n == n-1 || at >= total {
			f.Size.X += room
			room = w
		}
	}
	if rl {
		for _, kid := range f.Children {
			kid.Pos.X += f.Size.X
		}
	}
	return f
}
