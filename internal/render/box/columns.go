package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/box/columns"
	"github.com/elsebrowser/else/internal/render/decoration"
)

// columned reports whether a box splits its content into columns.
func (b *Box) columned() bool {
	return b.Node != nil && (b.Format == Flow || b.Format == Lines) && !b.Replaced && !b.Control && (b.Style.ColumnCount > 0 || set(b.Style.ColumnWidth) || set(b.Style.ColumnHeight))
}

func columnGap(b *Box, w unit) unit {
	if g := b.Style.ColumnGap; g.Set {
		return resolve(g, w)
	}
	return units(b.Style.Size)
}

// columnWidth returns the width of each column, how many there are, and how
// far apart they start.
func columnWidth(b *Box, w unit) (each unit, n int, step unit) {
	c := b.Style
	width := unit(0)
	if set(c.ColumnWidth) {
		width = max(px(1), resolve(c.ColumnWidth, 0))
	}
	return columns.Width(w, columnGap(b, w), width, c.ColumnCount)
}

// columnContent turns the intrinsic widths of one column into those of all.
func columnContent(b *Box, lo, hi unit) (unit, unit) {
	c := b.Style
	if set(c.ColumnWidth) {
		w := resolve(c.ColumnWidth, 0)
		lo, hi = min(lo, w), w
	}
	if n := unit(c.ColumnCount); n > 0 {
		gaps := columnGap(b, 0) * (n - 1)
		// With a width as well, there can be fewer columns.
		if !set(c.ColumnWidth) {
			lo = lo*n + gaps
		}
		hi = hi*n + gaps
	}
	return lo, hi
}

// mostColumns limits how many columns content can overflow into.
const mostColumns = resource.MaxColumns

// row is one row of columns, above or below a box that goes across them all.
type row struct {
	pushed bool
	pieces []*Fragment
	rest   *Fragment // what comes after, if it starts with such a box
	more   *Fragment // what a set number of columns didn't hold
	used   unit      // the height of the tallest
	past   unit      // how much more room would change where one ends
	bad    bool      // something is too tall, or breaks where it shouldn't
	stuck  bool      // the first thing is too tall
	cost   int       // of the worst place a column ends
}

// pour fills columns of some height until the content runs out or a box goes
// across them. outs says whether positioned boxes go on into more columns.
// Content goes on into as many columns as it takes, unless stop is how many
// there are to fill. later says that what is too tall for one of those may fit
// where the rest goes, so is left for it. A trial is only to learn how it goes.
func pour(rest *Fragment, height unit, outs bool, stop int, later, trial bool) row {
	r := row{past: endless}
	c := &cutter{outs: outs, trial: trial}
	for {
		s := rest.choose(height)
		r.used = max(r.used, s.used)
		if r.past = min(r.past, s.short); s.over {
			r.past = min(r.past, s.past)
		}
		var head, tail *Fragment
		switch full := stop == 0 && len(r.pieces) >= mostColumns-1; {
		case s.found && s.best.span:
			r.bad = r.bad || s.over || s.short < endless
			head, r.rest = c.split(rest, s.best, s.best.at, true)
		case s.cuts() && !full:
			// An outer break can keep the next block intact. Only defer
			// it after making progress in this fragment.
			if later && len(r.pieces) > 0 && (s.late || s.best.cost > r.cost) && !s.best.forced {
				// A block already split across these columns still paints
				// its open decoration in the unused columns of the row.
				if !trial && !s.late && stop <= mostColumns {
					if blank := rest.emptyContinuation(height); blank != nil {
						for len(r.pieces) < stop {
							r.pieces = append(r.pieces, blank)
						}
					}
				}
				r.more = rest
				return r
			}
			r.bad = r.bad || s.late || s.best.cost > 0
			r.stuck, r.cost = r.stuck || s.late && len(r.pieces) == 0, max(r.cost, s.best.cost)
			room := height
			if s.late {
				room = max(room, s.far)
			}
			head, tail = c.split(rest, s.best, room, true)
		case !full && !s.over && (s.side || rest.extent() > height || outs && rest.outer() > height):
			head, tail = c.split(rest, breakpoint{at: endless}, height, true)
			if tail != nil && len(tail.Children) == 0 && s.side {
				tail = nil
			} else if tail == nil || !s.side && max(tail.extent(), tail.outer()) >= max(rest.extent(), rest.outer()) || len(tail.Children) == 0 {
				head, tail = rest, nil
			}
		default:
			if s.over && later && len(r.pieces) > 0 {
				r.more = rest
				return r
			}
			r.bad = r.bad || s.over
			r.stuck = r.stuck || s.over && len(r.pieces) == 0
			head = rest
		}
		r.pushed = c.pushed
		r.pieces = append(r.pieces, head)
		if tail == nil {
			r.bad = r.bad || c.tooTall
			return r
		}
		if rest = tail; len(r.pieces) == stop {
			r.more = tail
			return r
		}
	}
}

// emptyContinuation retains only blocks that straddle a skipped column.
func (f *Fragment) emptyContinuation(height unit) *Fragment {
	var children []*Fragment
	for _, k := range f.Children {
		if k.part != nil && k.part.top && !k.Box.Out && !floated(k.Box) {
			if child := k.emptyContinuation(height); child != nil {
				children = append(children, child)
			}
		}
	}
	if len(children) == 0 && f.part == nil {
		return nil
	}
	k := &Fragment{Box: f.Box, Pos: f.Pos, Size: f.Size, Border: f.Border, Pad: f.Pad, Children: children}
	k.Size.Y = height
	if f.part != nil {
		part := *f.part
		part.bottom = true
		k.part = &part
		k.Border[2], k.Pad[2] = 0, 0
	}
	return k
}

// level returns the least height that fits content into n columns, or into
// more if there are breaks that force them.
func level(rest *Fragment, n int, tall unit) unit {
	n = max(n, len(pour(rest, tall, false, 0, false, true).pieces))
	lo, hi := unit(1), tall
	for _, k := range rest.Children {
		if k.Box.Node == nil && k.Box.Format == Lines {
			for _, child := range k.Children {
				if floated(child.Box) && child.solid() {
					lo = max(lo, child.Size.Y+child.Margin[0]+child.Margin[2])
				}
			}
		}
	}
	return columns.Balance(lo, hi, func(h unit) (bool, unit) {
		r := pour(rest, h, false, 0, false, true)
		if len(r.pieces) <= n && !r.bad {
			return true, r.used
		}
		if r.past < endless {
			return false, r.past
		}
		return false, 1
	})
}

// raise returns the least height, from one to another, at which the positioned
// boxes in content don't run on into more than n columns.
func raise(rest *Fragment, n int, lo, hi unit) unit {
	if len(pour(rest, max(1, lo), true, 0, false, true).pieces) <= n {
		return lo
	}
	return columns.Balance(lo, hi, func(h unit) (bool, unit) {
		if len(pour(rest, max(1, h), true, 0, false, true).pieces) <= n {
			return true, h
		}
		return false, 1 // How much more it needs isn't known.
	})
}

// Spanners sit outside the fixed block size of their containing block.
// Give each run of ordinary children only the remaining block size,
// while keeping space for any overflow before the next spanner.
func (f *Fragment) splitSpanners(k *Fragment) (unit, bool) {
	if !k.hard || k.cols != nil || !k.flows() || len(k.Pending) > 0 || len(k.Fixed) > 0 || len(k.Lines) > 0 {
		return 0, false
	}
	start := 0
	from, used, added := unit(0), unit(0), unit(0)
	piece := func(end int, height unit) {
		part := *k
		part.Pos.Y += from
		part.Size.Y = height
		if !k.Box.Style.Cloned {
			part.part = &slice{top: start > 0, bottom: end < len(k.Children), whole: height, pad: k.Pad}
			if part.part.top {
				part.Border[0], part.Pad[0], part.Margin[0] = 0, 0, 0
			}
			if part.part.bottom {
				part.Border[2], part.Pad[2], part.Margin[2] = 0, 0, 0
			}
		}
		if end < len(k.Children) && k.Children[end].Pos.Y-from > height {
			part.Size.Y = k.Children[end].Pos.Y - from
			part.hard = false
			if part.part == nil {
				part.part = &slice{whole: height, pad: k.Pad}
			}
			part.part.spanLimit = height + 1
		}
		part.tall = part.Size.Y
		part.Children = slices.Clone(k.Children[start:end])
		for i, c := range part.Children {
			v := *c
			v.Pos.Y -= from
			part.Children[i] = &v
		}
		f.Children = append(f.Children, &part)
	}
	for i, c := range k.Children {
		if !c.Box.spans() {
			continue
		}
		extent := max(0, c.Pos.Y-from)
		take := min(extent, k.Size.Y-used)
		if i > start || take > 0 {
			piece(i, take)
		}
		span := *c
		span.Pos.Y += k.Pos.Y
		f.Children = append(f.Children, &span)
		used += take
		added += extent - take + c.Size.Y
		from = c.Pos.Y + c.Size.Y
		start = i + 1
	}
	if start == 0 {
		return 0, false
	}
	if start < len(k.Children) || used < k.Size.Y {
		piece(len(k.Children), k.Size.Y-used)
	}
	return added, true
}

// fillColumns moves content laid out in one tall column into n columns and
// returns their height. They are as short as they can be, unless column-fill
// says to fill each in turn. Content that passes the height the box has or can
// grow to takes more columns, to the side.
func fillColumns(f *Fragment, n int, step, gap, width, tall, height unit) unit {
	// Content goes on to the next column whatever the box itself does.
	strip, style := *f.Box, *f.Box.Style
	style.ColumnCount, style.ColumnWidth, style.ColumnHeight = 0, styles.Length{}, styles.Length{}
	style.ClipX, style.ClipY, style.Unbroken, style.Within = false, false, false, 0
	strip.Style, strip.Legend, strip.cache = &style, nil, nil
	rest := &Fragment{Box: &strip, columnTrim: f.columnTrim, floatRoot: true, Size: pt(step-gap, tall), tall: tall, Children: f.Children, Lines: f.Lines, Inlines: f.Inlines, Pending: f.Pending}
	// Round each column origin from the full progression, so fractional
	// gaps and widths do not accumulate error over many columns.
	g := pixels(gap)
	if l := f.Box.Style.ColumnGap; l.Set {
		g = l.Evaluate(pixels(width))
	}
	progression := max(g, (pixels(width)+g)/float64(n))
	f.cols = &refill{progression: progression, strip: rest, n: n, step: step, gap: gap, height: height}
	y, _ := f.fill(rest, n, step, gap, height, endless, false)
	return y
}

// refill is what it takes to fill the columns of a box again, as is done when
// the box is itself cut between columns.
type refill struct {
	overflow    bool // a row required more columns than the container allows
	progression float64
	consumed    unit      // height of the first row already in earlier outer columns
	strip       *Fragment // what is in them, in one tall column
	n           int
	step, gap   unit
	height      unit  // of the box inside, or -1 if it follows from them
	origin      point // where they are in the box
	least       unit  // the least height for what they start with, once found
	tried       map[trial][2]*Fragment
}

// trial is what cutting a box with columns depends on, besides what is in it.
type trial struct {
	room, least, most   unit
	size                point
	margin, border, pad [4]unit
	part                *slice
}

// fill puts content into the columns of a fragment, which has nothing in it,
// and returns their height. If the box has only some room, as it is in a column
// itself, it also returns what its columns didn't hold.
func (f *Fragment) fill(rest *Fragment, n int, step, gap, height, room unit, trial bool) (unit, *Fragment) {
	f.Children, f.Lines, f.Inlines, f.Pending, f.rules = nil, nil, nil, nil, nil
	f.columnAreas = nil
	limit := height
	if limit < 0 {
		limit = f.most
	}
	stop := 0
	if room < limit {
		limit, stop = room, n
	}
	// Columns of a set height go on in rows, one below another.
	c := f.Box.Style
	each, wrap := unit(-1), c.ColumnWrap == "wrap"
	paged := c.PageHeight > 0 && height < 0 && room == endless
	if paged {
		each, wrap = px(c.PageHeight), true
	} else if set(c.ColumnHeight) {
		each, wrap = resolve(c.ColumnHeight, 0), c.ColumnWrap != "nowrap"
	} else if wrap {
		each = height
	}
	autoRows := wrap && each < 0
	wrap = wrap && each >= 0
	pitch := unit(0) // from one row to the next
	if wrap {
		if pitch = each; c.RowGap.Set && !paged {
			pitch += resolve(c.RowGap, 0)
		}
	}
	offset := f.cols.consumed
	// A row of columns starts where one is due, and so does a box across them.
	due := func(y unit) unit {
		if pitch > 0 && (y+offset)%pitch != 0 {
			y += pitch - (y+offset)%pitch
		}
		return y
	}
	column := func(i int) unit {
		if c.RTL {
			i = n - 1 - i
		}
		return units(float64(i) * f.cols.progression)
	}
	rule := -gap // where the first column is, and the gap before each
	if f.Box.Style.RTL {
		rule, step = step-gap, -step
	}
	y, margin := unit(0), strut{}
	var above *Box // the box across the columns that is just above
	for {
		s := &scan{room: endless, end: endless, spans: true}
		s.inside(rest, 0, 0)
		span := s.found && s.best.span
		if stop > 0 && y+margin.sum() >= limit && len(rest.Children)+len(rest.Lines) > 0 {
			return y, rest
		}
		// Leave a partial row for the next outer column when a whole
		// row can fit there. At the top a tall row has to fragment.
		if wrap && stop > 0 && y > 0 && pitch > 0 && (y+offset)%pitch == 0 && y+each > limit {
			return y, rest
		}
		if span && s.best.at <= 0 {
			wholeBeforeSpan := rest
			var across *Fragment
			across, rest = rest.pop()
			if above != nil && above.Parent != across.Box.Parent {
				y, margin = y+margin.sum(), strut{}
			}
			// A spanner may share the current row with balanced columns.
			// Move it only if it cannot fit the remaining block space.
			if pitch > 0 && (y+offset)%pitch != 0 && (y+offset)%pitch+margin.with(across.Margin[0]).sum()+across.Size.Y > each {
				if stop > 0 && due(y)+each > limit {
					return y, wholeBeforeSpan
				}
				y = due(y)
			}
			top := y + margin.with(across.Margin[0]).sum()
			if stop > 0 && y > 0 && top >= limit {
				return y, wholeBeforeSpan
			}
			if stop > 0 && top+across.Size.Y > limit && limit > top {
				if top > 0 && (across.Box.Style.Unbroken || wrap) {
					return y, wholeBeforeSpan
				}
				// A spanner is indivisible in its own multicolumn container,
				// but may continue in the next column of an outer container.
				avail := limit - top
				cut := across.choose(avail)
				if cut.cuts() && !cut.late {
					head, tail := (&cutter{trial: trial}).split(across, cut.best, avail, true)
					if tail != nil {
						head.Pos = pt(head.Margin[3], top)
						f.Children = append(f.Children, head)
						return limit, rest.prependSpan(tail)
					}
				}
				if y > 0 {
					return y, wholeBeforeSpan
				}
			}
			y = top
			across.Pos = pt(across.Margin[3], y)
			y += across.Size.Y
			margin, above = strut{}.with(across.Margin[2]), across.Box
			f.Children = append(f.Children, across)
			continue
		}
		y += margin.sum()
		if pitch > 0 && (y+offset)%pitch >= each {
			y = due(y)
		}
		margin, above = strut{}, nil
		end := rest.extent()
		var after *Fragment
		if span {
			end = s.best.at
			// Balance positioned descendants with their containing block.
			// A following spanner must not pick up their overflow.
			if height < 0 && each < 0 && stop == 0 && rest.outer() > 0 {
				if i := slices.Index(rest.Children, s.best.next); i > 0 {
					before := *rest
					before.Children = rest.Children[:i]
					before.Size.Y, before.tall = end, end
					if before.outer() > 0 {
						_, after = (&cutter{trial: trial}).split(rest, s.best, end, true)
						rest = &before
					}
				}
			}
		}
		room := endless
		if limit < endless {
			room = max(px(1), limit-y)
			if wrap && stop == 0 && y >= limit {
				room = each
			}
		}
		available := each
		if pitch > 0 && each > 0 {
			available -= (y + offset) % pitch
		}
		size := end
		if end > 0 && (span || !f.Box.Style.FillAuto) {
			// Boxes in columns that are in columns try many heights for the
			// same content, which is the same each time.
			if known := f.cols; known.strip != rest {
				size = level(rest, n, end)
			} else {
				if known.least == 0 {
					known.least = level(rest, n, end)
				}
				size = known.least
			}
		} else if height >= 0 && (end > 0 || !span && rest.outer() > 0) {
			// Positioned descendants can be the only content in a column.
			// They still have the full column height available.
			size = room
		}
		follows := height < 0 && each < 0 // their height follows from what is in them
		least := unit(0)                  // that the positioned boxes need
		if far := rest.outer(); follows && (!span || after != nil) && far > size {
			if least = raise(rest, n, max(size, min(far, rest.firm(false))), far); least > size {
				size = least
			}
		}
		size = min(size, room)
		row := unit(-1) // the height of the row, if what is in it doesn't say
		if each >= 0 {
			if size, row = min(size, available), available; f.Box.Style.FillAuto && !span {
				size = min(available, room)
			}
		}
		// The last printed row ends with its content, leaving room
		// for subsequent flow on the same page.
		if paged && !span {
			size = min(size, end)
			row = size
		}
		count := stop
		if wrap || autoRows {
			count = n
		}
		// An empty column still consumes a pixel of flowing content.
		minFlow := unit(1)
		if each == 0 {
			minFlow = px(1)
		}
		// A continuation already at the top of a fresh outer column
		// cannot gain room by deferring a monolithic child again.
		r := pour(rest, max(minFlow, size), true, count, stop > 0 && (f.part == nil || y > 0), trial)
		if stop > 0 && y > 0 && r.stuck {
			return y, rest
		}
		if used := max(r.used, least); autoRows && r.more != nil && used > 0 {
			size = used
		} else if wrap && !c.FillAuto && used > 0 && used < size && r.more != nil && !r.bad {
			// Forced breaks can finish a row well before its height limit.
			r = pour(rest, used, true, count, stop > 0, trial)
		} else if follows && !r.bad && used < size && !span && r.more == nil {
			size = used
			r = pour(rest, max(1, size), true, count, stop > 0, trial)
		}
		if stop == 0 && height < 0 && each < 0 && len(r.pieces) > n {
			f.cols.overflow = true
		}
		if after != nil {
			r.rest = after
		}
		if wrap && r.rest != nil {
			row = size
		}
		for i, piece := range r.pieces {
			if r.pushed {
				piece = piece.fitFloats(&floats{}, point{})
			}
			x := column(i)
			f.absorb(piece, pt(x, y))
			if c.ColumnSnap != nil && !trial {
				f.columnAreas = append(f.columnAreas, box(x, y, x+max(step, -step)-gap, y+max(size, row)))
			}
			if i > 0 && f.Box.ruled() {
				x := column(i) + rule
				tall := max(size, row)
				if height >= 0 && r.rest == nil {
					tall = max(size, room)
				}
				f.rules = append(f.rules, box(x, y, x+gap, y+tall))
			}
		}
		start := y
		if y += max(size, row); r.more != nil {
			if autoRows && stop == 0 {
				y += resolve(c.RowGap, 0)
				rest = r.more
				continue
			}
			if !wrap || stop > 0 && due(y) >= limit {
				return y, r.more
			}
			y, rest = max(y, start+available+(pitch-each)), r.more
			continue
		}
		if r.rest == nil {
			break
		}
		rest = r.rest
	}
	if trial {
		return y, nil
	}
	whole := map[*Box]unit{}
	f.parts(func(k *Fragment) {
		whole[k.Box] = max(whole[k.Box], k.part.before+k.Size.Y)
	})
	f.parts(func(k *Fragment) { k.part.whole = whole[k.Box] })
	return y, nil
}

// prependSpan returns the remaining flow after a column break within a
// spanner. The original strip can be reused for balancing trials.
func (f *Fragment) prependSpan(tail *Fragment) *Fragment {
	next := *f
	tail.Pos.Y = 0
	next.Children = make([]*Fragment, 1, len(f.Children)+1)
	next.Children[0] = tail
	for _, k := range f.Children {
		v := *k
		v.Pos.Y += tail.Size.Y
		next.Children = append(next.Children, &v)
	}
	next.Size.Y += tail.Size.Y
	next.tall += tail.Size.Y
	next.Pending = slices.Clone(f.Pending)
	for i := range next.Pending {
		next.Pending[i].at.Y += tail.Size.Y
	}
	return &next
}

// Forced breaks can exhaust an inner set of columns without
// exceeding its height. Continue those columns in the outer flow.
func (f *Fragment) extraColumns() bool {
	return f.cols != nil && f.cols.overflow
}

// recolumn cuts a box with columns that has some room, as it is in a column
// itself. Its columns are filled again, as tall as that leaves them, and the
// tail has what they don't hold.
func (f *Fragment) recolumn(room unit, trying bool) (head, tail *Fragment) {
	c := f.cols
	if trying {
		k := trial{room, f.least, f.most, f.Size, f.Margin, f.Border, f.Pad, f.part}
		if was, ok := c.tried[k]; ok {
			if was[1] == nil {
				if was[0] != nil {
					h := *was[0]
					h.Pos = f.Pos
					return &h, nil
				}
				return f, nil
			}
			h, t := *was[0], *was[1]
			h.Pos, t.Pos = f.Pos, f.Pos
			return &h, &t
		}
		defer func() {
			if c.tried == nil {
				c.tried = map[trial][2]*Fragment{}
			}
			was := [2]*Fragment{}
			if tail != nil {
				h, t := *head, *tail // as the caller moves them
				was = [2]*Fragment{&h, &t}
			} else if head != f {
				h := *head
				was[0] = &h
			}
			c.tried[k] = was
		}()
	}
	h, t := *f, *f
	edges := [2]unit{c.origin.Y, f.Border[2] + f.Pad[2]}
	inside := room - edges[0]
	clone := f.Box.Style.Cloned
	if clone {
		inside -= edges[1]
	}
	inside = max(1, inside)
	_, more := h.fill(c.strip, c.n, c.step, c.gap, c.height, inside, trying)
	// Overflow from a completed spanner runs in parallel with the
	// following columns, consuming no height in the next fragment.
	var overflow []*Fragment
	for i, k := range h.Children {
		remaining := inside - k.Pos.Y
		if !k.Box.spans() || remaining <= 0 || k.Size.Y > remaining || k.extent() <= remaining {
			continue
		}
		cut := k.choose(remaining)
		if !cut.cuts() || cut.late {
			continue
		}
		a, z := (&cutter{trial: trying}).split(k, cut.best, remaining, true)
		if z == nil {
			continue
		}
		h.Children[i] = a
		z.Pos.Y, z.Size.Y = 0, 0
		overflow = append(overflow, z)
	}
	if len(overflow) > 0 {
		if more == nil {
			more = &Fragment{Box: c.strip.Box}
		}
		continued := *more
		continued.Children = append(overflow, more.Children...)
		more = &continued
	}
	h.place(c.origin)
	if more == nil && c.height > inside {
		// Even with no more content, a definite block size continues in
		// later columns, carrying its background and decorations.
		more = &Fragment{Box: c.strip.Box}
	}
	if more == nil {
		// Only the new distribution fits when an outer constraint
		// forces a break that unconstrained balancing could avoid.
		if f.Size.Y > room && c.height < 0 {
			h.Size.Y = room
			return &h, nil
		}
		return f, nil // they hold it all as they are
	}
	left, most := unit(-1), f.most
	if c.height >= 0 {
		left = max(0, c.height-inside)
	}
	if most < endless {
		most = max(0, most-inside)
	}
	t.most, t.least = most, max(0, f.least-inside)
	origin := pt(c.origin.X, 0)
	if clone {
		origin = c.origin
	}
	t.cols = &refill{progression: c.progression, strip: more, n: c.n, step: c.step, gap: c.gap, height: left, origin: origin}
	if s := f.Box.Style; s.ColumnWrap != "nowrap" && set(s.ColumnHeight) {
		if row := resolve(s.ColumnHeight, 0); row > inside+c.consumed {
			t.cols.consumed = c.consumed + inside
		}
	}
	y, _ := t.fill(more, c.n, c.step, c.gap, left, endless, trying)
	t.place(origin)
	if left >= 0 {
		y = left
	}
	h.Size.Y, t.Size.Y = room, max(t.least, min(y, most))+edges[1]+origin.Y
	h.cols = nil // it is as tall as its column
	was := slice{whole: f.Size.Y, pad: f.Pad, after: asks([]*Fragment{f}, false)}
	if f.part != nil {
		was = *f.part
	}
	upper, lower := was, was
	upper.bottom = true
	lower.before, lower.top = was.before+h.Size.Y, true
	h.part, t.part = &upper, &lower
	h.Margin[2], t.Margin[0] = 0, 0
	if !clone {
		h.Border[2], h.Pad[2] = 0, 0
		t.Border[0], t.Pad[0] = 0, 0
	}
	t.tall = y
	return &h, &t
}

// place moves what is in a box's columns to where they are in the box.
func (f *Fragment) place(by point) {
	for _, k := range f.Children {
		k.Pos = k.Pos.Add(by)
	}
	for i := range f.Pending {
		f.Pending[i].at = f.Pending[i].at.Add(by)
	}
	for i := range f.rules {
		f.rules[i] = f.rules[i].Add(by)
	}
	for i := range f.Lines {
		f.Lines[i].Top += by.Y
		f.Lines[i].Left += by.X
	}
	for i := range f.Inlines {
		f.Inlines[i].Rect = f.Inlines[i].Rect.Add(by)
	}
}

// parts visits the pieces of split boxes in a fragment.
func (f *Fragment) parts(visit func(*Fragment)) {
	for _, k := range f.Children {
		if k.part != nil {
			visit(k)
			k.parts(visit)
		}
	}
}

// absorb adds the contents of a column.
func (f *Fragment) absorb(piece *Fragment, by point) {
	for _, in := range piece.Inlines {
		in.Line += len(f.Lines)
		in.Rect = in.Rect.Add(by)
		f.Inlines = append(f.Inlines, in)
	}
	for _, l := range piece.Lines {
		l.Left, l.Top = l.Left+by.X, l.Top+by.Y
		f.Lines = append(f.Lines, l)
	}
	for _, p := range piece.Pending {
		p.at = p.at.Add(by)
		f.Pending = append(f.Pending, p)
	}
	for _, k := range piece.Children {
		kid := *k
		if kid.part != nil && kid.part.spanLimit > 0 {
			kid.Size.Y = min(kid.Size.Y, max(0, kid.part.spanLimit-1-kid.part.before))
		}
		kid.Pos = kid.Pos.Add(by)
		f.Children = append(f.Children, &kid)
	}
}

// pop takes out the box across the columns that content starts with. The rest
// moves up into its place.
func (f *Fragment) pop() (across, rest *Fragment) {
	out := *f
	out.Children = nil
	bottom := unit(0)
	for _, k := range f.Children {
		kid := *k
		if across != nil {
			if kid.Pos.Y >= bottom || !kid.Box.Out && !floated(kid.Box) {
				kid.Pos.Y -= across.Size.Y
			}
		} else if !k.Box.Out && !floated(k.Box) {
			if k.Box.spans() {
				across, bottom = &kid, k.Pos.Y+k.Size.Y
				continue
			}
			if !k.solid() && k.flows() && k.cols == nil {
				if found, left := k.pop(); found != nil {
					across, bottom, kid = found, k.Pos.Y+k.Size.Y, *left
				}
			}
		}
		out.Children = append(out.Children, &kid)
	}
	if across == nil {
		return nil, f
	}
	out.Pending = slices.Clone(f.Pending)
	for i := range out.Pending {
		if out.Pending[i].at.Y >= bottom {
			out.Pending[i].at.Y -= across.Size.Y
		}
	}
	if out.tall = max(0, f.tall-across.Size.Y); !f.hard {
		out.Size.Y = max(0, f.Size.Y-across.Size.Y)
	}
	return across, &out
}

// ruled reports whether a box has lines between its columns.
func (b *Box) ruled() bool { return b.Style.ColumnRule.Width() > 0 }

// rules paints the lines between columns, in the middle of the gaps.
func (p *painter) rules(k piece) {
	c := k.f.Box.Style
	if len(k.f.rules) == 0 || c.Invisible {
		return
	}
	side := 3
	if k.f.Box.verticalColumns() {
		side = 0
	}
	look := &styles.Computed{Inherited: c.Inherited}
	look.Borders[side] = c.ColumnRule
	width := c.ColumnRule.Width()
	for _, gap := range k.f.rules {
		area := snap(gap.Add(k.inner.at))
		if side == 0 {
			area.Min.Y += (area.Dy() - width) / 2
			area.Max.Y = area.Min.Y + width
		} else {
			area.Min.X += (area.Dx() - width) / 2
			area.Max.X = area.Min.X + width
		}
		var border [4]int
		border[side] = width
		for _, cmd := range decoration.Commands(k.f.Box.Node, look, decoration.Box{Bounds: area, Border: border}, nil) {
			p.emit(k.inner, cmd)
		}
	}
}

// lineEnd returns where the nth line of a block's content ends, counting
// those of the blocks inside it.
func (e *engine) lineEnd(f *Fragment, n int) (unit, bool) {
	y, _, ok := e.countLines(f, n, f.Box.trims(true))
	return y, ok
}

func (e *engine) countLines(f *Fragment, n int, trim bool) (y unit, left int, ok bool) {
	if n <= len(f.Lines) {
		l := f.Lines[n-1]
		_, after := e.trimEdges(f.Box, f.Lines[:n], false, trim)
		return l.Top + l.Height - after, 0, true
	}
	n -= len(f.Lines)
	for _, k := range f.Children {
		if k.Box.Out || independent(k.Box) {
			continue
		}
		edge := k.Border[2] + k.Pad[2]
		y, n, ok = e.countLines(k, n, k.Box.Style.TrimEnd || trim && edge == 0)
		if ok {
			return k.Pos.Y + y + edge, 0, true
		}
	}
	return 0, n, false
}

// fitFloats restores the space a pushed float left behind, and makes
// room for it alongside lines in the next column. A line's words stay
// together. Copy only changed fragments as layout can share them.
func (f *Fragment) fitFloats(fs *floats, at point) *Fragment {
	out := f
	for i, k := range f.Children {
		pos := at.Add(k.Pos)
		if floated(k.Box) && !k.Box.Out {
			m := k.Margin
			area := rect{Min: pos.Sub(pt(m[3], m[0])), Max: pos.Add(k.Size).Add(pt(m[1], m[2]))}
			fs.list = append(fs.list, placed{rect: area, left: k.Box.Style.Float == "left"})
			fs.list[len(fs.list)-1].wrap(k, f.Size.X-f.Border[1]-f.Border[3]-f.Pad[1]-f.Pad[3])
		}
		group := fs
		if k.floatRoot || k.Box.Out {
			group = &floats{}
		}
		if child := k.fitFloats(group, pos); child != k {
			if out == f {
				next := *f
				next.Children = slices.Clone(f.Children)
				out = &next
			}
			out.Children[i] = child
		}
	}
	if f.vertical || len(f.Lines) == 0 {
		return out
	}
	left := at.X + f.Border[3] + f.Pad[3]
	right := left + f.inside().X
	changed := false
	for i, l := range f.Lines {
		a, z := fs.span(left, right, at.Y+l.Top, l.Height, true)
		shift := l.floatShift(f.Box, a-left, right-z) - l.beside
		if shift != 0 {
			if !changed {
				changed = true
				next := *out
				next.Lines = slices.Clone(f.Lines)
				next.Inlines = slices.Clone(f.Inlines)
				out = &next
			}
			out.Lines[i].Left += shift
			out.Lines[i].beside += shift
		}
	}
	if changed {
		for i, in := range out.Inlines {
			shift := out.Lines[in.Line].Left - f.Lines[in.Line].Left
			out.Inlines[i].Rect = in.Rect.Add(pt(shift, 0))
		}
	}
	return out
}

func (l *Line) floatShift(b *Box, left, right unit) unit {
	switch how := b.alignment(l.last); {
	case how == "center":
		return (left - right) / 2
	case how == "right", how == "end" && !l.RTL, how != "left" && how != "end" && l.RTL:
		return -right
	}
	return left
}
