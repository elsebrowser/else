package box

import (
	"fmt"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/gridtrack"
)

// borrowed is what a subgrid takes from the grid around it along one axis: how many
// tracks it covers, the names of their lines and the gap between them.
type borrowed struct {
	n     int
	gap   unit
	lines [][]string
	areas []map[string][2]int // counted from its first track, and maybe beyond them
	id    string              // the same for spans that are alike
}

// handed is the sizes of a subgrid's tracks along one axis, from the start of
// its content box, and the baselines that are shared in them.
type handed struct {
	from, size    []unit
	firsts, lasts []alignment.Baseline
}

// subgrid is what passes between a subgrid and the grid around it when it is
// laid out. Without the sizes of its rows, it only finds what to ask of them.
type subgrid struct {
	axis      [2]*handed
	asks      []gridtrack.Claim
	baselines map[gridBaseline]*sharedGridBaseline
}

// given returns the tracks along one axis of a fragment, if it was handed any.
func (f *Fragment) given(axis int) *handed {
	if f.sub == nil {
		return nil
	}
	return f.sub.axis[axis]
}

// subgridded reports whether a box uses the columns, or the rows, of the grid
// it is in. A grid-lanes container has tracks in only one of them.
func (b *Box) subgridded(axis int) bool {
	p, c := b.Parent, b.Style
	if b.Format != Grid || p == nil || p.Format != Grid || b.Out || b.Node == nil || c.Enclosed() || c.SizeContainer {
		return false
	}
	if c.Lanes.On && c.RowLanes() != (axis == 1) || p.Style.Lanes.On && p.Style.RowLanes() != (axis == 1) {
		return false
	}
	return b.subtemplate(b.gridAxis(axis)) != nil
}

// Borrowed tracks are indexed by physical axis, while CSS line names
// and placement refer to the local writing mode.
func (b *Box) gridAxis(axis int) int {
	if b.Style.Sideways && !b.Style.Lanes.On {
		return 1 - axis
	}
	return axis
}

func (b *Box) subtemplate(axis int) *styles.Subgrid {
	if axis == 1 {
		return b.Style.SubRows
	}
	return b.Style.SubColumns
}

// gap returns the space between the tracks of a grid along one axis, given the
// size of its content box. A subgrid that has none of its own uses that of the
// grid around it.
func (b *Box) gap(axis int, size unit) unit {
	l := b.Style.ColumnGap
	if axis == 1 {
		l = b.Style.RowGap
	}
	if !l.Set && b.sub[axis] != nil {
		return b.sub[axis].gap
	}
	return gridtrack.Length(l, max(0, size), 1)
}

// named returns the scale of some tracks, with the names of their lines. The
// tracks of a subgrid keep the names they have in the grid around it.
func (b *Box) named(axis int, tracks []styles.Track) scale {
	s := scale{lines: grid.LineNames(tracks), areas: []map[string][2]int{grid.Extents(b.Style.Areas, axis == 1)}}
	from := b.sub[axis]
	if from != nil {
		s.own = b.subtemplate(axis).Lines(from.n)
		for i, own := range s.own {
			s.lines[i] = append(s.lines[i], own...)
			if i < len(from.lines) {
				s.lines[i] = append(s.lines[i], from.lines[i]...)
			}
		}
	}
	if from != nil {
		s.areas = append(s.areas, from.areas...)
	}
	s.names = s.lines
	for _, areas := range s.areas {
		s.names = grid.WithAreas(s.names, areas)
	}
	return s
}

// template returns the explicit tracks of a grid along one axis. Those of a
// subgrid have no sizes of their own.
func (b *Box) template(axis int, in []styles.Track, size unit, l limits) []styles.Track {
	if s := b.sub[axis]; s != nil {
		return gridtrack.Extend(nil, nil, 0, s.n)
	}
	return gridtrack.Repeat(in, size, l.least, l.most, b.gap(axis, size))
}

// seat returns the tracks that an item names, as On does. In a subgrid it is
// brought inside, as there are no others.
func (b *Box) seat(k *Box, axis int, names [][]string) (at, n int, placed bool) {
	r, own := k.Style.GridColumn, 1
	if axis == 1 {
		r = k.Style.GridRow
	}
	if physical := b.gridAxis(axis); k.subgridded(physical) {
		own = k.subtemplate(k.gridAxis(physical)).Span()
	}
	at, n, placed = r.On(names, own)
	if s := b.sub[axis]; s != nil {
		end := at + n
		if n = min(n, s.n); placed {
			at = max(0, min(at, s.n-1))
			n = max(at+1, min(end, s.n)) - at
		}
	}
	return at, n, placed
}

// adopt gives a subgrid the n tracks it covers from one on. One that isn't
// placed yet is given no names, and at is -1.
func (e *engine) adopt(k *Box, axis int, s *scale, at, n int, gap unit) {
	if !k.subgridded(axis) {
		return
	}
	to := &borrowed{n: n, gap: gap}
	if at >= 0 {
		// The names are of the lines before any empty tracks were dropped.
		first := at
		for i, v := range s.kept[:len(s.kept)-1] {
			if v == at {
				first = i
			}
		}
		first -= s.before
		to.lines = make([][]string, n+1)
		for i := range to.lines {
			if j := first + i; j >= 0 && j < len(s.lines) {
				to.lines[i] = s.lines[j]
			}
		}
		for _, areas := range s.areas {
			within := map[string][2]int{}
			for name, a := range areas {
				if a[0]-first < n && a[1]-first > 0 {
					within[name] = [2]int{a[0] - first, a[1] - first}
				}
			}
			if len(within) > 0 {
				to.areas = append(to.areas, within)
			}
		}
		if k.turned(axis) {
			slices.Reverse(to.lines)
			for _, areas := range to.areas {
				for name, a := range areas {
					areas[name] = [2]int{n - a[1], n - a[0]}
				}
			}
		}
	}
	to.id = fmt.Sprint(n, gap, to.lines, to.areas)
	if was := k.sub[axis]; was == nil || was.id != to.id {
		k.sub[axis] = to
		delete(e.sizes, k)
	}
}

// arrange places the items of a grid and gives its subgrids their tracks.
func (e *engine) arrange(b *Box, w, h unit, wide, tall limits) (cols, rows []styles.Track, cells []cell, across, down scale) {
	if b.Style.Sideways && !b.Style.Lanes.On {
		// Place in logical order before handing physical extents to the
		// shared sizing pass. Leave the original box and tracks untouched.
		logical := *b
		logical.sub[0], logical.sub[1] = b.sub[1], b.sub[0]
		rows, cols, cells, down, across = arrangeGrid(&logical, h, w, tall, wide)
		swap(cells)
	} else {
		cols, rows, cells, across, down = arrangeGrid(b, w, h, wide, tall)
	}
	for _, i := range cells {
		e.adopt(i.box, 0, &across, i.X, i.Cols, b.physicalGap(0, w))
		e.adopt(i.box, 1, &down, i.Y, i.Rows, b.physicalGap(1, h))
	}
	return cols, rows, cells, across, down
}

func (e *engine) adoptLanes(b *Box, items []laneItem, s *scale, gap unit) {
	axis := 0
	if b.Style.RowLanes() {
		axis = 1
	}
	for _, i := range items {
		at := -1
		if i.Placed && s != nil {
			at = i.At
		}
		e.adopt(i.box, axis, s, at, i.Span, gap)
	}
}

// turned reports whether a subgrid counts its tracks from the other end to the
// grid it is in.
func (b *Box) turned(axis int) bool {
	if axis == 1 {
		return startsBottom(b.Style) != startsBottom(b.Parent.Style)
	}
	return startsRight(b.Style) != startsRight(b.Parent.Style)
}

func (b *Box) physicalGap(axis int, size unit) unit {
	l := b.Style.ColumnGap
	if b.gridAxis(axis) == 1 {
		l = b.Style.RowGap
	}
	if !l.Set && b.sub[axis] != nil {
		return b.sub[axis].gap
	}
	return gridtrack.Length(l, max(0, size), 1)
}

// fringe returns what a subgrid has outside its content box at each end of an
// axis, and half of how much wider its gap is than that of the grid it is in.
func (b *Box) fringe(axis int, u edges, gap unit) (start, end, half unit) {
	i, j := 3, 1
	if axis == 1 {
		i, j = 0, 2
		if startsBottom(b.Parent.Style) {
			i, j = j, i
		}
	} else if startsRight(b.Parent.Style) {
		i, j = j, i
	}
	return u.margin[i] + u.border[i] + u.pad[i], u.margin[j] + u.border[j] + u.pad[j], (gap - b.sub[axis].gap) / 2
}

// fold turns what the items of a subgrid ask of its tracks into what they ask
// of the grid it is in. Those at its ends make room for its edges too, which
// need it even with no items there.
func (b *Box) fold(axis int, asks []gridtrack.Claim, u edges, placed bool) (out []gridtrack.Claim) {
	n := b.sub[axis].n
	start, end, half := b.fringe(axis, u, b.physicalGap(axis, 0))
	if b.turned(axis) {
		asks = slices.Clone(asks)
		for i, c := range asks {
			asks[i].At = n - c.At - c.Span
			if axis == 0 && c.Side != 0 {
				asks[i].Side = 3 - c.Side
				asks[i].Baseline = c.Max - c.Baseline
			}
		}
	}
	beside := func(at, span int, half unit) (before, after unit) {
		before, after = half, half
		if at == 0 {
			before = start
		}
		if at+span == n {
			after = end
		}
		return before, after
	}
	add := func(c gridtrack.Claim, before, after unit) {
		c.Min, c.Max, c.Word = max(0, c.Min+before+after), max(0, c.Max+before+after), max(0, c.Word+before+after)
		c.Baseline += before
		out = append(out, c)
	}
	// spread asks the same of every track, with the most that is beside any.
	spread := func(c gridtrack.Claim, half unit) {
		before, after := beside(0, c.Span, half)
		for at := 1; at+c.Span <= n; at++ {
			if x, y := beside(at, c.Span, half); x+y > before+after {
				before, after = x, y
			}
		}
		c.Loose = new(gridtrack.Claim)
		for c.At = 0; c.At+c.Span <= n; c.At++ {
			add(c, before, after)
		}
	}
	if !placed && b.Parent.sub[axis] == nil {
		for _, c := range asks {
			spread(c, half)
		}
	} else {
		// What could be in one of several tracks asks the same of them all.
		most := map[*gridtrack.Claim][2]unit{}
		for _, c := range asks {
			x, y := beside(c.At, c.Span, half)
			if was, ok := most[c.Loose]; !ok || x+y > was[0]+was[1] {
				most[c.Loose] = [2]unit{x, y}
			}
		}
		for _, c := range asks {
			before, after := beside(c.At, c.Span, half)
			if c.Loose != nil {
				before, after = most[c.Loose][0], most[c.Loose][1]
			}
			add(c, before, after)
		}
	}
	if placed && len(asks) > 0 {
		half = 0 // an empty track needs no gap beside it
	}
	half = max(0, half)
	if edge := (gridtrack.Claim{Span: 1}); !placed {
		spread(edge, half)
	} else {
		for _, edge.At = range []int{0, n - 1} {
			before, after := beside(edge.At, 1, half)
			add(edge, before, after)
		}
	}
	return out
}

// hand returns the tracks of a subgrid, which covers some of those around it.
func (b *Box) hand(axis int, from, size []unit, firsts, lasts []alignment.Baseline, u edges) *handed {
	last := len(from) - 1
	area := from[last] + size[last] - from[0]
	start, end, _ := b.fringe(axis, u, 0)
	_, _, half := b.fringe(axis, u, b.physicalGap(axis, area-start-end))
	h := &handed{}
	for i := range from {
		before, after := half, half
		if i == 0 {
			before = start
		}
		if i == last {
			after = end
		}
		h.from = append(h.from, from[i]-from[0]+before-start)
		// With no room for the last track, it ends before it starts, as the
		// last line stays at the end of the content box.
		room := size[i] - before - after
		if i < last {
			room = max(0, room)
		}
		h.size = append(h.size, room)
		if firsts != nil {
			f, l := firsts[i], lasts[i]
			f.Rise, l.Drop = f.Rise-before, l.Drop-after
			h.firsts, h.lasts = append(h.firsts, f), append(h.lasts, l)
		}
	}
	if b.turned(axis) {
		for i := range h.from {
			h.from[i] = area - start - end - h.from[i] - h.size[i]
		}
		slices.Reverse(h.from)
		slices.Reverse(h.size)
		slices.Reverse(h.firsts)
		slices.Reverse(h.lasts)
	}
	return h
}

// columnAsks returns what an item over n columns asks of them, counted from
// the first it covers. The items of a subgrid ask for themselves.
func (e *engine) columnAsks(k *Box, n int, placed bool) []gridtrack.Claim {
	if k.sub[0] == nil {
		c := e.columnClaim(k)
		c.Span = n
		return []gridtrack.Claim{c}
	}
	var asks []gridtrack.Claim
	if k.Style.Lanes.On {
		_, items, s := arrangeLanes(k, -1, limits{0, endless}, 0, nil)
		e.adoptLanes(k, items, &s, k.gap(0, 0))
		asks = laneClaims(items, n, e.columnNeeds(items))
	} else {
		height := e.given(k)
		_, tracks, cells, _, _ := e.arrange(k, -1, height, limits{0, endless}, limits{0, endless})
		if rows := e.passed[k]; rows != nil {
			for _, i := range cells {
				e.inRows(i.box, rows.from[i.Y:i.Y+i.Rows], rows.size[i.Y:i.Y+i.Rows])
				e.forget(i.box)
				delete(e.sizes, i.box)
			}
		} else if k.sub[1] == nil && !k.Style.RowGap.DependsOnBase() {
			gap := k.physicalGap(1, height)
			e.fixedRows(cells, tracks, gap)
			e.orthogonalRows(k.Style, cells, tracks, height, gap)
		}
		asks = e.columnClaims(cells)
	}
	return k.fold(0, asks, used(k, 0), placed)
}

// rowAsks returns what an item over n rows asks of them, once it is laid out.
func rowAsks(f *Fragment, n int, placed bool, mode string, avail unit) []gridtrack.Claim {
	if f.Box.sub[1] != nil {
		return f.Box.fold(1, f.sub.asks, used(f.Box, avail), placed)
	}
	v := f.Size.Y + f.Margin[0] + f.Margin[2]
	c := gridtrack.Claim{Span: n, Min: v, Max: v, Firm: definite(f.Box.Style.Height) || hugged(f.Box.Style.Height) || !automatic(f.Box.Style.MinHeight)}
	// A percentage height can shrink with an auto row, but an explicit
	// min-content track still needs the intrinsic block size.
	c.Word = v
	if f.Box.Replaced && f.Box.Style.Height.DependsOnBase() {
		c.Min = 0
	}
	if at, ok := onBaseline(f, mode); ok {
		if c.Baseline, c.Side = at, 1; mode != "baseline" {
			c.Side = 2
		}
	}
	c.Edge = used(f.Box, avail).inner(0, 2) + f.Margin[0] + f.Margin[2]
	return []gridtrack.Claim{c}
}
