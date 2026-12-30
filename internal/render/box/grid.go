package box

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/gridtrack"
)

// cell is a grid item and the tracks it covers. A negative line is one that
// auto-placement has still to choose.
type cell struct {
	box *Box
	gridtrack.Cell
	in   input
	frag *Fragment
}

// scale is where the tracks of a grid are along one axis, from the start of
// its content box. It keeps the empty tracks that were dropped, for the
// numbers of the lines.
type scale struct {
	vertical   bool                // tracks are in logical coordinates of a vertical grid
	names      [][]string          // of the explicit lines
	lines      [][]string          // the names without those from areas
	own        [][]string          // the names a subgrid adds to the lines it is given
	areas      []map[string][2]int // its own, then those of each grid around a subgrid
	before     int                 // tracks added before the explicit ones
	empty      bool                // nothing is placed in the grid
	kept       []int               // where each track is among those kept
	from, size []unit
	// lead is the items that give a grid-lanes container its first and last
	// baselines.
	lead [2]*Fragment
}

// text is the tracks as a script reads them, each with its size in pixels
// between the names of the explicit lines.
func (s *scale) text() string {
	// The sizes of a subgrid's tracks are read from the grid around it.
	if s != nil && s.own != nil {
		out := "subgrid"
		for _, names := range s.own {
			out += " [" + strings.Join(names, " ") + "]"
		}
		return out
	}
	// An empty grid without a template has no tracks.
	if s == nil || len(s.kept) < 2 || s.empty && len(s.lines) < 2 {
		return "none"
	}
	var out []string
	for i := range s.kept {
		if at := i - s.before; at >= 0 && at < len(s.lines) && len(s.lines[at]) > 0 {
			out = append(out, "["+strings.Join(s.lines[at], " ")+"]")
		}
		if i == len(s.kept)-1 {
			break
		}
		size := unit(0)
		if k := s.kept[i]; s.kept[i+1] > k && k < len(s.size) {
			size = s.size[k]
		}
		out = append(out, strconv.FormatFloat(math.Round(float64(size)/64*100)/100, 'f', -1, 64)+"px")
	}
	return strings.Join(out, " ")
}

// between returns the edges of a positioned box's containing block, which are
// those of the lines it names. An axis it leaves automatic keeps the edges
// given.
func (s scale) between(r styles.GridRange, lo, hi, origin unit) (unit, unit) {
	start, end, hasStart, hasEnd := r.Lines(s.names)
	start, end = start+s.before, end+s.before
	// A line that isn't in the grid is automatic too.
	hasStart = hasStart && start >= 1 && start <= len(s.kept)
	hasEnd = hasEnd && end >= 1 && end <= len(s.kept)
	edge := func(n int, far bool) unit {
		i, last := s.kept[n-1], len(s.from)-1
		switch {
		case last < 0:
			return origin
		case i > last || far && i > 0:
			i = min(i, last+1) - 1
			return origin + s.from[i] + s.size[i]
		}
		return origin + s.from[i]
	}
	if hasStart {
		lo = edge(start, false)
	}
	if hasEnd {
		hi = max(lo, edge(end, true))
	}
	return lo, hi
}

// area returns the containing block of a positioned box in a grid, given the
// padding box.
func (f *Fragment) area(b *Box, padding rect) rect {
	if f.Columns == nil {
		return padding
	}
	c := b.Style
	if f.Columns.vertical {
		axis := func(s *scale, lines styles.GridRange, min, max, size unit, start, end int, reverse bool) (unit, unit) {
			if reverse {
				lo, hi := s.between(lines, size-max, size-min, f.Border[end]+f.Pad[end])
				return size - hi, size - lo
			}
			return s.between(lines, min, max, f.Border[start]+f.Pad[start])
		}
		padding.Min.X, padding.Max.X = axis(f.Rows, c.GridRow, padding.Min.X, padding.Max.X, f.Size.X, 3, 1, f.Box.Style.VerticalRL)
		padding.Min.Y, padding.Max.Y = axis(f.Columns, c.GridColumn, padding.Min.Y, padding.Max.Y, f.Size.Y, 0, 2, startsBottom(f.Box.Style))
		return padding
	}
	columns, lo, hi, origin := *f.Columns, padding.Min.X, padding.Max.X, f.Border[3]+f.Pad[3]
	rtl := f.Box.Style.RTL
	if rtl {
		// Seen in a mirror, the columns start from the left.
		columns.from = slices.Clone(columns.from)
		for i, left := range columns.from {
			columns.from[i] = f.inside().X - left - columns.size[i]
		}
		lo, hi, origin = f.Size.X-hi, f.Size.X-lo, f.Border[1]+f.Pad[1]
	}
	if lo, hi = columns.between(c.GridColumn, lo, hi, origin); rtl {
		lo, hi = f.Size.X-hi, f.Size.X-lo
	}
	padding.Min.X, padding.Max.X = lo, hi
	padding.Min.Y, padding.Max.Y = f.Rows.between(c.GridRow, padding.Min.Y, padding.Max.Y, f.Border[0]+f.Pad[0])
	return padding
}

// limits are the least and the most that a size can be when it isn't known.
type limits struct{ least, most unit }

// arrangeGrid gives every item its cells and returns the tracks they need. A
// size that isn't known is -1.
func arrangeGrid(b *Box, w, h unit, wide, tall limits) (cols, rows []styles.Track, cells []cell, across, down scale) {
	c := b.Style
	cols, rows = b.template(0, c.Columns, w, wide), b.template(1, c.Rows, h, tall)
	explicitCols, explicitRows := len(cols), len(rows)
	for _, a := range c.Areas {
		if b.sub[0] == nil {
			cols = gridtrack.Extend(cols, c.AutoColumns, explicitCols, a.X+a.Cols)
		}
		if b.sub[1] == nil {
			rows = gridtrack.Extend(rows, c.AutoRows, explicitRows, a.Y+a.Rows)
		}
	}
	across, down = b.named(0, cols), b.named(1, rows)
	placed := make([][2]bool, len(b.Children))
	for n, k := range b.Children {
		i := cell{box: k}
		i.X, i.Cols, placed[n][0] = b.seat(k, 0, across.names)
		i.Y, i.Rows, placed[n][1] = b.seat(k, 1, down.names)
		across.before, down.before = max(across.before, -i.X), max(down.before, -i.Y)
		cells = append(cells, i)
	}
	cols, rows = gridtrack.Precede(cols, c.AutoColumns, across.before), gridtrack.Precede(rows, c.AutoRows, down.before)
	explicitCols, explicitRows = explicitCols+across.before, explicitRows+down.before
	for n := range cells {
		i := &cells[n]
		i.X, i.Y = i.X+across.before, i.Y+down.before
		if !placed[n][0] {
			i.X = -1
		}
		if !placed[n][1] {
			i.Y = -1
		}
		cols = gridtrack.Extend(cols, c.AutoColumns, explicitCols, max(0, i.X)+i.Cols)
		rows = gridtrack.Extend(rows, c.AutoRows, explicitRows, max(0, i.Y)+i.Rows)
	}
	if c.ColumnFlow {
		// Fill down the columns by placing on swapped axes.
		swap(cells)
		place(cells, len(rows), c.Dense)
		swap(cells)
	} else {
		if len(cells) > 0 {
			cols = gridtrack.Extend(cols, c.AutoColumns, explicitCols, 1)
		}
		place(cells, len(cols), c.Dense)
	}
	for n := range cells {
		i := &cells[n]
		// A subgrid has no more tracks to put them in.
		if b.sub[0] != nil {
			i.X = min(i.X, len(cols)-i.Cols)
		}
		if b.sub[1] != nil {
			i.Y = min(i.Y, len(rows)-i.Rows)
		}
		cols = gridtrack.Extend(cols, c.AutoColumns, explicitCols, i.X+i.Cols)
		rows = gridtrack.Extend(rows, c.AutoRows, explicitRows, i.Y+i.Rows)
	}
	across.empty, down.empty = len(cells) == 0, len(cells) == 0
	usedCols, usedRows := make([]bool, len(cols)), make([]bool, len(rows))
	for _, i := range cells {
		for x := range i.Cols {
			usedCols[i.X+x] = true
		}
		for y := range i.Rows {
			usedRows[i.Y+y] = true
		}
	}
	cols, across.kept = gridtrack.Collapse(cols, usedCols)
	rows, down.kept = gridtrack.Collapse(rows, usedRows)
	for i := range cells {
		cells[i].X, cells[i].Y = across.kept[cells[i].X], down.kept[cells[i].Y]
	}
	return cols, rows, cells, across, down
}

func place(cells []cell, columns int, dense bool) {
	gridtrack.Place(func(yield func(*gridtrack.Cell) bool) {
		for i := range cells {
			if !yield(&cells[i].Cell) {
				return
			}
		}
	}, columns, dense)
}

func swap(cells []cell) {
	for i := range cells {
		c := &cells[i]
		c.X, c.Y, c.Cols, c.Rows = c.Y, c.X, c.Rows, c.Cols
	}
}

// follow reports whether any track, or the gap, is part of the grid's size.
func follow(tracks []styles.Track, gap styles.Length) bool {
	return gap.DependsOnBase() || slices.ContainsFunc(tracks, func(t styles.Track) bool {
		return t.Fixed.DependsOnBase() || t.Min.DependsOnBase() || t.Fit.DependsOnBase()
	})
}

// tied reports whether the width of a grid item follows from the height of
// its rows: it or something in it is a picture, or has a ratio, with a height
// that is a share of them.
func (e *engine) tied(b *Box, mode string, item bool) bool {
	k := b.Style
	if item && b.verticalText() && automatic(k.Height) {
		return true
	}
	if item && !relies(k.Height) && !b.fillsRow(mode) || !item && !relies(k.Height) {
		return false
	}
	if b.Replaced || b.ratio() > 0 || b.verticalText() {
		return true
	}
	if b.sub[1] != nil {
		return slices.ContainsFunc(b.Children, func(kid *Box) bool {
			return !kid.Out && e.tied(kid, itemAlignment(kid, k.AlignItems), true)
		})
	}
	for _, kid := range b.Children {
		if !kid.Out && e.tied(kid, "", false) {
			return true
		}
	}
	return false
}

// fixedRows notes the height of the rows each item is in, where every one of
// them has a size of its own, so that a width which follows from the height
// is known while the columns are sized.
func (e *engine) fixedRows(cells []cell, rows []styles.Track, gap unit) {
	if e.areas == nil {
		e.areas = map[*Box]unit{}
	}
	if len(cells) > 0 && e.again == cells[0].box.Parent {
		return // the heights of its rows are known from the first time
	}
	for _, i := range cells {
		h := -gap
		var from, size []unit
		for _, t := range rows[i.Y : i.Y+i.Rows] {
			if !definite(t.Fixed) || t.Min.Set || gridtrack.ContentMinimum(t) {
				h = -1
				break
			}
			from, size = append(from, h+gap), append(size, gridtrack.Length(t.Fixed, 0, len(rows)))
			h += gap + size[len(size)-1]
		}
		delete(e.areas, i.box)
		delete(e.passed, i.box)
		if len(size) == i.Rows {
			e.inRows(i.box, from, size)
		}
	}
}

// inRows notes the rows that an item is in, and those it gives its own items if
// it is a subgrid.
func (e *engine) inRows(b *Box, from, size []unit) {
	last := len(from) - 1
	e.areas[b] = max(0, from[last]+size[last]-from[0])
	if b.sub[1] != nil {
		if e.passed == nil {
			e.passed = map[*Box]*handed{}
		}
		e.passed[b] = b.hand(1, from, size, nil, nil, used(b, 0))
	}
}

func (e *engine) columnClaims(cells []cell) []gridtrack.Claim {
	out := make([]gridtrack.Claim, 0, len(cells))
	for _, i := range cells {
		for _, c := range e.columnAsks(i.box, i.Cols, true) {
			c.At += i.X
			if parent := i.box.Parent; parent != nil && parent.Format == Grid && i.box.sub[0] == nil {
				mode := justified(i.box, parent.Style.JustifyItems)
				if parent.Style.Sideways {
					mode = itemAlignment(i.box, parent.Style.AlignItems)
				}
				e.gridWidthBaseline(&c, i.box, parent.Style, mode, e.around(i.box))
			}
			out = append(out, c)
		}
	}
	gridtrack.ShareBaselines(out)
	return out
}

// When baseline alignment pushes an item away from a track edge, that
// distance contributes to the intrinsic track size as well as its position.
func (e *engine) gridWidthBaseline(a *gridtrack.Claim, k *Box, c *styles.Computed, mode string, height unit) {
	last := mode == "last baseline"
	s := k.Style
	if (!last && mode != "baseline") || s.Margin[1].Auto || s.Margin[3].Auto || relies(s.Width) {
		return
	}
	reverse := startsRight(c)
	right := reverse
	if s.Sideways {
		right = s.VerticalRL
	}
	far := right != last
	a.Side = 1
	if far != reverse {
		a.Side = 2
	}
	u := used(k, 0)
	a.Baseline = u.margin[3]
	// Only a synthesized baseline measured from the opposite edge
	// depends on the item's inline size.
	if c.Sideways && c.VerticalRL && !centralBaseline(c) && !s.Sideways && !last && k.Format == Lines && automatic(s.Width) {
		a.Max = a.Word
	}
	if k.verticalText() || s.Sideways && s.ClipX && k.Format == Flow && len(k.Children) > 0 {
		in := space(max(0, a.Max))
		in.forceW = max(0, a.Max-u.margin[1]-u.margin[3])
		in.height = height
		if height >= 0 && automatic(s.Height) {
			in.forceH = k.stretchedHeight(height, u)
		}
		f := e.layout(k, in)
		a.Baseline += f.columnBaseline(last)
	} else if c.Sideways && centralBaseline(c) {
		a.Baseline += (a.Max - u.margin[1] - u.margin[3]) / 2
	}
	if reverse {
		a.Baseline = a.Max - a.Baseline
	}
}

func (e *engine) columnClaim(b *Box) gridtrack.Claim {
	lo, hi := e.outer(b)
	word := lo
	// A clipped item, or one with its own minimum, can be narrower than its
	// content.
	across, _ := b.shrinks()
	if k := b.Style; !definite(k.Width) && (across || !automatic(k.MinWidth)) {
		u := used(b, 0)
		least, _ := e.widths(b, u, 0)
		lo = max(least, u.inner(1, 3)) + u.margin[1] + u.margin[3]
	}
	u := used(b, 0)
	return gridtrack.Claim{Min: lo, Max: hi, Word: word, Edge: u.inner(1, 3) + u.margin[1] + u.margin[3], Firm: definite(b.Style.Width) || hugged(b.Style.Width) || !automatic(b.Style.MinWidth)}
}

// justified returns how an item is aligned across its container.
func justified(k *Box, items string) string {
	if k.sub[0] != nil {
		return "stretch" // a subgrid always fills its columns
	}
	if s := k.Style.JustifySelf; s != "" {
		items = strings.TrimPrefix(s, "unsafe ")
	}
	return k.selfSide(items)
}

// selfSide returns an alignment across a container with self-start and self-end
// as the side that the box's own text starts or ends on.
func (b *Box) selfSide(mode string) string {
	return alignment.Self(mode, startsRight(b.Style) != (b.Parent != nil && b.Parent.Style.RTL))
}

// inColumn returns the input to lay out an item in columns of a width.
func (e *engine) inColumn(b *Box, w unit, mode string) input {
	k, in := b.Style, space(w)
	if b.sub[0] != nil {
		u := used(b, w)
		in.forceW = max(0, w-u.margin[1]-u.margin[3])
		return in
	}
	in.shrink = !alignment.Stretched(mode) || k.Margin[1].Auto || k.Margin[3].Auto
	if in.shrink || !automatic(k.Width) {
		return in
	}
	// Unlike an image, a control or a table fills its column. So does a
	// picture, or a box with a ratio, that is told to.
	if b.hugs() || b.Format == Table || mode == "stretch" && (b.Replaced || b.ratio() > 0) {
		in.forceW = e.filled(b, w)
	}
	return in
}

// stretchedHeight returns the border-box height of an item that fills an
// area, within its own limits.
func (b *Box) stretchedHeight(area unit, u edges) unit {
	inside := u.inner(0, 2)
	h := max(0, area-u.margin[0]-u.margin[2]-inside)
	if b.sub[1] != nil {
		return h + inside
	}
	return max(b.minHeight(area, u), min(h, b.contentHeight(b.Style.MaxHeight, area, u, endless))) + inside
}

// fillsRow reports whether an item takes the height of its row. A box with a
// ratio keeps to it unless told to stretch.
func (b *Box) fillsRow(mode string) bool {
	k := b.Style
	return b.sub[1] != nil || alignment.Stretched(mode) && (mode == "stretch" || b.ratio() == 0 && !b.Replaced) && automatic(k.Height) && !k.Margin[0].Auto && !k.Margin[2].Auto
}

func (e *engine) orthogonalRows(c *styles.Computed, cells []cell, rows []styles.Track, h, down unit) {
	// Vertical lines wrap in the space between the first and last
	// row edge, including any distributed space between the tracks.
	if (h >= 0 || slices.ContainsFunc(rows, func(t styles.Track) bool { return t.Fit.Set || t.MinContent })) && slices.ContainsFunc(cells, func(i cell) bool { return i.box.verticalText() || i.box.sub[0] != nil }) {
		var claims []gridtrack.Claim
		for _, i := range cells {
			if i.box.verticalText() {
				u := used(i.box, 0)
				edge := u.inner(0, 2) + u.margin[0] + u.margin[2]
				lo := e.fitHeight(i.box, 0, h, u, 0) + edge
				hi := e.fitHeight(i.box, unbounded, h, u, 0) + edge
				claims = append(claims, gridtrack.Claim{At: i.Y, Span: i.Rows, Min: lo, Word: lo, Max: hi, Edge: edge})
			}
		}
		low, high := gridtrack.Bounds(rows, claims, h, down)
		avail := h
		if avail < 0 {
			avail = alignment.Extent(high, down)
		}
		sizes := gridtrack.Fit(rows, low, high, avail, down, alignment.Stretched(c.AlignContent))
		tops := alignment.Starts(sizes, avail, down, c.AlignContent)
		for _, i := range cells {
			if i.box.verticalText() || i.box.sub[0] != nil {
				e.inRows(i.box, tops[i.Y:i.Y+i.Rows], sizes[i.Y:i.Y+i.Rows])
				delete(e.known, i.box)
				delete(e.sizes, i.box)
			}
		}
	}
}

func (e *engine) gridContent(b *Box) (lo, hi unit) {
	if b.Style.Sideways {
		h := b.contentHeight(b.Style.Height, -1, used(b, 0), -1)
		if rows, _, _ := e.verticalTracks(b, nil, -1, h); len(rows) > 0 {
			width := alignment.Extent(rows, min(b.gap(1, 0), gridtrack.Limit(len(rows))))
			return width, width
		}
	}
	c := b.Style
	if c.Lanes.On {
		return e.lanesContent(b)
	}
	u := used(b, 0)
	inside, wide := u.inner(1, 3), limits{0, endless}
	// A percentage is of the width its container is set to have.
	base := b.setAround()
	if definite(c.MinWidth) || base >= 0 && set(c.MinWidth) {
		wide.least = max(0, borderWidth(c.MinWidth, base, inside, c.BorderBox)-inside)
	}
	if definite(c.MaxWidth) || base >= 0 && set(c.MaxWidth) {
		wide.most = max(0, borderWidth(c.MaxWidth, base, inside, c.BorderBox)-inside)
	}
	// A height that is known says how many rows an automatic repetition makes.
	around, tall := e.around(b), limits{0, endless}
	h := e.given(b)
	if tall.least = b.minHeight(around, u); h >= 0 {
		h = max(tall.least, min(h, b.contentHeight(c.MaxHeight, around, u, endless)))
	} else {
		tall.most = b.contentHeight(c.MaxHeight, around, u, endless)
	}
	// A ratio makes the limits on the height limits on the width.
	if b.ratio() > 0 && automatic(c.Width) {
		if wide.least = max(wide.least, b.widthFor(tall.least, inside, u.inner(0, 2))); tall.most < endless {
			wide.most = min(wide.most, b.widthFor(tall.most, inside, u.inner(0, 2)))
		}
	}
	cols, rows, cells, _, _ := e.arrange(b, -1, h, wide, tall)
	gap := min(b.physicalGap(0, 0), gridtrack.Limit(len(cols)))
	if !c.RowGap.DependsOnBase() {
		down := min(b.physicalGap(1, 0), gridtrack.Limit(len(rows)))
		e.fixedRows(cells, rows, down)
		e.orthogonalRows(c, cells, rows, h, down)
	}
	low, high := gridtrack.Measure(cols, e.columnClaims(cells), -1, gap, true)
	lo = gap * unit(max(0, len(cols)-1))
	hi = lo
	for i := range low {
		lo, hi = lo+low[i], hi+high[i]
	}
	return lo, hi
}

// setAround returns the content width that the style of a box's container
// gives it, or -1.
func (b *Box) setAround() unit {
	p := b.Parent
	for p != nil && p.Node == nil {
		p = p.Parent
	}
	if p == nil || !definite(p.Style.Width) {
		return -1
	}
	w := resolve(p.Style.Width, 0)
	if p.Style.BorderBox {
		w = max(0, w-used(p, 0).inner(1, 3))
	}
	return w
}

// grid sizes the columns, lays the items out in them to find the height of
// the rows, then aligns each item in its area.
func (e *engine) grid(f *Fragment, w, h unit) unit {
	if rows, cols, cells := e.verticalTracks(f.Box, f, w, h); len(rows) > 0 && len(cols) > 0 {
		return e.verticalGrid(f, w, h, rows, cols, cells)
	}
	b := f.Box
	c := b.Style
	if c.Lanes.On {
		return e.lanes(f, w, h)
	}
	cols, rows, cells, across, below := e.arrange(b, w, h, limits{0, endless}, limits{f.least, f.most})
	if c.Sideways {
		physical := *c
		physical.RTL = c.VerticalRL
		physical.Justify, physical.AlignContent = c.AlignContent, c.Justify
		physical.JustifyItems, physical.AlignItems = c.AlignItems, c.JustifyItems
		physical.ColumnGap, physical.RowGap = c.RowGap, c.ColumnGap
		c = &physical
	}
	gap := min(b.physicalGap(0, w), gridtrack.Limit(len(cols)))
	down := min(b.physicalGap(1, h), gridtrack.Limit(len(rows)))
	if !c.RowGap.DependsOnBase() {
		e.fixedRows(cells, rows, down)
	}
	var lefts, widths []unit
	if t := f.given(0); t != nil {
		lefts, widths = t.from, t.size
	} else {
		// With a known grid width, fixed tracks and fractions with fixed
		// minima are sized entirely by the available space. Intrinsic grid
		// sizing still needs the claims, even for minmax(0, 1fr).
		var columns []gridtrack.Claim
		for _, track := range cols {
			if track.Fixed.Set && !gridtrack.ContentMinimum(track) || track.Min.Set && track.Flex {
				continue
			}
			columns = e.columnClaims(cells)
			break
		}
		lo, hi := gridtrack.Bounds(cols, columns, w, gap)
		widths = gridtrack.Fit(cols, lo, hi, w, gap, alignment.Stretched(c.Justify))
		content := c.Justify
		if c.RTL {
			content = alignment.Mirror(content)
		}
		lefts = alignment.Starts(widths, w, gap, content)
	}
	// The columns are counted from the right of a right-to-left grid.
	from := lefts
	if c.RTL {
		lefts = make([]unit, len(from))
		for i := range from {
			lefts[i] = w - from[i] - widths[i]
		}
	}
	// span returns the left edge and width of the columns an item is in.
	span := func(i *cell) (unit, unit) {
		first, last := i.X, i.X+i.Cols-1
		if c.RTL {
			first, last = last, first
		}
		left, wide := lefts[first], lefts[last]+widths[last]-lefts[first]
		if wide < 0 && c.RTL {
			left += wide
		}
		return left, max(0, wide)
	}
	across.from, across.size = lefts, widths

	// Rows of a fixed height, and those of a subgrid, are known before the
	// items are laid out.
	given := f.given(1)
	known, _ := gridtrack.Bounds(rows, nil, h, down)
	claims := make([]gridtrack.Claim, 0, len(cells))
	mode := func(k *Box) string {
		if c.Sideways && k.sub[1] == nil {
			_, m := verticalAlignment(k.Style, b.Style)
			return m
		}
		return itemAlignment(k, c.AlignItems)
	}
	acrossMode := func(k *Box) string {
		if c.Sideways && k.sub[0] == nil {
			m, _ := verticalAlignment(k.Style, b.Style)
			return m
		}
		return justified(k, c.JustifyItems)
	}
	// An item whose height is a share of rows sized by their content can't be
	// on a baseline too, as each would follow from the other.
	placing := func(i *cell) string {
		m := mode(i.box)
		if i.in.height < 0 && relies(i.box.Style.Height) && (i.box.Style.Sideways || i.box.Format != Lines || len(i.box.Children) == 0 || !rows[i.Y].Min.Set) {
			switch m {
			case "baseline":
				return "start"
			case "last baseline":
				return "end"
			}
		}
		return m
	}
	for n := range cells {
		i := &cells[n]
		_, wide := span(i)
		i.in = e.inColumn(i.box, wide, acrossMode(i.box))
		if i.box.sub[0] != nil {
			i.in.sub = &subgrid{axis: [2]*handed{i.box.hand(0, from[i.X:i.X+i.Cols], widths[i.X:i.X+i.Cols], nil, nil, used(i.box, i.in.avail))}}
		}
		if given != nil {
			last := i.Y + i.Rows - 1
			i.in.height = max(0, given.from[last]+given.size[last]-given.from[i.Y])
			if i.box.sub[1] == nil {
				i.frag = e.layout(i.box, i.in)
			}
			continue
		}
		height := down * unit(i.Rows-1)
		for y := i.Y; y < i.Y+i.Rows; y++ {
			if t := rows[y]; !t.Fixed.Set || t.Min.Set || gridtrack.ContentMinimum(t) || t.Fixed.DependsOnBase() && h < 0 {
				height = -1
				break
			}
			height += known[y]
		}
		i.in.height = height
		if i.box.verticalText() && automatic(i.box.Style.Height) && !i.box.fillsRow(placing(i)) {
			// A synthesized baseline depends on the final inline size. Use
			// the unbreakable extent for the initial baseline contribution.
			if height >= 0 || placing(i) == "baseline" && !i.box.Style.Margin[0].Auto && !i.box.Style.Margin[2].Auto {
				u := used(i.box, wide)
				i.in.forceH = e.fitHeight(i.box, max(0, height), height, u, wide) + u.inner(0, 2)
			}
		}
		i.frag = e.layout(i.box, i.in)
		for _, a := range rowAsks(i.frag, i.Rows, true, placing(i), i.in.avail) {
			a.At += i.Y
			if (h >= 0 || rows[a.At].Fit.Set || rows[a.At].MinContent) && i.box.verticalText() && automatic(i.box.Style.Height) {
				u := used(i.box, i.in.avail)
				a.Min = min(a.Min, e.fitHeight(i.box, 0, h, u, i.in.avail)+a.Edge)
				a.Word = a.Min
			}
			// In a known height or a row sized by its fraction, one that scrolls
			// or has its own minimum can be shorter than its content.
			flex := slices.ContainsFunc(rows[a.At:a.At+a.Span], func(t styles.Track) bool {
				return t.Flex || t.Fixed.Set && !t.Fixed.DependsOnBase()
			})
			if k := i.box.Style; (h >= 0 || flex) && i.box.sub[1] == nil && !i.box.Replaced && !i.box.Control && (automatic(k.Height) || k.Height.DependsOnBase()) && (k.ScrollsY() || !automatic(k.MinHeight)) {
				a.Min = min(a.Min, i.frag.least+used(i.box, i.in.avail).inner(0, 2)+i.frag.Margin[0]+i.frag.Margin[2])
			}
			claims = append(claims, a)
		}
	}
	if given == nil && b.sub[1] != nil {
		f.sub.asks = claims
		return 0
	}
	// Items on a shared baseline push each other down their row, or up it.
	firsts, lasts := make([]alignment.Baseline, len(rows)), make([]alignment.Baseline, len(rows))
	if given != nil {
		firsts, lasts = given.firsts, given.lasts
	}
	for _, a := range claims {
		a.Join(firsts, lasts)
	}
	for n, a := range claims {
		s := firsts
		if a.Side == 2 {
			s = lasts
		}
		claims[n] = a.Push(s[a.BaselineTrack()])
	}
	lo, heights := gridtrack.Bounds(rows, claims, h, down)
	total := down * unit(max(0, len(rows)-1))
	for _, v := range heights {
		total += v
	}
	avail := h
	if h < 0 {
		avail = total
		avail = max(f.least, min(avail, f.most))
	}
	bottom := unit(-1)
	if h < 0 && follow(rows, c.RowGap) {
		// Percentages are of the height that the content gave.
		down = gridtrack.Length(c.RowGap, avail, len(rows))
		lo, heights = gridtrack.Bounds(rows, claims, avail, down)
		total = -1
		bottom = avail // rows that come out taller go past the end of it
	}
	// Fractions that add up to less than one leave part of the height the
	// content gave unused.
	if part, flex := 0., false; h < 0 && bottom < 0 {
		for _, t := range rows {
			part, flex = part+t.Fraction, flex || t.Flex
		}
		if flex && part < 1 {
			total, bottom = -1, avail
		}
	}
	if avail != total || h >= 0 {
		heights = gridtrack.Fit(rows, lo, heights, avail, down, alignment.Stretched(c.AlignContent))
	}
	tops := alignment.Starts(heights, avail, down, c.AlignContent)
	if given != nil {
		tops, heights = given.from, given.size
	}
	// Columns are sized once more where the height of its rows changes how
	// wide an item is.
	if e.again != b && f.given(0) == nil && given == nil {
		var tied []*Box
		for _, i := range cells {
			if old, ok := e.areas[i.box]; (!ok || i.box.verticalText() && old != tops[i.Y+i.Rows-1]+heights[i.Y+i.Rows-1]-tops[i.Y]) && i.box.Parent == b && e.tied(i.box, mode(i.box), true) {
				e.inRows(i.box, tops[i.Y:i.Y+i.Rows], heights[i.Y:i.Y+i.Rows])
				if i.box.verticalText() {
					delete(e.known, i.box)
				}
				e.forget(i.box)
				delete(e.sizes, i.box)
				tied = append(tied, i.box)
			}
		}
		if len(tied) > 0 {
			lo, hi := gridtrack.Bounds(cols, e.columnClaims(cells), w, gap)
			bottom, changed := unit(0), !slices.Equal(gridtrack.Fit(cols, lo, hi, w, gap, alignment.Stretched(c.Justify)), widths)
			if changed {
				was := e.again
				e.again = b
				bottom = e.grid(f, w, h)
				e.again = was
			}
			for _, k := range tied {
				delete(e.areas, k)
				delete(e.passed, k)
				e.forget(k)
				delete(e.sizes, k)
			}
			if changed {
				return bottom
			}
		}
	}
	below.from, below.size = tops, heights
	f.Columns, f.Rows = &across, &below

	for n := range cells {
		i := &cells[n]
		k := i.box.Style
		last := i.Y + i.Rows - 1
		area := max(0, tops[last]+heights[last]-tops[i.Y])
		mode := placing(i)
		stretch := i.box.fillsRow(mode)
		again := i.in
		if i.box.sub[1] != nil {
			sub := &subgrid{axis: [2]*handed{1: i.box.hand(1, tops[i.Y:last+1], heights[i.Y:last+1], firsts[i.Y:last+1], lasts[i.Y:last+1], used(i.box, i.in.avail))}}
			if again.sub != nil {
				sub.axis[0] = again.sub.axis[0]
			}
			again.sub = sub
		}
		if !stretch && i.box.verticalText() && automatic(k.Height) {
			u := used(i.box, i.in.avail)
			again.forceH = e.fitHeight(i.box, area, area, u, i.in.avail) + u.inner(0, 2)
		}
		if again.height = area; stretch {
			again.forceH = i.box.stretchedHeight(area, used(i.box, i.in.avail))
		}
		if again.sub != i.in.sub || again.forceH >= 0 && (again.forceH != i.frag.Size.Y || i.box.follows()) || (relies(k.Height) || relies(k.MinHeight) || relies(k.MaxHeight)) && i.in.height != area {
			e.Relayouts++
			i.frag = e.layout(i.box, again)
		}
		// Synthesized baselines depend on the fitted inline size. Finish
		// each group before positioning any of its members.
		if given == nil && i.in.height < 0 && mode == "baseline" && i.box.verticalText() {
			if base, ok := onBaseline(i.frag, mode); ok {
				firsts[i.Y].Join(base, i.frag.Size.Y+i.frag.Margin[0]+i.frag.Margin[2])
			}
		}
	}
	for n := range cells {
		i := &cells[n]
		k := i.box.Style
		last := i.Y + i.Rows - 1
		area := max(0, tops[last]+heights[last]-tops[i.Y])
		mode := placing(i)
		m := i.frag.Margin
		left, _ := span(i)
		at := pt(left+m[3], tops[i.Y]+m[0])
		if spare := i.in.avail - i.frag.Size.X - m[1] - m[3]; c.RTL && !k.Margin[3].Auto {
			at.X += spare - crossOffset(i.box, alignment.Mirror(acrossMode(i.box)), spare, 1, 3)
		} else if !k.Margin[3].Auto {
			at.X += crossOffset(i.box, acrossMode(i.box), spare, 3, 1)
		}
		spare := area - i.frag.Size.Y - m[0] - m[2]
		if base, ok := onBaseline(i.frag, mode); !ok {
			if startsBottom(b.Style) {
				at.Y += crossOffset(i.box, mode, spare, 2, 0)
			} else {
				at.Y += crossOffset(i.box, mode, spare, 0, 2)
			}
		} else if mode == "baseline" {
			at.Y += firsts[i.Y].Rise - base
		} else {
			at.Y += spare - (lasts[last].Drop - (m[0] + i.frag.Size.Y + m[2] - base))
		}
		if startsBottom(b.Style) {
			at.Y = avail - at.Y - i.frag.Size.Y + m[0] - m[2]
		}
		i.frag.line, i.frag.col, i.frag.end = i.Y, i.X, last
		i.frag.Pos = at
		f.Children = append(f.Children, i.frag)
	}
	gridInlineBaselines(f, c, cells, lefts, widths, false, w, cols)
	if bottom >= 0 {
		return bottom
	}
	for y, v := range heights {
		bottom = max(bottom, tops[y]+v)
	}
	return max(0, bottom)
}

// verticalTracks places tracks in logical coordinates. Rows occupy
// physical width, columns physical height.
func (e *engine) verticalTracks(b *Box, f *Fragment, w, h unit) (rows, cols []unit, cells []cell) {
	if !b.Style.Sideways || b.Style.Lanes.On || b.sub[0] != nil || b.sub[1] != nil || slices.ContainsFunc(b.Children, func(k *Box) bool { return k.subgridded(0) || k.subgridded(1) }) {
		return nil, nil, nil
	}
	columns, lines, items, across, down := arrangeGrid(b, h, w, limits{0, endless}, limits{0, endless})
	fixed := func(tracks []styles.Track) []unit {
		sizes := make([]unit, len(tracks))
		for i, t := range tracks {
			if !definite(t.Fixed) || t.Min.Set || gridtrack.ContentMinimum(t) {
				return nil
			}
			sizes[i] = gridtrack.Length(t.Fixed, 0, len(tracks))
		}
		return sizes
	}
	rows, cols = fixed(lines), fixed(columns)
	measureCols := cols == nil
	// A vertical grid's rows take physical widths. When the container
	// has no definite block size, use the intrinsic track extents.
	if rows == nil || cols == nil {
		rg, cg := min(b.gap(1, w), gridtrack.Limit(len(lines))), min(b.gap(0, h), gridtrack.Limit(len(columns)))
		sizes := func(tracks []styles.Track, claims []gridtrack.Claim, avail, gap unit, mode string) []unit {
			lo, hi := gridtrack.Bounds(tracks, claims, avail, gap)
			if avail < 0 {
				return hi
			}
			return gridtrack.Fit(tracks, lo, hi, avail, gap, alignment.Stretched(mode))
		}
		if cols == nil && h >= 0 {
			// A definite maximum can settle the inline percentage base
			// before measuring row contributions.
			cols = sizes(columns, nil, h, cg, b.Style.Justify)
		}
		if rows == nil {
			claims := make([]gridtrack.Claim, 0, len(items))
			for _, i := range items {
				height := unit(-1)
				if len(cols) > 0 {
					height = alignment.Extent(cols[i.X:i.X+i.Cols], cg)
				} else if i.box.verticalText() {
					// Other columns may still be indefinite.
					if span := fixed(columns[i.X : i.X+i.Cols]); span != nil {
						height = alignment.Extent(span, cg)
					}
				}
				if height > 0 && i.box.verticalText() {
					if e.areas == nil {
						e.areas = make(map[*Box]unit)
					}
					e.areas[i.box] = height
					delete(e.known, i.box)
					delete(e.sizes, i.box)
				}
				a := e.columnClaim(i.box)
				a.At, a.Span = i.Y, i.Rows
				if height >= 0 {
					u := used(i.box, height)
					extra := u.inner(1, 3) + u.margin[1] + u.margin[3] - a.Edge
					a.Min += extra
					a.Max += extra
					a.Word += extra
					a.Edge += extra
				}
				e.gridWidthBaseline(&a, i.box, b.Style, itemAlignment(i.box, b.Style.AlignItems), height)
				claims = append(claims, a)
			}
			gridtrack.ShareBaselines(claims)
			rows = sizes(lines, claims, w, rg, b.Style.AlignContent)
		}
		if f != nil && measureCols {
			var claims []gridtrack.Claim
			for _, i := range items {
				width := alignment.Extent(rows[i.Y:i.Y+i.Rows], rg)
				in := e.inColumn(i.box, width, itemAlignment(i.box, b.Style.AlignItems))
				if i.box.Replaced && h >= 0 && len(cols) > 0 {
					in.height = alignment.Extent(cols[i.X:i.X+i.Cols], cg)
				}
				kid := e.layout(i.box, in)
				for _, a := range rowAsks(kid, i.Cols, true, justified(i.box, b.Style.JustifyItems), width) {
					a.At += i.X
					claims = append(claims, a)
				}
			}
			gridtrack.ShareBaselines(claims)
			if h < 0 && (b.Style.Height.Keyword == value.MinContent || b.Parent != nil && b.Parent.Style.Sideways && b.Parent.Style.Height.Keyword == value.MinContent && automatic(b.Style.Height)) {
				cols, _ = gridtrack.Bounds(columns, claims, h, cg)
			} else {
				cols = sizes(columns, claims, h, cg, b.Style.Justify)
			}
		}
	}
	if f != nil && len(rows) > 0 && len(cols) > 0 {
		across.vertical = true
		across.size, down.size = cols, rows
		f.Columns, f.Rows = &across, &down
	}
	return rows, cols, items
}

// Resolve self-start and self-end in the item's writing direction, then
// express the result in the grid's logical row and column directions.
func verticalAlignment(k, c *styles.Computed) (string, string) {
	align := alignment.Self(cmp.Or(k.AlignSelf, c.AlignItems), startsRight(k) != c.VerticalRL)
	justify := alignment.Self(cmp.Or(k.JustifySelf, c.JustifyItems), startsBottom(k) != startsBottom(c))
	if startsBottom(c) {
		justify = alignment.Mirror(justify)
	}
	return strings.TrimPrefix(align, "unsafe "), strings.TrimPrefix(justify, "unsafe ")
}

func (e *engine) verticalGrid(f *Fragment, w, h unit, rows, cols []unit, cells []cell) unit {
	b := f.Box
	c := b.Style
	rowGap, colGap := min(b.gap(1, w), gridtrack.Limit(len(rows))), min(b.gap(0, h), gridtrack.Limit(len(cols)))
	tall := alignment.Extent(cols, colGap)
	if h < 0 {
		h = tall
	}
	justifyContent := c.Justify
	if startsBottom(c) {
		justifyContent = alignment.Mirror(justifyContent)
	}
	xs, ys := alignment.Starts(rows, w, rowGap, c.AlignContent), alignment.Starts(cols, h, colGap, justifyContent)
	f.Columns.from, f.Rows.from = ys, xs
	groups := make([][]slot, len(rows))
	for index, cell := range cells {
		k := cell.box
		last, end := cell.Y+cell.Rows-1, cell.X+cell.Cols-1
		x, y := xs[cell.Y], ys[cell.X]
		width, height := xs[last]+rows[last]-x, ys[end]+cols[end]-y
		u := k.edgesAt(width, height)
		m := u.margin
		align, justify := verticalAlignment(k.Style, c)
		in := input{avail: width, height: height, forceW: -1, forceH: -1, shrink: true}
		if alignment.Stretched(align) && (align == "stretch" || !k.Replaced && k.ratio() == 0) && automatic(k.Style.Width) && !k.Style.Margin[1].Auto && !k.Style.Margin[3].Auto {
			lo, hi := e.widths(k, u, width)
			in.forceW = max(lo, min(hi, width-m[3]-m[1]))
		}
		if k.fillsRow(justify) {
			in.forceH = k.stretchedHeight(height, u)
		} else if k.verticalText() && automatic(k.Style.Height) {
			in.forceH = e.fitHeight(k, height, height, u, width) + u.inner(0, 2)
		}
		kid := e.layout(k, in)
		kid.Margin = m
		kid.line, kid.end, kid.col = cell.Y, last, cell.X
		cells[index].frag = kid
		left, right, top, bottom := 3, 1, 0, 2
		if c.VerticalRL {
			left, right = right, left
		}
		if startsBottom(c) {
			top, bottom = bottom, top
		}
		x += crossOffset(k, align, width-m[3]-m[1]-kid.Size.X, left, right)
		y += crossOffset(k, justify, height-m[0]-m[2]-kid.Size.Y, top, bottom)
		if c.VerticalRL {
			x = w - x - kid.Size.X - m[1] - m[3]
		}
		if startsBottom(c) {
			y = h - y - kid.Size.Y - m[0] - m[2]
		}
		kid.Pos = pt(x+m[3], y+m[0])
		if group, lastBase := columnGroup(k, c); group >= 0 {
			row := cell.Y
			if lastBase {
				row = last
			}
			groups[row] = append(groups[row], slot{box: k, frag: kid})
		}
		f.Children = append(f.Children, kid)
	}
	for i, group := range groups {
		left := xs[i]
		if c.VerticalRL {
			left = w - left - rows[i]
		}
		columnBaselines(group, left, rows[i], c)
	}
	gridInlineBaselines(f, c, cells, ys, cols, true, h, nil)
	return tall
}

type gridBaseline struct {
	line int
	far  bool
}

// A borrowed track can share a baseline with an item outside its
// subgrid. Keep the local group together until the outer grid is sized.
type sharedGridBaseline struct {
	at     unit
	items  []*Fragment
	nested []*sharedGridBaseline
}

func (g *sharedGridBaseline) move(delta unit) {
	if delta == 0 {
		return
	}
	g.at += delta
	for _, f := range g.items {
		f.Pos.X += delta
	}
	for _, child := range g.nested {
		child.move(delta)
	}
}

// Orthogonal items can share an inline-axis baseline. First and last
// baselines use opposite edges, including for items spanning several tracks.
func gridInlineBaselines(parent *Fragment, c *styles.Computed, cells []cell, from, size []unit, vertical bool, extent unit, tracks []styles.Track) {
	type member struct {
		f      *Fragment
		line   int
		far    bool
		offset unit
		nested *sharedGridBaseline
	}
	var members []member
	groups := make(map[gridBaseline]alignment.Baseline)
	for _, i := range cells {
		k, f := i.box.Style, i.frag
		mode := cmp.Or(k.JustifySelf, c.JustifyItems)
		if !vertical && c.Sideways {
			mode = cmp.Or(k.AlignSelf, c.JustifyItems)
		}
		if !vertical && i.box.sub[0] != nil {
			// A nested grid reports baseline positions relative to its
			// content box. Map them back to the tracks it borrowed.
			for key, child := range f.sub.baselines {
				if i.box.turned(0) {
					key.line = i.Cols - 1 - key.line
				}
				key.line += i.X
				at := f.Pos.X + f.Border[3] + f.Pad[3] + child.at
				members = append(members, member{line: key.line, far: key.far, offset: at, nested: child})
				x := at - from[key.line]
				g := groups[key]
				g.Join(x, size[key.line])
				groups[key] = g
			}
			continue
		}
		// A percentage inline size cannot participate in a baseline
		// group if that group also determines its percentage base.
		if !vertical && relies(k.Width) && slices.ContainsFunc(tracks[i.X:i.X+i.Cols], func(t styles.Track) bool { return !definite(t.Fixed) || gridtrack.ContentMinimum(t) }) {
			continue
		}
		last := mode == "last baseline"
		if !last && mode != "baseline" {
			continue
		}
		far := c.RTL != last
		var offset, total, before unit
		if vertical {
			base, ok := onBaseline(f, mode)
			if !ok {
				continue
			}
			if !k.Sideways {
				far = last
			}
			before = f.Margin[0]
			offset = base - before
			total = before + f.Size.Y + f.Margin[2]
		} else {
			if k.Margin[1].Auto || k.Margin[3].Auto {
				continue
			}
			if k.Sideways {
				far = k.VerticalRL != last
				if f.vertical || len(f.Children) > 0 || centralBaseline(c) {
					offset = f.columnBaseline(last)
				}
			}
			before = f.Margin[3]
			total = before + f.Size.X + f.Margin[1]
		}
		line := i.X
		if far != c.RTL {
			line += i.Cols - 1
		}
		key := gridBaseline{line, far}
		g := groups[key]
		g.Join(before+offset, total)
		groups[key] = g
		members = append(members, member{f: f, line: line, far: far, offset: offset})
	}
	if !vertical && parent.Box.sub[0] != nil && len(groups) > 0 {
		parent.sub.baselines = make(map[gridBaseline]*sharedGridBaseline, len(groups))
	}
	for _, m := range members {
		g := groups[gridBaseline{m.line, m.far}]
		at := from[m.line]
		if vertical && startsBottom(c) {
			at = extent - at - size[m.line]
		}
		if m.far {
			at += size[m.line] - g.Drop
		} else {
			at += g.Rise
		}
		if vertical {
			m.f.Pos.Y = at - m.offset
			continue
		}
		if m.nested != nil {
			m.nested.move(at - m.offset)
		} else {
			m.f.Pos.X = at - m.offset
		}
		if parent.sub != nil && parent.sub.baselines != nil {
			key := gridBaseline{m.line, m.far}
			g := parent.sub.baselines[key]
			if g == nil {
				g = &sharedGridBaseline{at: at}
				parent.sub.baselines[key] = g
			}
			if m.nested != nil {
				g.nested = append(g.nested, m.nested)
			} else {
				g.items = append(g.items, m.f)
			}
		}
	}
}
