package box

import (
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/table"

	"golang.org/x/net/html/atom"
)

// valign returns how a cell's content is placed in its height. The
// alignment of a row or group applies to its cells.
func valign(b *Box, row *Box) string {
	for _, k := range []*Box{b, row, row.Parent} {
		if k == nil || k.Part == "" {
			break
		}
		if k != b && (b.Node == nil || b.Node.DataAtom != atom.Td && b.Node.DataAtom != atom.Th) {
			break // only these inherit it
		}
		switch v := k.Style.Vertical; v {
		case "":
		case "top", "middle", "bottom":
			return v
		default:
			return "baseline"
		}
		if k.Node != nil {
			if v, _ := state.Attr(k.Node, "valign"); v != "" {
				return strings.ToLower(v)
			}
		}
	}
	if n := b.Node; n != nil && (n.DataAtom == atom.Td || n.DataAtom == atom.Th) {
		return "middle"
	}
	return "baseline"
}

func (b *Box) restrictedCell() bool {
	for p := b; p != nil; p = p.Parent {
		if definite(p.Style.Height) || p.Format == Table && p.Style.Height.DependsOnBase() {
			return true
		}
		if p.Format == Table {
			break
		}
	}
	return false
}

// leans reports whether anything directly inside a cell takes its height from it.
func (b *Box) leans() bool {
	// In a vertical cell the final row height is also the inline size
	// that auto-height blocks stretch to.
	if b.verticalStack() {
		return true
	}
	return slices.ContainsFunc(b.Children, func(k *Box) bool {
		return relies(k.Style.Height) || k.Node == nil && k.Format == Lines && k.leans()
	})
}

// drop gives a cell its row's height and moves its content down in it. The
// content may be shared with the cache, so the moved parts are copied.
func (e *engine) drop(f *Fragment, height, dy unit) {
	resized := height != f.Size.Y
	f.Size.Y = height
	if dy != 0 {
		kids := make([]*Fragment, len(f.Children))
		for i, k := range f.Children {
			moved := *k
			moved.Pos.Y += dy
			kids[i] = &moved
		}
		f.Children = kids
		f.Lines, f.Inlines, f.Pending = slices.Clone(f.Lines), slices.Clone(f.Inlines), slices.Clone(f.Pending)
		for i := range f.Pending {
			f.Pending[i].at.Y += dy
		}
		f.rules = slices.Clone(f.rules)
		for i := range f.rules {
			f.rules[i] = f.rules[i].Add(pt(0, dy))
		}
		for i := range f.Lines {
			f.Lines[i].Top += dy
		}
		for i := range f.Inlines {
			f.Inlines[i].Rect = f.Inlines[i].Rect.Add(pt(0, dy))
		}
	}
	if resized && holds(f.Box) {
		f.Children = slices.DeleteFunc(slices.Clone(f.Children), func(k *Fragment) bool { return k.Box.Out })
		e.position(f)
	}
}

// table lays out captions, then the cells in columns and rows. The rows and
// their groups get fragments of their own around the cells.
func (e *engine) table(f *Fragment, w, h unit) unit {
	if f.Box.verticalTable() {
		_, height := e.verticalTable(f.Box, f, w, h)
		f.tall = height
		return height
	}
	b := f.Box
	g := b.grid
	outside := f.Border[1] + f.Border[3] + f.Pad[1] + f.Pad[3]
	captions := func(bottom, place bool, y unit) unit {
		for _, k := range b.Children {
			if k.Part != TableCaption || k.Style.CaptionBottom != bottom {
				continue
			}
			u := used(k, w)
			kid := e.layout(k, input{avail: w + outside, height: -1, forceW: w + outside - u.margin[1] - u.margin[3], forceH: -1})
			kid.Pos = pt(u.margin[3]-f.Border[3]-f.Pad[3], y+u.margin[0])
			y += u.margin[0] + kid.Size.Y + u.margin[2]
			if place {
				f.Children = append(f.Children, kid)
			}
		}
		return y
	}
	// A caption is outside the table's border, which starts below it.
	f.Caption[0] = captions(false, true, -f.Border[0]-f.Pad[0]) + f.Border[0] + f.Pad[0]
	top := f.Caption[0]
	bottom := top
	if h < 0 && f.least > 0 && f.least < endless {
		h = f.least
	}
	// A height from the flex or grid container around it is that of the table
	// and its captions together.
	if h >= 0 && !f.hard {
		h = max(0, h-f.Caption[0]-captions(true, false, 0))
	}
	if len(g.rows) > 0 && len(g.widths) > 0 {
		bottom += e.rows(f, w, h, top)
	} else {
		// Rows and groups without cells can still have positioned children.
		for _, k := range b.Children {
			if k.Part == TableGroup || k.Part == TableRow {
				group := &Fragment{Box: k, Pos: pt(0, top)}
				if holds(k) {
					e.position(group)
				}
				f.Children = append(f.Children, group)
			}
		}
	}
	under := bottom + f.Border[2] + f.Pad[2]
	f.Caption[1] = captions(true, true, under) - under
	f.tall += f.Caption[0] + f.Caption[1]
	return bottom + f.Caption[1]
}

// rows lays out the cells of a table and returns the height they take.
func (e *engine) rows(f *Fragment, w, h, top unit) unit {
	g := f.Box.grid
	across, down := g.gap[0], g.gap[1]
	sizes := table.Share(e.tracks(f.Box), w-g.gaps())
	lefts := alignment.Starts(sizes, w, across, "")
	heights := make([]unit, len(g.rows))
	set := make([]bool, len(g.rows))   // rows whose height is given
	parts := make([]unit, len(g.rows)) // and what those with a percentage are of the table's
	for y, row := range g.rows {
		if d := row.Style.Height; definite(d) {
			heights[y], set[y] = resolve(d, 0), true
		} else if h >= 0 && d.Percent {
			parts[y], set[y] = resolve(d, h), true
		}
	}
	cells := slices.Clone(g.cells)
	rise := make([]unit, len(g.rows)) // the first baseline of each row
	bases := make([]unit, len(cells)) // and of each cell aligned to it
	modes := make([]string, len(cells))
	for i := range cells {
		k := &cells[i]
		size := lefts[k.X+k.Cols-1] + sizes[k.X+k.Cols-1] - lefts[k.X]
		k.frag = e.layout(k.box, input{avail: w, height: -1, forceW: size, forceH: -1})
		k.frag.Margin = [4]unit{}
		if modes[i] = valign(k.box, g.rows[k.Y]); modes[i] == "baseline" {
			if v, ok := k.frag.firstBaseline(); ok {
				bases[i] = v
				rise[k.Y] = max(rise[k.Y], v)
			} else {
				modes[i] = "top"
				if k.frag.tall > 0 { // the bottom of its content is its baseline
					u := used(k.box, w)
					modes[i], bases[i] = "baseline", max(0, k.frag.Size.Y-u.border[2]-u.pad[2])
					rise[k.Y] = max(rise[k.Y], bases[i])
				}
			}
		}
	}
	needs := make([]unit, len(cells))
	for i, k := range cells {
		needs[i] = k.frag.Size.Y
		if modes[i] == "baseline" {
			needs[i] += rise[k.Y] - bases[i]
		}
		c := k.box.Style
		d := c.Height
		if !d.Set && k.box.Node != nil {
			if v := min(number(k.box.Node, "height", 0), 16384); v > 0 {
				d = styles.Length{Set: true, Value: float64(v)}
			}
		}
		if definite(d) || h >= 0 && d.Percent && k.Rows == 1 {
			least := resolve(d, max(h, 0))
			if !c.BorderBox {
				least += used(k.box, w).inner(0, 2)
			}
			if d.Percent {
				parts[k.Y] = max(parts[k.Y], least)
			} else {
				needs[i] = max(needs[i], least)
			}
			set[k.Y] = set[k.Y] || k.Rows == 1
		}
		if k.Rows == 1 {
			heights[k.Y] = max(heights[k.Y], needs[i])
		}
	}
	grow := func(rows []unit, space unit) {
		if space <= 0 {
			return
		}
		for _, v := range rows {
			space -= v
			if space <= 0 {
				return
			}
		}
		weights := make([]float64, len(rows))
		for i, v := range rows {
			weights[i] = float64(v)
		}
		for i, v := range alignment.Portions(space, weights) {
			rows[i] += v
		}
	}
	// Distribute spanning cells over logical rows, even when identical
	// empty rows share one box. Retain their individual gaps and rounding.
	logical := heights
	if g.lines != nil {
		logical = make([]unit, g.lines[len(heights)])
		for y, v := range heights {
			for j := g.lines[y]; j < g.lines[y+1]; j++ {
				logical[j] = v
			}
		}
	}
	for i, k := range cells {
		if k.Rows > 1 {
			start, end := k.Y, k.Y+k.Rows
			if g.lines != nil {
				start, end = g.lines[start], g.lines[end]
			}
			grow(logical[start:end], needs[i]-down*unit(end-start-1))
		}
	}
	if g.lines != nil {
		for y := range heights {
			heights[y] = alignment.Extent(logical[g.lines[y]:g.lines[y+1]], down)
		}
	}
	// A definite row group height sets a minimum for its rows together.
	for start := 0; start < len(g.rows); {
		group := g.rows[start].Parent
		end := start + 1
		for end < len(g.rows) && g.rows[end].Parent == group {
			end++
		}
		if group != nil && group.Part == TableGroup && definite(group.Style.Height) {
			grow(heights[start:end], resolve(group.Style.Height, 0)-down*unit(end-start-1))
		}
		start = end
	}
	// Keep the intrinsic height before distributing the table's spare
	// space. Flex sizing needs both the natural rows and their final size.
	f.tall = down
	for i, row := range g.rows {
		if !row.Style.Collapsed {
			f.tall += heights[i] + down
		}
	}
	if h >= 0 {
		// Rows with a percentage come first, but only for what there is.
		short, lack, left := make([]float64, len(heights)), unit(0), h-down*unit(len(heights)+1)
		for y, v := range heights {
			more := max(0, parts[y]-v)
			short[y], lack, left = float64(more), lack+more, left-v
		}
		for y, v := range alignment.Portions(min(lack, max(0, left)), short) {
			heights[y] += v
		}
		// What a table has to spare goes to the rows with no height of
		// their own, where there are any.
		var free []int
		for y := range heights {
			if !set[y] {
				free = append(free, y)
			}
		}
		if spare := h - down*unit(len(heights)+1); len(free) == 0 || len(free) == len(heights) {
			grow(heights, spare)
		} else {
			open := make([]unit, 0, len(free))
			for i, height := range heights {
				if set[i] {
					spare -= height
				} else {
					open = append(open, height)
				}
			}
			grow(open, spare)
			for i, y := range free {
				heights[y] = open[i]
			}
		}
	}
	tops := alignment.Starts(heights, 0, down, "")
	last := len(heights) - 1
	total := tops[last] + heights[last] + 2*down
	// A collapsed row comes out, with its spacing, only now that the heights
	// are settled, so that the other rows keep theirs.
	removed := unit(0)
	for y, row := range g.rows {
		tops[y] -= removed
		if row.Style.Collapsed {
			removed += heights[y] + down
			heights[y] = 0
		}
	}
	collapsed := make([]bool, len(sizes))
	for _, s := range g.spans {
		for x := s.first; x < s.first+s.n; x++ {
			collapsed[x] = collapsed[x] || s.box.Style.Collapsed
		}
	}
	wide := func(x, n int) unit {
		width := -across
		for ; n > 0; n, x = n-1, x+1 {
			if !collapsed[x] {
				width += sizes[x] + across
			}
		}
		return max(0, width)
	}
	for x := range sizes {
		lefts[x] -= f.Lost
		if collapsed[x] {
			f.Lost += sizes[x] + across
		}
	}
	w -= f.Lost
	origin := pt(across, top+down)
	// at returns the left edge of some columns.
	at := func(x, n int) unit {
		if f.Box.Style.RTL {
			return w - 2*across - lefts[x] - wide(x, n)
		}
		return lefts[x]
	}
	// Rows sit in their group, and a group in the table.
	rows := make([]*Fragment, len(g.rows))
	for y, row := range g.rows {
		rows[y] = &Fragment{Box: row, Pos: origin.Add(pt(0, tops[y])), Size: pt(w-2*across, heights[y])}
	}
	// Cells are in row order. Keep the start of the current row group
	// instead of searching the table for every cell's background.
	groupStart := 0
	for i, k := range cells {
		height := -down
		for y := k.Y; y < k.Y+k.Rows; y++ {
			if g.rows[y].Style.Collapsed {
				k.frag.Cropped = true
			} else {
				height += heights[y] + down
			}
		}
		height = max(0, height)
		// Percentage heights in a cell are of what it ends up with, if it, its
		// row or the table has a height.
		// A zero-height table has no space to distribute. Its cells
		// retain their intrinsic content unless the row or cell sets a basis.
		leans := (h > 0 || definite(k.box.Style.Height) || definite(g.rows[k.Y].Style.Height)) && k.box.leans()
		// An orthogonal line uses the entire row as its inline
		// containing block, even when another cell sets the height.
		if leans || k.frag.vertical && height != k.frag.Size.Y {
			k.frag = e.layout(k.box, input{avail: w, height: -1, forceW: k.frag.Size.X, forceH: height})
			k.frag.Margin = [4]unit{}
		}
		space := height - k.frag.Size.Y
		if leans && !k.frag.vertical {
			space = max(0, height-k.frag.tall-used(k.box, w).inner(0, 2))
		}
		spare := max(0, space)
		dy := unit(0)
		switch modes[i] {
		case "middle":
			dy = spare / 2
		case "bottom":
			dy = spare
		case "baseline":
			dy = rise[k.Y] - bases[i]
		}
		if !alignment.Ordinary(k.box.Style.AlignContent) {
			dy = k.box.settle(space)
		}
		// A second layout at a different table height must still measure
		// the original cell, before it was expanded to fill its row.
		size := wide(k.X, k.Cols)
		if size < k.frag.Size.X || height != k.frag.Size.Y || dy != 0 {
			cell := *k.frag
			k.frag = &cell
		}
		if size < k.frag.Size.X {
			k.frag.Size.X, k.frag.Cropped = size, true
		}
		e.drop(k.frag, height, dy)
		left := at(k.X, k.Cols)
		k.frag.Pos = pt(left, 0)
		k.frag.Behind = nil
		behind := func(b *Box, x, y, width, height unit) {
			if c := b.Style; b.Node != nil && (c.Background.A != 0 || len(c.Backgrounds.Images) > 0) {
				from := pt(x-left, y-tops[k.Y])
				k.frag.Behind = append(k.frag.Behind, backing{b, rect{Min: from, Max: from.Add(pt(width, height))}})
			}
		}
		for _, s := range slices.Backward(g.spans) {
			if s.first <= k.X && k.X < s.first+s.n {
				behind(s.box, at(s.first, s.n), 0, wide(s.first, s.n), total-removed-2*down)
			}
		}
		if group := g.rows[k.Y].Parent; group != nil && group.Part == TableGroup {
			for g.rows[groupStart] != group.Children[0] {
				groupStart++
			}
			last := groupStart + len(group.Children) - 1
			behind(group, 0, tops[groupStart], w-2*across, tops[last]+heights[last]-tops[groupStart])
		}
		behind(g.rows[k.Y], 0, tops[k.Y], w-2*across, heights[k.Y])
		rows[k.Y].Children = append(rows[k.Y].Children, k.frag)
	}
	// A row's baseline is that of the cells aligned on it, or else the lowest
	// that the content of a cell goes.
	for i, k := range cells {
		if r := rows[k.Y]; rise[k.Y] > 0 {
			r.Base = rise[k.Y]
		} else if modes[i] != "baseline" && k.Rows == 1 {
			u := used(k.box, w)
			r.Base = max(r.Base, heights[k.Y]-u.border[2]-u.pad[2])
		}
	}
	finish := func(k *Fragment) {
		if k.Box.Style.Position == "relative" {
			k.Shift = relative(k.Box, w, -1)
		}
		if holds(k.Box) {
			e.position(k)
		}
	}
	for _, s := range g.spans {
		if s.n > 0 {
			column := &Fragment{Box: s.box, Pos: origin.Add(pt(at(s.first, s.n), 0)), Size: pt(wide(s.first, s.n), total-removed-2*down)}
			f.Children = append(f.Children, column)
		}
	}
	// Hidden rows still participate in column sizing but have no visible fragment.
	hiddenRow := func(row *Fragment) bool {
		if !row.Box.Style.Collapsed || row.Box.Node == nil {
			return false
		}
		_, hidden := state.Attr(row.Box.Node, "hidden")
		return hidden
	}
	y := 0
	for _, k := range f.Box.Children {
		switch k.Part {
		case TableRow:
			finish(rows[y])
			if !hiddenRow(rows[y]) {
				f.Children = append(f.Children, rows[y])
			}
			y++
		case TableGroup:
			group := &Fragment{Box: k, Pos: origin}
			if len(k.Children) > 0 {
				group.Size.X = w - 2*across
				group.Pos = rows[y].Pos
			}
			for range k.Children {
				r := rows[y]
				finish(r)
				r.Pos = r.Pos.Sub(group.Pos)
				if !r.Box.Style.Collapsed {
					group.Size.Y = r.Pos.Y + r.Size.Y
				}
				if !hiddenRow(r) {
					group.Children = append(group.Children, r)
				}
				y++
			}
			finish(group)
			f.Children = append(f.Children, group)
		}
	}
	return total - removed
}

// Vertical tables of line boxes and block stacks size their columns along the inline axis.
func (b *Box) verticalTable() bool {
	if !b.Style.Sideways || b.grid.collapsed() {
		return false
	}
	if len(b.grid.cells) == 0 {
		return len(b.Children) > 0 && !slices.ContainsFunc(b.Children, func(k *Box) bool { return k.Part != TableCaption })
	}
	for _, k := range b.grid.cells {
		if k.Rows < 1 {
			return false
		}
		if k.box.verticalStack() {
			continue
		}
		if k.box.Format != Lines || k.box.Style.Sideways && len(k.box.Children) > 0 && !k.box.verticalText() {
			return false
		}
	}
	return true
}

// With no destination, measure the table's intrinsic block size only.
func (e *engine) verticalTable(b *Box, f *Fragment, w, h unit) (unit, unit) {
	g := b.grid
	rl := b.Style.VerticalRL
	widths := make([]unit, len(g.rows))
	for i, row := range g.rows {
		if definite(row.Style.Width) {
			widths[i] = resolve(row.Style.Width, 0)
		}
	}
	gap, spaceY := g.gap[1], g.gap[0]
	// Measure advances first. A spanning cell adds only what is
	// missing from the columns it covers, as in a horizontal table.
	cols := make([]table.Column, len(g.widths))
	cells := slices.Clone(g.cells)
	slices.SortStableFunc(cells, func(a, b cell) int { return a.Cols - b.Cols })
	for _, k := range cells {
		c := k.box
		u := used(c, 0)
		lo, hi := unit(0), unit(0)
		if c.verticalStack() {
			_, width := e.outer(c)
			lo, _ = e.stackAcross(&Fragment{Box: c}, max(0, width-u.inner(1, 3)), -1)
			hi = lo
		} else if c.Style.Sideways {
			lo = e.breakLines(c, 0, nil).widest
			hi = e.breakLines(c, unbounded, nil).widest
		} else {
			_, size := e.outer(c)
			lo = e.layout(c, space(size)).Size.Y - u.inner(0, 2)
			hi = lo
		}
		extra := u.inner(0, 2) - spaceY*unit(k.Cols-1)
		preferred := c.contentHeight(c.Style.Height, -1, u, 0)
		limit := c.contentHeight(c.Style.MaxHeight, -1, u, endless)
		// An explicit inline size on a cell is a preference, not
		// a minimum when the table has less space.
		lo = max(lo, c.contentHeight(c.Style.MinHeight, 0, u, 0))
		hi = min(max(hi, preferred), limit)
		hi = max(lo, hi)
		if k.Cols == 1 {
			t := &cols[k.X]
			t.Min, t.Max = max(t.Min, lo+extra), max(t.Max, hi+extra)
		} else {
			table.Spread(cols[k.X:k.X+k.Cols], lo+extra, hi+extra)
		}
	}
	for _, s := range g.spans {
		if len(s.box.Children) == 0 && definite(s.box.Style.Height) {
			value := resolve(s.box.Style.Height, 0)
			for i := s.first; i < s.first+s.n; i++ {
				cols[i].Fixed = true
				cols[i].Min = max(cols[i].Min, value)
				cols[i].Max = max(cols[i].Max, value)
			}
		}
	}
	// In fixed layout the column sizes are independent of cell
	// minima. A collapsed border can overflow a narrow track.
	fixed := b.Style.TableFixed && h >= 0
	if fixed {
		for i, t := range cols {
			if !t.Fixed {
				cols[i] = table.Column{}
			}
		}
		for _, k := range cells {
			if k.Y == 0 && k.Cols == 1 && !cols[k.X].Fixed && definite(k.box.Style.Height) {
				size := resolve(k.box.Style.Height, h)
				cols[k.X] = table.Column{Min: size, Max: size, Fixed: true}
			}
		}
	}
	gaps := spaceY * unit(len(cols)+1)
	if h < 0 {
		h = gaps
		for _, col := range cols {
			h += col.Max
		}
	}
	heights := table.Share(cols, max(0, h-gaps))
	if len(cols) > 0 {
		h = alignment.Extent(heights, spaceY) + 2*spaceY
	}
	// Wrapping at the assigned height determines the physical row width.
	groups := make([]alignment.Baseline, len(g.rows))
	copy(cells, g.cells)
	for i := range cells {
		k := &cells[i]
		c := k.box
		height := alignment.Extent(heights[k.X:k.X+k.Cols], spaceY)
		_, size := e.outer(c)
		if definite(c.Style.Width) {
			size = resolve(c.Style.Width, 0)
			if !c.Style.BorderBox {
				size += used(c, 0).inner(1, 3)
			}
		}
		if c.verticalStack() {
			minWidth, _ := e.content(c)
			size = max(size, minWidth+used(c, 0).inner(1, 3))
		}
		if c.verticalText() {
			u := used(c, 0)
			width, _ := e.verticalWidthAt(c, max(0, height-u.inner(0, 2)), 0)
			size = max(size, width+u.inner(1, 3))
		}
		k.frag = e.layout(c, input{avail: size, height: h, forceW: size, forceH: height})
		if fixed && c.own != nil {
			k.frag.Size.Y = height
		}
		if k.Rows != 1 {
			continue
		}
		widths[k.Y] = max(widths[k.Y], size)
		if valign(c, g.rows[k.Y]) == "baseline" {
			group := &groups[k.Y]
			group.Join(k.frag.columnBaseline(false), size)
			widths[k.Y] = max(widths[k.Y], group.Rise+group.Drop)
		}
	}
	for _, k := range cells {
		if k.Rows == 1 {
			continue
		}
		span := widths[k.Y : k.Y+k.Rows]
		if extra := k.frag.Size.X - alignment.Extent(span, gap); extra > 0 {
			for i, v := range alignment.Portions(extra, make([]float64, len(span))) {
				span[i] += v
			}
		}
	}
	width := alignment.Extent(widths, gap) + 2*gap
	var x unit
	captions := func(bottom bool) {
		for _, k := range b.Children {
			if k.Part != TableCaption || k.Style.CaptionBottom != bottom {
				continue
			}
			_, size := e.outer(k)
			u := used(k, h)
			m := u.margin
			if definite(k.Style.Width) {
				size = resolve(k.Style.Width, 0) + m[1] + m[3]
				if !k.Style.BorderBox {
					size += u.inner(1, 3)
				}
			}
			if f != nil {
				height := k.contentHeight(k.Style.Height, h, u, max(0, h-m[0]-m[2]-u.inner(0, 2))) + u.inner(0, 2)
				free := max(0, h-height-m[0]-m[2])
				if k.Style.Margin[0].Auto {
					m[0] = free
					if k.Style.Margin[2].Auto {
						m[0] /= 2
					}
				}
				if k.Style.Margin[2].Auto {
					m[2] = max(0, h-height-m[0])
				}
				kid := e.layout(k, input{avail: size, height: h, forceW: size - m[3] - m[1], forceH: height})
				kid.Margin = m
				kid.Pos = pt(x+m[3], m[0])
				if rl {
					kid.Pos.X = w - x - size + m[3]
				}
				f.Children = append(f.Children, kid)
			}
			x += size
		}
	}
	captions(false)
	if f == nil {
		captions(true)
		return width + x, h
	}
	if w > width && !slices.ContainsFunc(b.Children, func(k *Box) bool { return k.Part == TableCaption }) {
		for i, extra := range alignment.Portions(w-width, make([]float64, len(widths))) {
			widths[i] += extra
		}
	}
	if len(g.rows) == 0 {
		captions(true)
		return x, h
	}
	rows := make([]*Fragment, len(g.rows))
	x += gap
	for i, row := range g.rows {
		left := x
		if rl {
			left = w - x - widths[i]
		}
		r := &Fragment{Box: row, Pos: pt(left, spaceY), Size: pt(widths[i], h-2*spaceY), columnBase: groups[i].Rise}
		if rl {
			r.columnBase = widths[i] - groups[i].Drop
		}
		rows[i] = r
		x += widths[i] + gap
	}
	ys := alignment.Starts(heights, h, spaceY, "")
	// The table controls the direction of columns and column groups.
	// Keep their backgrounds in table coordinates until clipping to a cell.
	var columns []*Fragment
	gridLeft, gridWidth := rows[0].Pos.X, alignment.Extent(widths, gap)
	if rl {
		gridLeft = rows[len(rows)-1].Pos.X
	}
	for _, s := range g.spans {
		if s.n == 0 {
			continue
		}
		size := alignment.Extent(heights[s.first:s.first+s.n], spaceY)
		y := spaceY + ys[s.first]
		if startsBottom(b.Style) {
			y = h - y - size
		}
		col := &Fragment{Box: s.box, Pos: pt(gridLeft, y), Size: pt(gridWidth, size)}
		columns = append(columns, col)
		f.Children = append(f.Children, col)
	}
	for _, k := range cells {
		r, kid := rows[k.Y], k.frag
		wide := alignment.Extent(widths[k.Y:k.Y+k.Rows], gap)
		if !k.box.Style.Sideways && wide != kid.Size.X {
			kid = e.layout(k.box, input{avail: wide, height: h, forceW: wide, forceH: kid.Size.Y})
		}
		spare := wide - kid.Size.X
		dx := unit(0)
		if rl {
			dx = spare
		}
		switch valign(k.box, r.Box) {
		case "middle":
			dx = spare / 2
		case "bottom":
			dx = spare - dx
		case "baseline":
			dx = r.columnBase - kid.columnBaseline(false)
		}
		kid.Lines = slices.Clone(kid.Lines)
		for i := range kid.Lines {
			kid.Lines[i].Left += dx
		}
		kid.Inlines = slices.Clone(kid.Inlines)
		for i := range kid.Inlines {
			kid.Inlines[i].Rect = kid.Inlines[i].Rect.Add(pt(dx, 0))
		}
		kid.Size.X = wide
		kid.Pos = pt(0, ys[k.X])
		if rl {
			kid.Pos.X = r.Size.X - wide
		}
		if startsBottom(b.Style) {
			kid.Pos.Y = r.Size.Y - kid.Pos.Y - kid.Size.Y
		}
		for _, col := range slices.Backward(columns) {
			style := col.Box.Style
			if col.Box.Node == nil || style.Background.A == 0 && len(style.Backgrounds.Images) == 0 {
				continue
			}
			from := col.Pos.Sub(r.Pos).Sub(kid.Pos)
			if from.Y <= 0 && from.Y+col.Size.Y > 0 {
				kid.Behind = append(kid.Behind, backing{col.Box, rect{Min: from, Max: from.Add(col.Size)}})
			}
		}
		r.Children = append(r.Children, kid)
	}
	for _, k := range b.Children {
		switch k.Part {
		case TableRow:
			f.Children = append(f.Children, rows[0])
			rows = rows[1:]
		case TableGroup:
			n := len(k.Children)
			if n == 0 {
				continue
			}
			group := &Fragment{Box: k, Children: rows[:n:n]}
			rows = rows[n:]
			first, last := group.Children[0], group.Children[n-1]
			if rl {
				first, last = last, first
			}
			group.Pos = first.Pos
			group.Size = pt(last.Pos.X+last.Size.X-first.Pos.X, first.Size.Y)
			for _, row := range group.Children {
				row.Pos = row.Pos.Sub(group.Pos)
			}
			f.Children = append(f.Children, group)
		}
	}
	captions(true)
	return x, h
}
