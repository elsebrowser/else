package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/box/table"
)

// tracks measures the columns of a table. A cell across several columns
// adds only what they lack, to those with no width of their own if it can.
func (e *engine) tracks(b *Box) []table.Column {
	g := b.grid
	if b.fixedLayout() {
		return b.fixedTracks()
	}
	out := make([]table.Column, len(g.widths))
	want := func(t *table.Column, d styles.Length, extra unit) {
		switch {
		case !set(d):
		case d.Percent:
			t.Percent = max(t.Percent, d.Value)
		case definite(d): // one that mixes the two counts as automatic
			t.Fixed = true
			t.Max = max(t.Min, resolve(d, 0)+extra)
		}
	}
	for i := range out {
		want(&out[i], g.widths[i], 0)
	}
	cells := slices.Clone(g.cells)
	slices.SortStableFunc(cells, func(a, b cell) int { return a.Cols - b.Cols })
	for _, i := range cells {
		k := i.box
		c := k.Style
		inside := used(k, 0).inner(1, 3)
		least, most := e.content(k)
		lo, hi := least+inside, most+inside
		d := k.width()
		given, sized := k.cellWidth(d, least, most)
		if limit, ok := k.cellWidth(c.MaxWidth, least, most); ok {
			limit = max(limit, inside)
			lo, hi, given = min(lo, limit), min(hi, limit), min(given, limit)
		}
		if limit, ok := k.cellWidth(c.MinWidth, least, most); ok {
			lo = max(lo, limit)
			hi = max(lo, hi)
		}
		if i.Cols == 1 && columnSpan(k.Node, "colspan") == 1 {
			t := &out[i.X]
			t.Min = max(t.Min, lo)
			if t.Fixed || sized {
				// A width given to any cell of a column sets it.
				if sized {
					hi = max(lo, given)
				}
				if !t.Fixed {
					t.Max = 0
				}
				t.Fixed = true
				if !sized {
					hi = lo
				}
			}
			t.Max = max(t.Max, hi, t.Min)
			if d.Percent {
				want(t, d, 0)
			}
			continue
		}
		if sized {
			hi = max(lo, given)
		}
		table.Spread(out[i.X:i.X+i.Cols], lo-g.gap[0]*unit(i.Cols-1), hi-g.gap[0]*unit(i.Cols-1))
	}
	table.LimitPercentages(out)
	return out
}

// cellWidth returns the width that a length or a keyword gives the border box of
// a cell whose content needs from least to most. It returns false for one that
// follows the space around the cell, which its column decides.
func (b *Box) cellWidth(l styles.Length, least, most unit) (unit, bool) {
	u := used(b, 0)
	u.margin = [4]unit{} // a cell has none
	inside := u.inner(1, 3)
	switch {
	case definite(l) && b.Style.BorderBox:
		return resolve(l, 0), true
	case definite(l):
		return resolve(l, 0) + inside, true
	case l.Keyword == 0 || l.Keyword == value.FitContent || l.DependsOnBase() || fills(l) && filling(l, -1) < 0:
		return 0, false
	}
	return b.keyword(l, u, -1, least, most) + inside, true
}

// fixedLayout reports whether only the first row and the column elements
// size a table's columns. That takes a table with a width of its own.
func (b *Box) fixedLayout() bool {
	if b.Node == nil || !b.Style.TableFixed {
		return false
	}
	w := b.width()
	return w.CalcSize || set(w) || fills(w) || w.Keyword == value.MinContent || w.Keyword == value.FitContent || w.Keyword == value.FitContentFunc
}

// fixedTracks returns the columns of a table with a fixed layout. Those that
// nothing gives a width share what is left.
func (b *Box) fixedTracks() []table.Column {
	g := b.grid
	out := make([]table.Column, len(g.widths))
	give := func(t *table.Column, d styles.Length, extra unit, parts int) {
		switch {
		case t.Fixed || t.Percent > 0 || !set(d):
		case d.Percent:
			t.Percent, t.Extra = d.Value/float64(parts), extra/unit(parts)
		case definite(d):
			size := max(0, resolve(d, 0)+extra) / unit(parts)
			t.Fixed, t.Min, t.Max = true, size, size
		}
	}
	for i := range out {
		give(&out[i], g.widths[i], 0, 1)
	}
	for _, k := range g.cells {
		if k.Y > 0 {
			break
		}
		extra := -g.gap[0] * unit(k.Cols-1)
		d := k.box.width()
		if fills(d) {
			// All of its box is the length that it stretches to.
			if v, ok := k.box.cellWidth(d, 0, 0); ok {
				d = styles.Length{Set: true, Value: pixels(v)}
			}
		} else if !k.box.Style.BorderBox {
			extra += used(k.box, 0).inner(1, 3)
		}
		for i := k.X; i < k.X+k.Cols; i++ {
			give(&out[i], d, extra, k.Cols)
		}
	}
	table.LimitPercentages(out)
	return out
}

func (g *tableGrid) gaps() unit {
	if len(g.widths) == 0 {
		return 0
	}
	return g.gap[0] * unit(len(g.widths)+1)
}

// tableContent returns a table's smallest and preferred content widths. A
// percentage column asks for a table wide enough to make it that share.
func (e *engine) tableContent(b *Box) (lo, hi unit) {
	if b.verticalTable() {
		width, _ := e.verticalTable(b, nil, -1, e.given(b))
		return width, width
	}
	// In a grid or flex item that width could be endless, so the columns
	// ask only for their content.
	scaled := true
	for up := b.Parent; up != nil && scaled; up = up.Parent {
		scaled = up.Format != Grid && up.Format != FlexRow && up.Format != FlexColumn
	}
	lo, hi = table.Bounds(e.tracks(b), scaled)
	lo, hi = lo+b.grid.gaps(), hi+b.grid.gaps()
	for _, k := range b.Children {
		if k.Part == TableCaption {
			// A caption spans the wrapper. The grid's padding and borders
			// are added to this content width by the caller.
			least, _ := e.outer(k)
			lo = max(lo, least-used(b, 0).inner(1, 3))
		}
	}
	return lo, max(lo, hi)
}
