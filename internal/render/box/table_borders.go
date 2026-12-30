package box

import (
	"image/color"

	styles "github.com/elsebrowser/else/internal/css/style"
	"golang.org/x/net/html/atom"
)

// stroke is the border chosen for one stretch of a line between cells.
type stroke struct {
	from   *Box
	border styles.Borders
	side   int
	order  int
}

// collapseBorders gives each cell half of every line around it, with the table
// itself taking the other half of the outer ones.
func (b *Box) collapseBorders() {
	g := b.grid
	b.Style.Padding = [4]styles.Length{}
	cols, rows := len(g.widths), len(g.rows)
	// down separates columns and across separates rows, in grid order.
	down, across := make([]stroke, rows*(cols+1)), make([]stroke, cols*(rows+1))
	// start and end are the sides of a cell towards the first and last columns.
	start, end, before, after := 3, 1, 0, 2
	if b.verticalTable() {
		start, end = b.ends()
		before, after = 3, 1
		if b.Style.VerticalRL {
			before, after = after, before
		}
	} else if b.Style.RTL {
		start, end = 1, 3
	}
	order := 0
	offer := func(k *Box, x, y, w, h int) {
		order++
		if k.own == nil {
			own := k.Style.Borders
			k.own = &own
		}
		try := func(s *stroke, side int) {
			if s.from == nil || k.own.Wins(side, s.border, s.side) {
				*s = stroke{k, *k.own, side, order}
			}
		}
		for i := y; i < y+h; i++ {
			try(&down[i*(cols+1)+x], start)
			try(&down[i*(cols+1)+x+w], end)
		}
		for i := x; i < x+w; i++ {
			try(&across[i*(rows+1)+y], before)
			try(&across[i*(rows+1)+y+h], after)
		}
	}
	// On a tie a cell beats its row, then the group, then its column,
	// then the table.
	for _, i := range g.cells {
		offer(i.box, i.X, i.Y, i.Cols, i.Rows)
	}
	for y, k := range g.rows {
		offer(k, 0, y, cols, 1)
		k.Style.Borders = styles.Borders{}
	}
	at := 0
	for _, k := range b.Children {
		switch k.Part {
		case TableRow:
			at++
		case TableGroup:
			offer(k, 0, at, cols, len(k.Children))
			at += len(k.Children)
			k.Style.Borders = styles.Borders{}
		}
	}
	for _, s := range g.spans {
		// Each column represented by a col has its own two edges. A
		// colgroup contributes only the outside edges of the whole group.
		if s.box.Node != nil && s.box.Node.DataAtom == atom.Col {
			for i := range s.n {
				offer(s.box, s.first+i, 0, 1, rows)
			}
		} else if s.n > 0 {
			offer(s.box, s.first, 0, s.n, rows)
		}
	}
	offer(b, 0, 0, cols, rows)
	// uneven are the sides of the table whose line is not the same all the
	// way along. The cells there draw both halves of their own stretch of it.
	var uneven [4]bool
	same := func(p, q stroke) bool {
		if (p.from == nil) != (q.from == nil) || p.from == nil {
			return p.from == q.from
		}
		return p.border.Widths()[p.side] == q.border.Widths()[q.side] && p.border[p.side].Style == q.border[q.side].Style &&
			p.border.Colours(p.from.Style.Colour)[p.side] == q.border.Colours(q.from.Style.Colour)[q.side]
	}
	for i := 1; i < cols; i++ {
		uneven[before] = uneven[before] || !same(across[i*(rows+1)], across[0])
		uneven[after] = uneven[after] || !same(across[i*(rows+1)+rows], across[rows])
	}
	for i := 1; i < rows; i++ {
		uneven[start] = uneven[start] || !same(down[i*(cols+1)], down[0])
		uneven[end] = uneven[end] || !same(down[i*(cols+1)+cols], down[cols])
	}
	// A double line needs its full width to divide it into thirds.
	double := false
	if cols > 0 && rows > 0 {
		for _, s := range []stroke{down[0], down[cols], across[0], across[rows]} {
			if s.border[s.side].Style == "double" {
				double = true
				break
			}
		}
	}
	if uneven != [4]bool{} || double {
		uneven = [4]bool{true, true, true, true} // a corner is drawn by one box
	}
	settle := func(k *Box, x, y, w, h int, outer bool) {
		var all styles.Borders
		k.spread = [4]int{}
		var edge [4]bool
		edge[before], edge[after] = y == 0 && uneven[before], y+h == rows && uneven[after]
		edge[start], edge[end] = x == 0 && uneven[start], x+w == cols && uneven[end]
		for side := range 4 {
			var best stroke
			first, n := x, w
			if side == start || side == end {
				first, n = y, h
			}
			for i := first; i < first+n; i++ {
				var s stroke
				switch side {
				case before:
					s = across[i*(rows+1)+y]
				case end:
					s = down[i*(cols+1)+x+w]
				case after:
					s = across[i*(rows+1)+y+h]
				case start:
					s = down[i*(cols+1)+x]
				}
				if best.from == nil || s.border.Wins(s.side, best.border, best.side) {
					best = s
				}
			}
			if best.from == nil {
				continue
			}
			// The box left of or above a line has the odd pixel.
			width := best.border.Widths()[best.side]
			if (side == 1 || side == 2) != outer {
				width++
			}
			// A collapsed boundary row has no area to paint its half.
			if outer && !uneven[side] && rows > 0 && (side == before && g.rows[0].Style.Collapsed || side == after && g.rows[rows-1].Style.Collapsed) {
				width = best.border.Widths()[best.side] * 2
			}
			all.Take(side, best.border, best.side, width/2, best.from.Style.Colour)
			all.Collapse(side, best.border.Widths()[best.side] == 1, outer)
			if !uneven[side] {
				continue
			}
			if outer {
				all.Unseen(side)
			} else if edge[side] {
				k.spread[side] = best.border.Widths()[best.side] - width/2
				// Where a stroke ends at the perimeter, the perpendicular
				// half-stroke still reaches the outside of the junction.
				if best.border.Widths()[best.side] == 0 {
					k.spread[side] = b.Style.Borders[side].Width()
				}
			}
		}
		k.Style.Borders = all
	}
	// All four quarters of a junction share the winning stroke. Equal
	// strokes use the same precedence as the edges, including source order.
	junction := func(x, y int) color.RGBA {
		var best *stroke
		take := func(s *stroke) {
			if s.from == nil {
				return
			}
			if best == nil || s.border.Wins(s.side, best.border, best.side) || s.order < best.order && !best.border.Wins(best.side, s.border, s.side) {
				best = s
			}
		}
		if x > 0 {
			take(&across[(x-1)*(rows+1)+y])
		}
		if x < cols {
			take(&across[x*(rows+1)+y])
		}
		if y > 0 {
			take(&down[(y-1)*(cols+1)+x])
		}
		if y < rows {
			take(&down[y*(cols+1)+x])
		}
		if best == nil || best.border[best.side].Style != "solid" {
			return color.RGBA{}
		}
		return best.border.Colours(best.from.Style.Colour)[best.side]
	}
	// A row may end before the last explicit column. No neighboring
	// cell paints the other half of its trailing border in that case.
	ends := make([]int, rows)
	for _, c := range g.cells {
		for y := c.Y; y < c.Y+c.Rows; y++ {
			ends[y] = max(ends[y], c.X+c.Cols)
		}
	}
	settle(b, 0, 0, cols, rows, true)
	for _, i := range g.cells {
		settle(i.box, i.X, i.Y, i.Cols, i.Rows, false)
		k := i.box
		if last := i.X + i.Cols; last < cols && ends[i.Y] == last {
			s := down[i.Y*(cols+1)+last]
			if s.from != nil {
				k.spread[end] = max(0, s.border.Widths()[s.side]-k.Style.Borders[end].Width())
			}
		}
		k.joins = nil
		if b.verticalTable() {
			continue
		}
		colors := k.Style.Borders.Colours(k.Style.Colour)
		for corner := range 4 {
			other := (corner + 3) % 4
			if k.Style.Borders[corner].Style != "solid" || k.Style.Borders[other].Style != "solid" {
				continue
			}
			x, y := i.X, i.Y
			if (corner == 1 || corner == 2) != b.Style.RTL {
				x += i.Cols
			}
			if corner >= 2 {
				y += i.Rows
			}
			ink := junction(x, y)
			if ink.A != 255 || ink == colors[corner] && ink == colors[other] {
				continue
			}
			if k.joins == nil {
				k.joins = new([4]color.RGBA)
			}
			k.joins[corner] = ink
		}
	}
}
