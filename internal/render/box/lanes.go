package box

import (
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/gridtrack"
)

// laneItem is an item of a grid-lanes container and the tracks it covers.
type laneItem struct {
	box *Box
	gridtrack.Lane
	in   input
	frag *Fragment
	asks []gridtrack.Claim // of its rows, from the first
}

func newPacker(c *styles.Computed, tracks int, sizes []unit, gap, between, axis unit) *gridtrack.Packer {
	var tolerance unit
	switch l := c.Lanes; {
	case l.InOrder:
		tolerance = endless
	case l.Tolerance.Set:
		tolerance = resolve(l.Tolerance, axis)
	default:
		tolerance = units(c.Size)
	}
	return gridtrack.NewPacker(tracks, sizes, gap, between, tolerance, c.Dense || c.Lanes.Dense, c.Lanes.TrackReverse)
}

func laneClaims(items []laneItem, tracks int, needs [][]gridtrack.Claim) []gridtrack.Claim {
	return gridtrack.LaneClaims(tracks, needs, func(i int) gridtrack.Lane { return items[i].Lane })
}

// maxLaneSpan is the most tracks an item can cover. One without a place asks for
// room in every run of tracks that it could be in, which adds up quickly.
const maxLaneSpan = 64

// arrangeLanes returns the tracks of a grid-lanes container and the items,
// with those that name their tracks placed. What each item asks of them is
// found only if it is needed, by need.
func arrangeLanes(b *Box, size unit, l limits, gap unit, need func([]laneItem, *scale) [][]gridtrack.Claim) ([]styles.Track, []laneItem, scale) {
	c, upright := b.Style, b.Style.RowLanes()
	axis, template, auto := 0, c.Columns, c.AutoColumns
	if upright {
		axis, template, auto = 1, c.Rows, c.AutoRows
	}
	items := make([]laneItem, len(b.Children))
	var tracks []styles.Track
	if slices.ContainsFunc(template, func(t styles.Track) bool {
		known := func(l styles.Length) bool { return l.Set && (size >= 0 || !l.DependsOnBase()) }
		return (t.AutoFill || t.AutoFit) && !known(t.Fixed) && !known(t.Min)
	}) {
		names := b.named(axis, template).names
		for n, k := range b.Children {
			items[n].box = k
			_, items[n].Span, _ = b.seat(k, axis, names)
			items[n].Span = min(items[n].Span, maxLaneSpan)
		}
		tracks = gridtrack.RepeatContent(template, func(i int) int { return items[i].Span }, need(items, nil), size, l.least, l.most, gap)
	} else {
		tracks = b.template(axis, template, size, l)
	}
	explicit := len(tracks)
	for _, a := range c.Areas {
		end := a.X + a.Cols
		if upright {
			end = a.Y + a.Rows
		}
		if b.sub[axis] == nil {
			tracks = gridtrack.Extend(tracks, auto, explicit, end)
		}
	}
	s := b.named(axis, tracks)
	for n, k := range b.Children {
		i := &items[n]
		i.box = k
		i.At, i.Span, i.Placed = b.seat(k, axis, s.names)
		i.Span = min(i.Span, maxLaneSpan)
		s.before = max(s.before, -i.At)
	}
	tracks = gridtrack.Precede(tracks, auto, s.before)
	explicit += s.before
	loose := 0
	for n := range items {
		i := &items[n]
		if i.Placed {
			i.At += s.before
		} else {
			i.At = 0
			loose += i.Span
		}
		tracks = gridtrack.Extend(tracks, auto, explicit, i.At+i.Span)
	}
	// The items without a place are taken to fill the first tracks, as
	// auto-fit drops those that are empty before they are given one.
	occupied := make([]bool, len(tracks))
	for _, i := range items {
		if i.Placed {
			for k := range i.Span {
				occupied[i.At+k] = true
			}
		}
	}
	for k := range min(loose, len(tracks)) {
		occupied[k] = true
	}
	tracks, s.kept = gridtrack.Collapse(tracks, occupied)
	for n := range items {
		if i := &items[n]; i.Placed {
			i.At = s.kept[i.At]
		}
	}
	return tracks, items, s
}

// flowed returns how to align tracks, or an item in one, when they are counted
// from the other end. Only the values that follow the flow change.
func flowed(mode string) string {
	if strings.HasSuffix(mode, "flex-start") || strings.HasSuffix(mode, "flex-end") {
		return alignment.ReverseMain(mode, 1)
	}
	return mode
}

func (e *engine) columnNeeds(items []laneItem) [][]gridtrack.Claim {
	out := make([][]gridtrack.Claim, len(items))
	for n, i := range items {
		out[n] = e.columnAsks(i.box, i.Span, i.Placed)
	}
	return out
}

// lanesContent returns the min-content and max-content widths of a grid-lanes
// container.
func (e *engine) lanesContent(b *Box) (lo, hi unit) {
	c, u := b.Style, used(b, 0)
	gap := b.gap(0, 0)
	if !c.RowLanes() {
		wide, inside := limits{0, endless}, u.inner(1, 3)
		if definite(c.MinWidth) {
			wide.least = max(0, borderWidth(c.MinWidth, 0, inside, c.BorderBox)-inside)
		}
		if definite(c.MaxWidth) {
			wide.most = max(0, borderWidth(c.MaxWidth, 0, inside, c.BorderBox)-inside)
		}
		need := func(items []laneItem, s *scale) [][]gridtrack.Claim {
			e.adoptLanes(b, items, s, gap)
			return e.columnNeeds(items)
		}
		tracks, items, s := arrangeLanes(b, -1, wide, gap, need)
		low, high := gridtrack.Bounds(tracks, laneClaims(items, len(tracks), need(items, &s)), -1, gap)
		lo = gap * unit(max(0, len(tracks)-1))
		hi = lo
		for i := range low {
			lo, hi = lo+low[i], hi+high[i]
		}
		return lo, hi
	}
	h, down := e.given(b), b.gap(1, e.given(b))
	tall := limits{b.minHeight(e.around(b), u), b.contentHeight(c.MaxHeight, e.around(b), u, endless)}
	tracks, items, s := arrangeLanes(b, h, tall, down, func(items []laneItem, s *scale) [][]gridtrack.Claim {
		e.adoptLanes(b, items, s, down)
		out := make([][]gridtrack.Claim, len(items))
		for n, i := range items {
			_, wide := e.outer(i.box)
			in := space(wide)
			in.shrink = true
			out[n] = rowAsks(e.layout(i.box, in), i.Span, i.Placed, "", wide)
		}
		return out
	})
	e.adoptLanes(b, items, &s, down)
	if h < 0 {
		low, _ := gridtrack.Bounds(tracks, nil, -1, down)
		h = down * unit(max(0, len(tracks)-1))
		for _, v := range low {
			h += v
		}
	}
	h = max(tall.least, min(h, tall.most))
	// The items are packed at each of their sizes.
	narrow, wide := newPacker(c, len(tracks), nil, gap, down, h), newPacker(c, len(tracks), nil, gap, down, h)
	for _, i := range items {
		least, most := e.outer(i.box)
		small, large := i.Lane, i.Lane
		narrow.Choose(&small)
		narrow.Put(&small, least)
		wide.Choose(&large)
		wide.Put(&large, most)
	}
	return narrow.Length(), max(narrow.Length(), wide.Length())
}

// lanes sizes the tracks of a grid-lanes container, then packs the items along
// them. The tracks are columns that are filled downwards, or rows.
func (e *engine) lanes(f *Fragment, w, h unit) unit {
	b := f.Box
	c, upright := b.Style, b.Style.RowLanes()
	axis, l, between, gap := w, limits{0, endless}, b.gap(0, w), b.gap(1, h)
	// Everything is placed from the start of a line, which is on the right of
	// a right-to-left container, and turned round at the end.
	before, after := 3, 1
	sideways := func(mode string) string { return mode }
	if c.RTL {
		before, after, sideways = 1, 3, alignment.Mirror
	}
	content := sideways(c.Justify)
	if c.Lanes.TrackReverse && !upright {
		content = flowed(content)
	}
	if upright {
		axis, l, between, gap, content = h, limits{f.least, f.most}, gap, between, c.AlignContent
		if c.Lanes.TrackReverse {
			content = flowed(content)
		}
	}
	first := func(k *Box) input {
		in := space(w)
		in.shrink = true
		return in
	}
	need := func(items []laneItem, s *scale) [][]gridtrack.Claim {
		e.adoptLanes(b, items, s, between)
		if !upright {
			return e.columnNeeds(items)
		}
		out := make([][]gridtrack.Claim, len(items))
		for n := range items {
			i := &items[n]
			i.in = first(i.box)
			i.frag = e.layout(i.box, i.in)
			mode := itemAlignment(i.box, c.AlignItems)
			out[n] = rowAsks(i.frag, i.Span, i.Placed, mode, w)
			i.asks = rowAsks(i.frag, i.Span, true, mode, w)
			// In a known height, one that scrolls or has its own minimum can be
			// shorter than its content.
			if k := i.box.Style; h >= 0 && i.box.sub[1] == nil && !i.box.Replaced && !i.box.Control && (automatic(k.Height) || k.Height.DependsOnBase()) && (k.ScrollsY() || !automatic(k.MinHeight)) {
				least := i.frag.least + used(i.box, w).inner(0, 2) + i.frag.Margin[0] + i.frag.Margin[2]
				for _, asks := range [][]gridtrack.Claim{out[n], i.asks} {
					for j := range asks {
						asks[j].Min = min(asks[j].Min, least)
					}
				}
			}
		}
		return out
	}
	tracks, items, along := arrangeLanes(b, axis, l, between, need)
	e.adoptLanes(b, items, &along, between)
	given := f.given(0)
	if upright {
		given = f.given(1)
	}
	var claims []gridtrack.Claim
	if given == nil && slices.ContainsFunc(tracks, func(t styles.Track) bool {
		return upright || gridtrack.ContentMinimum(t) || !t.Fixed.Set && (!t.Min.Set || !t.Flex)
	}) {
		needs := need(items, &along)
		if upright && b.sub[1] != nil {
			f.sub.asks = laneClaims(items, len(tracks), needs)
			return 0
		}
		if upright {
			needs = shareRows(items, needs)
		}
		claims = laneClaims(items, len(tracks), needs)
	}
	lo, sizes := gridtrack.Bounds(tracks, claims, axis, between)
	total := func() unit {
		sum := between * unit(max(0, len(tracks)-1))
		for _, v := range sizes {
			sum += v
		}
		return sum
	}
	known, bottom := axis >= 0, unit(-1)
	// A height that comes from a ratio grows to hold the content.
	grows := b.ratio() > 0 && !set(c.Height) && !set(c.MinHeight) && !c.ClipY
	if upright && known && grows {
		axis = max(axis, min(total(), f.most))
	}
	if !known {
		axis = max(f.least, min(total(), f.most))
		if follow(tracks, c.RowGap) {
			between = resolve(c.RowGap, axis)
			lo, sizes = gridtrack.Bounds(tracks, claims, axis, between)
			known, bottom = true, axis // tracks that come out taller go past the end
		}
	}
	if known || axis != total() || slices.ContainsFunc(tracks, func(t styles.Track) bool { return t.Flex }) {
		sizes = gridtrack.Fit(tracks, lo, sizes, axis, between, alignment.Stretched(content))
	}
	along.from, along.size = alignment.Starts(sizes, axis, between, content), sizes
	if given != nil {
		along.from, along.size, sizes = given.from, given.size, given.size
	}

	area := func(i *laneItem) (from, size unit) {
		last := i.At + i.Span - 1
		return along.from[i.At], max(0, along.from[last]+sizes[last]-along.from[i.At])
	}
	rises, falls := make([]alignment.Baseline, len(tracks)), make([]alignment.Baseline, len(tracks))
	if given != nil && upright {
		rises, falls = given.firsts, given.lasts
	}
	// hand gives a subgrid the tracks it covers.
	hand := func(i *laneItem) {
		side := 0
		if upright {
			side = 1
		}
		if i.box.sub[side] != nil {
			i.in.sub = &subgrid{}
			last := i.At + i.Span
			i.in.sub.axis[side] = i.box.hand(side, along.from[i.At:last], sizes[i.At:last], rises[i.At:last], falls[i.At:last], used(i.box, i.in.avail))
		}
	}
	p := newPacker(c, len(tracks), sizes, gap, between, axis)
	for n := range items {
		i := &items[n]
		p.Choose(&i.Lane)
		_, size := area(i)
		if !upright {
			i.in = e.inColumn(i.box, size, justified(i.box, c.JustifyItems))
			i.in.height = h
			hand(i)
			i.frag = e.layout(i.box, i.in)
			p.Put(&i.Lane, i.frag.Size.Y+i.frag.Margin[0]+i.frag.Margin[2])
			continue
		}
		i.in = first(i.box)
		if i.in.height = size; i.box.fillsRow(itemAlignment(i.box, c.AlignItems)) {
			i.in.forceH = i.box.stretchedHeight(size, used(i.box, w))
		}
		hand(i)
		i.frag = e.layout(i.box, i.in)
		p.Put(&i.Lane, i.frag.Size.X+i.frag.Margin[1]+i.frag.Margin[3])
	}

	// All that was packed is aligned as one, and each item in the space left
	// after it.
	length, room, mode := p.Length(), h, c.AlignContent
	if upright {
		room, mode = w, sideways(c.Justify)
	} else if h < 0 {
		room = max(f.least, min(length, f.most))
	} else if grows {
		room = max(room, min(length, f.most))
	}
	if alignment.Stretched(mode) {
		length = max(length, room) // the last items reach the end
	}
	backwards := c.Lanes.FillReverse
	turn := func(mode string, spare unit) string {
		if backwards {
			if strings.HasPrefix(mode, "safe ") && spare < 0 {
				return "end"
			}
			return alignment.ReverseMain(mode, 1)
		}
		return mode
	}
	tracked := func(mode string) string {
		if c.Lanes.TrackReverse {
			return flowed(mode)
		}
		return mode
	}
	from := alignment.Start(turn(mode, room-length), room-length)
	stack := scale{names: make([][]string, 2), kept: []int{0, 1}, from: []unit{from}, size: []unit{length}}
	if upright && given == nil {
		for _, i := range items {
			asks := i.asks
			if i.box.sub[1] == nil {
				asks = rowAsks(i.frag, i.Span, true, itemAlignment(i.box, c.AlignItems), w)
			}
			for _, a := range asks {
				a.At += i.At
				a.Join(rises, falls)
			}
		}
		// The baselines in a subgrid move with those around it.
		for n := range items {
			if i := &items[n]; i.box.sub[1] != nil {
				hand(i)
				i.frag = e.layout(i.box, i.in)
			}
		}
	}
	for n := range items {
		i := &items[n]
		spare, k := p.Spare(&i.Lane, length), i.box.Style
		cross, size := area(i)
		across, down := sideways(justified(i.box, c.JustifyItems)), itemAlignment(i.box, c.AlignItems)
		self := down
		if upright {
			self = across
		}
		if self == "stretch" && spare > 0 {
			again, u := i.in, used(i.box, i.in.avail)
			if upright && automatic(k.Width) && !k.Margin[1].Auto && !k.Margin[3].Auto {
				least, most := e.widths(i.box, u, w)
				again.forceW = max(least, min(most, i.frag.Size.X+spare))
			} else if !upright && automatic(k.Height) && !k.Margin[0].Auto && !k.Margin[2].Auto {
				again.forceH = i.box.stretchedHeight(i.Size+spare, u)
			}
			if again != i.in {
				e.Relayouts++
				i.frag = e.layout(i.box, again)
				grown := i.frag.Size.Y + i.frag.Margin[0] + i.frag.Margin[2]
				if upright {
					grown = i.frag.Size.X + i.frag.Margin[1] + i.frag.Margin[3]
				}
				spare -= grown - i.Size
				i.Size = grown
			}
		}
		at := from + i.Start
		if backwards {
			at = from + length - i.Start - i.Size - spare
		}
		m := i.frag.Margin
		pos := pt(cross+m[before], at+m[0])
		if upright {
			pos = pt(at+m[before], cross+m[0])
			pos.X += crossOffset(i.box, turn(across, spare), spare, before, after)
			spare := size - i.frag.Size.Y - m[0] - m[2]
			if base, ok := onBaseline(i.frag, down); !ok {
				pos.Y += crossOffset(i.box, tracked(down), spare, 0, 2)
			} else if down == "baseline" {
				pos.Y += rises[i.At].Rise - base
			} else {
				pos.Y += spare - (falls[i.At+i.Span-1].Drop - (m[0] + i.frag.Size.Y + m[2] - base))
			}
		} else {
			pos.Y += crossOffset(i.box, turn(down, spare), spare, 0, 2)
			if spare := size - i.frag.Size.X - m[1] - m[3]; !k.Margin[3].Auto {
				pos.X += crossOffset(i.box, tracked(across), spare, before, after)
			} else if c.RTL {
				pos.X = cross + size - m[3] - i.frag.Size.X // the left margin took its share
			}
		}
		if c.RTL {
			pos.X = w - pos.X - i.frag.Size.X
		}
		i.frag.Pos = pos
		f.Children = append(f.Children, i.frag)
	}
	if columns := &along; c.RTL {
		if upright {
			columns = &stack
		}
		columns.from = slices.Clone(columns.from)
		for k, v := range columns.from {
			columns.from[k] = w - v - columns.size[k]
		}
	}
	stack.lead = laneBaselines(items, len(tracks), upright, backwards, c.AlignItems)
	if upright {
		along.lead = stack.lead
		f.Columns, f.Rows = &stack, &along
		if bottom < 0 {
			for k, v := range sizes {
				bottom = max(bottom, along.from[k]+v)
			}
		}
		return max(0, bottom)
	}
	f.Columns, f.Rows = &along, &stack
	return p.Length()
}

// shareRows makes room for items that are lined up on their baselines. Any of
// those without a place could share a row.
func shareRows(items []laneItem, needs [][]gridtrack.Claim) [][]gridtrack.Claim {
	var any [3]alignment.Baseline
	named := map[[2]int]alignment.Baseline{}
	key := func(n int, c gridtrack.Claim) [2]int { return [2]int{c.Side, items[n].At + c.BaselineTrack()} }
	for n, asks := range needs {
		for _, c := range asks {
			if !items[n].Placed {
				any[c.Side].Join(c.Baseline, c.Max)
				continue
			}
			s := named[key(n, c)]
			s.Join(c.Baseline, c.Max)
			named[key(n, c)] = s
		}
	}
	out := make([][]gridtrack.Claim, len(needs))
	for n, asks := range needs {
		for _, c := range asks {
			s := any[c.Side]
			if items[n].Placed {
				own := named[key(n, c)]
				s = alignment.Baseline{Rise: max(s.Rise, own.Rise), Drop: max(s.Drop, own.Drop)}
			}
			out[n] = append(out[n], c.Push(s))
		}
	}
	return out
}

// laneBaselines returns the items that a container takes its first and last
// baselines from: the highest of those that begin its columns and the lowest
// of those that end them, or one in its first and last rows. One with no text of
// its own is used only if they all are.
func laneBaselines(items []laneItem, tracks int, upright, backwards bool, align string) (lead [2]*Fragment) {
	if len(items) == 0 {
		return lead
	}
	if upright {
		for side := range lead {
			var best *laneItem
			// The first row with any item in it, or the last.
			row := func(i *laneItem) int {
				if side == 0 {
					return i.At
				}
				return -i.At - i.Span
			}
			better := func(i *laneItem) bool {
				if best == nil || row(i) != row(best) {
					return best == nil || row(i) < row(best)
				}
				_, lined := onBaseline(i.frag, itemAlignment(i.box, align))
				_, was := onBaseline(best.frag, itemAlignment(best.box, align))
				if lined != was {
					return lined
				}
				return !lined && (side == 0 && i.Start < best.Start || side == 1 && i.Start > best.Start)
			}
			for n := range items {
				if better(&items[n]) {
					best = &items[n]
				}
			}
			if best != nil {
				lead[side] = best.frag
			}
		}
		return lead
	}
	ends := [2][]*laneItem{make([]*laneItem, tracks), make([]*laneItem, tracks)}
	for n := range items {
		i := &items[n]
		for k := i.At; k < i.At+i.Span; k++ {
			if o := ends[0][k]; o == nil || i.Start < o.Start {
				ends[0][k] = i
			}
			if o := ends[1][k]; o == nil || i.Start >= o.Start {
				ends[1][k] = i
			}
		}
	}
	if backwards {
		ends[0], ends[1] = ends[1], ends[0]
	}
	for side := range lead {
		var best unit
		own := func(i *laneItem) bool {
			if i == nil {
				return false
			}
			_, ok := i.frag.firstBaseline()
			return ok && !i.box.Replaced
		}
		some := slices.ContainsFunc(ends[side], own)
		for _, i := range ends[side] {
			if i == nil || some && !own(i) {
				continue
			}
			y := i.frag.Pos.Y + i.frag.itemBaseline(side == 1)
			if lead[side] == nil || side == 0 && y < best || side == 1 && y > best {
				lead[side], best = i.frag, y
			}
		}
	}
	return lead
}
