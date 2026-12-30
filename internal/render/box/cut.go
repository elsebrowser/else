package box

import (
	"cmp"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/decoration"
)

// A box that doesn't fit in what is left of a column is cut in two: the head stays
// and the tail goes on in the next column, where it can be cut again. What is
// laid out is never changed, as the cache can share it, so both are copies.

// slice says which piece of a split box a fragment is.
type slice struct {
	marker      bool         // this piece owns the list marker
	spanLimit   unit         // fixed block size before a spanner, plus one when present
	before      unit         // the height of the pieces before it
	whole       unit         // the height of them all
	top, bottom bool         // whether it is cut there
	pad         [4]unit      // of the whole box
	after       styles.Break // what it asks of the break after it, as what asked can be in an earlier piece
}

// continued reports whether a fragment is a later piece of a split box.
func (f *Fragment) continued() bool { return f.acrossTail || f.part != nil && f.part.top }

// What it costs to end a column somewhere. It ends at the last of the cheapest
// places that fit.
const (
	few     = 1 + iota // leaves fewer lines together than orphans or widows
	avoided            // a break property asks for none
	padded             // it parts the top edge of a box from its contents
)

// breakpoint is a place where a column can end.
type breakpoint struct {
	at     unit      // where the next column starts in the content
	next   *Fragment // the box it starts with, if it starts with a whole one
	cost   int
	forced bool
	span   bool // next goes across all the columns
}

// scan looks through content in order for where to end a column with some room.
type scan struct {
	room  unit
	end   unit // of the box being looked through, past which anything overflows it
	best  breakpoint
	found bool
	done  bool
	over  bool // something didn't fit
	late  bool // so the best place is after the first thing that was too tall
	spill bool // overflow continuing independently of its fixed-height box
	spans bool // look only for boxes across the columns
	past  unit // how much more room would let something else fit
	used  unit // how much room there is something in
	far   unit // where the first thing that was too tall ends
	short unit // how much more room would let a float fit
	side  bool // what overflows a box that fits has to be cut
	dear  int  // what it costs to cut that where the column ends
}

// choose finds where to cut the contents of a fragment that has some room.
func (f *Fragment) choose(room unit) *scan {
	s := &scan{room: room, end: endless, short: endless}
	s.inside(f, 0, 0)
	return s
}

// cuts reports whether the column has to end before the content does.
func (s *scan) cuts() bool { return s.found && (s.over || s.best.forced) }

// place notes content that goes down to some point.
func (s *scan) place(end unit) {
	end = min(end, s.end)
	switch {
	case s.done || s.over:
	case end > s.room:
		s.over, s.past, s.far, s.done = true, end-s.room, end, s.found
	default:
		s.used = max(s.used, end)
	}
}

// offer notes a place to break between two things.
func (s *scan) offer(b breakpoint) {
	if !b.forced && !b.span {
		b.cost = max(b.cost, s.dear) // what is beside it is cut there too
	}
	switch {
	case s.done || b.at > s.end || b.at == s.end && !b.forced && !b.span:
	case s.over:
		if b.at > 0 {
			s.best, s.found, s.late, s.done = b, true, true, true
		}
	case b.span || b.forced && !s.spans:
		s.best, s.found, s.done = b, true, true
	case b.at > 0 && (!s.found || b.cost <= s.best.cost):
		s.best, s.found = b, true
	}
}

// slack notes a stretch with nothing in it, such as padding or the rest of a
// height that is set. It can break anywhere, but not at its very start if that
// is the top of a box.
func (s *scan) slack(from, to unit, cost int, top bool) {
	to = min(to, s.end)
	switch {
	case s.done || to <= from:
	case s.over:
		s.offer(breakpoint{at: from, cost: cost})
	case to <= s.room:
		s.place(to)
	default:
		if s.room > from || !top {
			s.offer(breakpoint{at: s.room, cost: cost})
			s.used = max(s.used, s.room)
		}
		s.place(to)
		s.past = 1
	}
}

// box looks through a fragment whose border box is at y.
func (s *scan) box(f *Fragment, y unit, cost int) {
	bottom := y + f.Size.Y
	if s.done {
		return
	}
	if f.solid() {
		s.place(bottom)
		return
	}
	if f.Box.Style.Unbroken {
		cost = max(cost, avoided)
	}
	if f.hard && bottom <= s.room && !s.spans {
		on, cost := f.runsOn(s.room - y)
		s.side, s.dear = s.side || on, max(s.dear, cost)
		s.place(bottom)
		if end := y + f.extent(); end <= s.room {
			s.used = max(s.used, end) // what overflows it needs a place too
		}
		return
	}
	end := s.end
	s.end = min(end, bottom)
	s.inside(f, y, cost)
	s.end = end
}

// Overflow can continue in another column even when the box itself fits.
func (f *Fragment) overflowScan(room unit) *scan {
	s := &scan{room: room, end: endless}
	if f.Box.Style.ClipY {
		s.end = f.Size.Y
	} else {
		s.spill = f.hard && f.Size.Y <= room
	}
	return s
}

// runsOn reports whether the contents of a box have to be cut, though it fits
// in some room itself, as they overflow it or force a break. It also returns
// what the best place to cut them costs.
func (f *Fragment) runsOn(room unit) (on bool, cost int) {
	s := f.overflowScan(room)
	s.inside(f, 0, 0)
	if s.cuts() && !s.late {
		cost = s.best.cost
	}
	return s.cuts() || s.side, max(cost, s.dear)
}

// cut reports whether the contents of a box that fits have to be cut.
func (f *Fragment) cut(room unit) bool {
	on, _ := f.runsOn(room)
	return on
}

// firm returns the height of the tallest thing in the positioned boxes of a
// fragment that stays in one piece, which a column has to be as tall as.
func (f *Fragment) firm(out bool) (tall unit) {
	if f.solid() || f.Box.Style.Unbroken {
		if out {
			return f.Size.Y
		}
		return 0
	}
	for _, k := range f.Children {
		tall = max(tall, k.firm(out || k.Box.Out))
	}
	return tall
}

// float looks at a float, which is cut by itself.
func (s *scan) float(f *Fragment, top unit) {
	if top >= s.room || s.spans {
		return
	}
	if end := top + f.Size.Y + max(0, f.Margin[2]); end <= s.room {
		s.used = max(s.used, end)
	} else {
		s.short = min(s.short, end-s.room)
	}
	if !f.solid() {
		on, _ := f.runsOn(s.room - top)
		s.side = s.side || on || f.cols != nil && top+f.Size.Y > s.room
	}
}

func (s *scan) inside(f *Fragment, y unit, cost int) {
	b, bottom := f.Box, y+f.Size.Y
	last, end := y+f.Border[0]+f.Pad[0], bottom-f.Border[2]-f.Pad[2]
	if b.Format == Table {
		last, end = y, bottom // captions are outside its border
	}
	if f.cols != nil {
		if bottom <= s.room && (y+f.extent() > s.room || f.extraColumns()) {
			s.side = true
		}
		// Breaks next to a spanner apply to the outer fragmentation
		// context. At either edge the containing box propagates them.
		if !s.spans {
			for _, k := range f.Children {
				if !k.Box.spans() {
					continue
				}
				at := y + k.Pos.Y
				if k.Box.Style.BreakBefore != styles.BreakForced || at <= last {
					if k.Box.Style.BreakAfter != styles.BreakForced {
						continue
					}
					at += k.Size.Y
				}
				if at > last && at < end && at <= s.room {
					s.offer(breakpoint{at: at, forced: true})
					return
				}
			}
		}
		// Columns are filled again where they are cut, so can end anywhere
		// that leaves them tall enough for what comes first.
		if bottom > s.room && s.room-last >= 1 && !s.over && !s.done {
			r := pour(f.cols.strip, s.room-last, true, f.cols.n, true, true)
			if cost = max(cost, r.cost); r.stuck {
				s.place(bottom)
				return
			}
		}
		s.slack(y, last, padded, true)
		s.slack(last, end, cost, true)
		s.slack(end, bottom, padded, false)
		return
	}
	for _, k := range f.Children {
		if floated(k.Box) && !k.Box.Out && !s.done {
			s.float(k, y+k.Pos.Y)
		}
	}
	s.slack(y, last, padded, true)
	start := last
	orphans := b.Style.Orphans
	if b.Node == nil && len(f.Inlines) > 0 && f.Inlines[0].Box.noStart {
		// The interrupted inline already has lines before this block.
		orphans = max(1, orphans-1)
	}
	// Moving the whole paragraph cannot keep overflow with the box it
	// escaped. If both minima cannot be met, keep the orphans together.
	widows := b.Style.Widows
	if s.spill {
		widows = min(widows, max(1, len(f.Lines)-orphans))
	}
	for i, l := range f.Lines {
		top := y + l.Top
		if i == 0 {
			s.slack(last, top, padded, true)
		} else {
			price := cost
			if n := len(f.Lines) - i; i < orphans || n < widows {
				price = max(price, few)
			}
			// If there are too few lines for both, orphans matter more.
			if n := len(f.Lines) - i; n >= widows || i <= orphans || !s.found || s.best.cost > few {
				s.offer(breakpoint{at: top, cost: price})
			}
		}
		last = top + l.Height
		if i < len(f.Lines)-1 {
			last -= f.columnTrim.drop
		} else if b.trims(true) {
			last = min(last, start+f.tall)
		}
		s.place(last)
	}
	if b.Format != Lines {
		var before []*Fragment
		for _, group := range f.groups() {
			k := group[0]
			top, under := y+k.Pos.Y, last
			next := breakpoint{at: top, cost: cost}
			for _, k := range group {
				under = max(under, y+k.Pos.Y+k.tallest())
			}
			switch max(asks(before, false), asks(group, true)) {
			case styles.BreakForced:
				next.forced = true
			case styles.BreakAvoid:
				next.cost = max(next.cost, avoided)
			}
			margin := unit(0)
			if len(group) == 1 && f.flows() {
				if margin, next.next = k.topMargin(), k; next.forced {
					next.at -= margin
				}
			}
			// A clearing block cannot begin until every fragment of
			// the float it clears has been placed.
			if s.side && clears(k.Box) && !s.spans {
				for _, prior := range f.Children {
					if !floated(prior.Box) || prior.Pos.Y >= k.Pos.Y || y+prior.Pos.Y >= s.room || k.Box.Style.Clear != "both" && k.Box.Style.Clear != prior.Box.Style.Float {
						continue
					}
					if cut := prior.choose(s.room - y - prior.Pos.Y); cut.found && cut.best.forced {
						next.forced = true
						s.offer(next)
						return
					}
				}
			}
			if k.Box.spans() {
				if top > s.room && last <= s.room && !s.spans {
					s.slack(last, top, cost, true)
					return
				}
				s.offer(breakpoint{at: top, next: k, span: true})
				s.done = true
				return
			}
			empty := next.next != nil && k.Size.Y == 0 && k.extent() == 0
			switch {
			case before == nil:
				gapCost := padded
				if s.side {
					gapCost = cost
				}
				if s.slack(last, top, gapCost, true); next.next != nil && top <= s.room && top-max(0, margin) > last {
					s.offer(next) // it is below a float
				}
			case next.forced || !empty:
				// A soft break discards adjoining margins. Only clearance
				// outside those margins can continue in the next column.
				gap := margin
				for _, prev := range before {
					gap = max(gap, prev.Margin[2])
				}
				if top-max(0, gap) > s.room && last <= s.room && !next.forced && !s.spans {
					s.slack(last, top, cost, false)
				} else {
					s.offer(next)
				}
			}
			if before = group; empty {
				continue
			}
			if len(group) == 1 {
				inside := cost
				// Splitting an empty fixed-height block just inside its
				// first edge should not bypass an avoided break.
				if k.hard && len(k.Children) == 0 && len(k.Lines) == 0 && next.cost == avoided {
					inside = avoided
				}
				s.box(k, top, inside)
			} else {
				s.beside(group, y, under, cost)
			}
			last = under
		}
	}
	s.slack(last, end, cost, last == y)
	s.slack(max(last, end), bottom, padded, false)
}

// beside looks through boxes that are side by side, where each is cut by
// itself at the end of the column.
func (s *scan) beside(group []*Fragment, y, end unit, cost int) {
	if s.done || s.over || end <= s.room || s.spans {
		s.place(end)
		return
	}
	ok, past := true, end-s.room
	for _, k := range group {
		top := y + k.Pos.Y
		if top >= s.room || top+k.Size.Y <= s.room {
			continue
		}
		own := &scan{room: s.room - top, end: endless}
		own.box(k, 0, cost)
		past = min(past, max(1, own.past))
		if !own.found || own.late {
			ok = false
			continue
		}
		cost = max(cost, own.best.cost)
	}
	if ok {
		s.offer(breakpoint{at: s.room, cost: cost})
		s.used = max(s.used, s.room)
	}
	s.place(end)
	s.past = past
}

// flows reports whether the boxes in a fragment go one under another in order.
func (f *Fragment) flows() bool {
	return f.Box.Format == Flow && f.Box.Part != TableRow && f.Box.Part != TableGroup
}

// groups returns the boxes in a fragment from the top down, with those that are
// side by side together.
func (f *Fragment) groups() [][]*Fragment {
	kids := make([]*Fragment, 0, len(f.Children))
	for _, k := range f.Children {
		if !k.Box.Out && !floated(k.Box) && k.Box.Part != TableColumn && !k.blank() {
			kids = append(kids, k)
		}
	}
	var out [][]*Fragment
	if f.flows() {
		for i := range kids {
			out = append(out, kids[i:i+1])
		}
		return out
	}
	slices.SortStableFunc(kids, func(a, b *Fragment) int { return cmp.Compare(a.Pos.Y, b.Pos.Y) })
	bottom, from := unit(0), 0
	for i, k := range kids {
		if i > 0 && k.Pos.Y >= bottom {
			out = append(out, kids[from:i])
			from = i
		}
		bottom = max(bottom, k.Pos.Y+k.tallest())
	}
	if len(kids) > 0 {
		out = append(out, kids[from:])
	}
	return out
}

// blank reports whether a fragment is only the space between blocks.
func (f *Fragment) blank() bool {
	return f.Box.Node == nil && f.Size.Y == 0 && len(f.Children) == 0 &&
		!slices.ContainsFunc(f.Lines, func(l Line) bool { return l.Height > 0 })
}

// tallest is the height of a fragment, or of the tallest cell in a row, which
// can go on down past it.
func (f *Fragment) tallest() unit {
	h := f.Size.Y
	if f.Box.Part == TableRow {
		for _, k := range f.Children {
			h = max(h, k.Size.Y)
		}
	}
	return h
}

// solid reports whether a fragment always stays in one piece.
func (f *Fragment) solid() bool {
	b := f.Box
	c := b.Style
	_, scrolls := c.Moves()
	// A fragment consisting solely of its end decoration cannot be
	// split again. The next column would receive the same decoration.
	if end := f.Border[2] + f.Pad[2]; end > 0 && end >= f.Size.Y && len(f.Children) == 0 && len(f.Lines) == 0 {
		return true
	}
	// An empty decoration made entirely of block-start padding has no
	// content edge at which the next fragment can resume.
	return f.Pad[0] > 0 && f.Pad[0] >= f.Size.Y || b.Replaced || b.Control || b.Kind == Atomic || b.Parent != nil && b.Style.Sideways != b.Parent.Style.Sideways || b.columned() && f.cols == nil || b.spans() || c.Clamped() > 0 ||
		scrolls || b.contains(styles.ContainHeight) || b.Legend != nil
}

// asks returns what boxes side by side, and those at their edges, ask of the
// break before or after them.
func asks(group []*Fragment, before bool) styles.Break {
	ask := styles.BreakAuto
	for _, f := range group {
		if own := f.Box.Style.BreakAfter; !before {
			if ask = max(ask, own); f.part != nil {
				ask = max(ask, f.part.after)
			}
		} else {
			ask = max(ask, f.Box.Style.BreakBefore)
		}
		// A box that contains its layout keeps what its contents ask to itself.
		if f.Box.Format == Lines || f.solid() || f.Box.contains(styles.ContainLayout) {
			continue
		}
		if groups := f.groups(); len(groups) > 0 {
			edge := groups[len(groups)-1]
			if before {
				edge = groups[0]
			}
			ask = max(ask, asks(edge, before))
		}
	}
	return ask
}

// topMargin returns the margin above a box, with those inside that meet it. It is
// kept after a forced break.
func (f *Fragment) topMargin() unit {
	m := strut{}
	for f != nil {
		m = m.with(f.Margin[0])
		if !f.flows() || f.Box.edged(0) || independent(f.Box) {
			break
		}
		var first *Fragment
		for _, k := range f.Children {
			if !k.Box.Out && !floated(k.Box) && !k.blank() {
				first = k
				break
			}
		}
		f = first
	}
	return m.sum()
}

// spans reports whether a box goes across all the columns it is in. Only one in
// the same flow as the columns does.
func (b *Box) spans() bool {
	if !b.Style.SpanAll || b.Node == nil || b.kept || b.Kind != Block || b.Out || floated(b) || b.Part != "" {
		return false
	}
	for a := b.Parent; a != nil; a = a.Parent {
		if a.columned() {
			return true
		}
		if a.Format != Flow || a.Out || a.Replaced || a.Control || independent(a) || a.kept || a.Style.Holds() || a.spans() {
			return false
		}
	}
	return false
}

// extent returns how far down a fragment and what overflows it go, other than
// positioned boxes.
func (f *Fragment) extent() unit {
	end := f.Size.Y
	if f.solid() && !f.Box.spans() || f.Box.Style.ClipY {
		return end
	}
	for _, k := range f.Children {
		if k.Box.Out {
			continue
		}
		own := k.extent()
		if floated(k.Box) {
			own += max(0, k.Margin[2])
		}
		end = max(end, k.Pos.Y+own)
	}
	if n := len(f.Lines); f.hard && n > 0 {
		end = max(end, f.Lines[n-1].Top+f.Lines[n-1].Height)
	}
	return end
}

// outer returns how far down the positioned boxes in a fragment go.
func (f *Fragment) outer() (end unit) {
	if f.solid() || f.Box.Style.ClipY {
		return 0
	}
	for _, k := range f.Children {
		if own := k.outer(); own > 0 {
			end = max(end, k.Pos.Y+own)
		}
		if k.Box.Out {
			end = max(end, k.Pos.Y+k.extent())
		}
	}
	return end
}

// contains reports whether a fragment is somewhere inside f.
func (f *Fragment) contains(k *Fragment) bool {
	return k != nil && slices.ContainsFunc(f.Children, func(c *Fragment) bool { return c == k || c.contains(k) })
}

// cutter cuts the content of one set of columns.
type cutter struct {
	pushed  bool // a float moved intact to the next column
	tooTall bool // something passed the end of its column
	outs    bool // positioned boxes are cut too
	trial   bool // only to learn how it goes, so what is cut is not kept
}

// growth is how much a box that was cut moves what is below it.
type growth struct {
	bottom, by unit
	line       int
	float      bool // so it moves only other floats and what clears them
}

// split cuts a fragment. Its contents break at one point and its own box at
// another, the end of the column, as a box with more to come fills the column.
// If its contents fit, at is endless and only what overflows them is cut. first
// says whether the box is at the top of the column.
func (c *cutter) split(f *Fragment, b breakpoint, room unit, first bool) (head, tail *Fragment) {
	if f.cols != nil {
		if b.at >= endless && f.extent() <= room && !f.extraColumns() {
			return f, nil
		}
		if b.forced {
			room = min(room, b.at)
		}
		return f.recolumn(room, c.trial)
	}
	h, t := *f, *f
	if f.Box.Style.Cloned && f.hard && len(f.Children) == 0 && len(f.Lines) == 0 && !f.solid() {
		// Both decorations are repeated on each fragment. Even if they
		// consume all available room, advance through the content box.
		edges := f.Border[0] + f.Border[2] + f.Pad[0] + f.Pad[2]
		used := max(px(1), room-edges)
		if f.Size.Y <= used+edges {
			return f, nil
		}
		h.Size.Y, t.Size.Y = used+edges, f.Size.Y-used
		h.Margin[2], t.Margin[0] = 0, 0
		return &h, &t
	}
	head, tail = &h, &t
	at, fits := b.at, b.at >= endless
	base := at // where the next column starts
	if fits {
		base = room
	}
	h.Children, t.Children = nil, nil

	// The boxes, in pieces and at their old places.
	type moved struct {
		f    *Fragment
		was  *Fragment
		y    unit
		main bool
		low  bool // floats above it move it too
	}
	var rest []moved
	var grown []growth
	next := b.next
	if b.span && f.flows() {
		for _, k := range f.Children {
			if k.Pos.Y == at && k.contains(next) {
				next = k
				break
			}
		}
	}
	direct := f.flows() && slices.Contains(f.Children, next)
	single := map[*Fragment]bool{}
	if f.Box.Format != Lines && !fits {
		for _, g := range f.groups() {
			single[g[0]] = len(g) == 1
		}
	}
	passed, cleared := false, false
	for _, k := range f.Children {
		passed = passed || direct && k == next
		top, bottom := k.Pos.Y, k.Pos.Y+k.Size.Y
		float := floated(k.Box) && !k.Box.Out
		flowing := !k.Box.Out && !float
		cleared = cleared || flowing && k.Box.Style.Clear != "" && k.Box.Style.Clear != "none"
		var one, two *Fragment
		y, main := unit(0), false
		switch {
		case k.Box.Out:
			switch {
			case top >= base && !fits:
				two, y = k, top-at
			case top >= room:
				two, y = k, top-room
			case !k.solid() && bottom > room:
				// It doesn't make the columns any taller.
				one, two = (&cutter{outs: true, trial: c.trial}).own(k, room, top > 0)
			default:
				one = k
			}
		case flowing && direct:
			if passed {
				two, y, main = k, top-at, true
			}
		case top >= base:
			two, y, main = k, top-base, true
		}
		if one == nil && two == nil {
			// Only the edges of this box, and its own margin, are above it.
			atTop := first && top <= f.Border[0]+f.Pad[0]+max(0, k.Margin[0])
			past := top + k.extent()
			if float {
				past += max(0, k.Margin[2])
			}
			switch {
			case flowing && single[k] && (bottom > at || bottom == at && k.contains(b.next)) && !k.solid():
				one, two = c.split(k, breakpoint{at: at - top, next: b.next, span: b.span, forced: b.forced}, room-top, atTop)
			case k.extraColumns() || past > room && k.extent() > 0 || c.outs && !k.solid() && k.outer() > max(0, room-top) || (float || flowing && k.hard) && !k.solid() && k.cut(room-top):
				one, two = c.own(k, room, !atTop)
			default:
				one = k
			}
			switch {
			case two == nil && one != nil && flowing && !fits && k.cols != nil && bottom > base && one.Size.Y < k.Size.Y:
				// Refilling inner columns used all their content. The following
				// siblings no longer have to clear their unfragmented height.
				grown = append(grown, growth{bottom, base - bottom, k.line, false})
			case two == nil:
			case float && one == nil:
				c.pushed = true
				y = max(0, k.Margin[0])
				grown = append(grown, growth{bottom, max(0, base-top+y), k.line, true})
			case float || flowing && !fits:
				grown = append(grown, growth{bottom, two.Size.Y - max(0, bottom-base), k.line, float})
			}
			if end := top + k.extent(); two != nil && flowing && end > bottom {
				// Floats in it go on below it.
				grown = append(grown, growth{end, two.extent() - max(0, end-base), k.line, true})
			}
		}
		if one != nil {
			h.Children = append(h.Children, one)
		}
		if two != nil {
			rest = append(rest, moved{f: two, was: k, y: y, main: main, low: float || cleared})
		}
	}
	// grow returns how far something moves down as boxes above it grew.
	grow := func(y unit, line int, low bool) unit {
		by, any := unit(0), false
		for _, g := range grown {
			if g.bottom <= y && (low || !g.float) && (line < 0 || f.Box.Format != FlexColumn || g.line == line) && (!any || g.by > by) {
				by, any = g.by, true
			}
		}
		return by
	}
	floats := unit(0)
	bands := !f.flows() && f.Box.Format != Lines
	for _, m := range rest {
		kid := *m.f
		if kid.Pos.Y = m.y; m.main {
			kid.Pos.Y += grow(m.was.Pos.Y, m.was.line, m.low)
			if kid.Pos.Y == 0 && m.f == m.was && kid.columnTrim.rise != 0 && !kid.Box.trims(false) {
				kid.Lines = slices.Clone(kid.Lines)
				kid.Inlines = slices.Clone(kid.Inlines)
				kid.Pending = slices.Clone(kid.Pending)
				kid.startColumn()
				grown = append(grown, growth{m.was.Pos.Y + m.was.Size.Y, -kid.columnTrim.rise, kid.line, false})
			}
		}
		if floated(kid.Box) {
			floats = max(floats, kid.Pos.Y+kid.Size.Y)
		}
		t.Children = append(t.Children, &kid)
	}
	if bands {
		// Boxes that ended level side by side still do.
		for i, m := range rest {
			end := m.was.Pos.Y + m.was.Size.Y
			for j, o := range rest {
				if m.f != m.was && !m.f.hard && o.f != o.was && o.was.Pos.Y+o.was.Size.Y == end {
					t.Children[i].Size.Y = max(t.Children[i].Size.Y, t.Children[j].Size.Y)
				}
			}
		}
	}

	// The lines and what was written beside them.
	n := len(f.Lines)
	if !fits {
		if i := slices.IndexFunc(f.Lines, func(l Line) bool { return l.Top >= at }); i >= 0 {
			n = i
		}
	}
	h.Lines, t.Lines = slices.Clone(f.Lines[:n]), slices.Clone(f.Lines[n:])
	for i := range t.Lines {
		t.Lines[i].Top -= at
	}
	h.Inlines, t.Inlines = nil, nil
	for _, in := range f.Inlines {
		if in.Line < n {
			h.Inlines = append(h.Inlines, in)
		} else {
			in.Line -= n
			in.Rect = in.Rect.Sub(pt(0, at))
			t.Inlines = append(t.Inlines, in)
		}
	}
	h.Pending, t.Pending, h.Fixed, t.Fixed = nil, nil, nil, nil
	for _, p := range f.Pending {
		if p.at.Y < at || fits || p.at.Y == at && b.next != nil && p.box.seq < b.next.Box.seq {
			h.Pending = append(h.Pending, p)
		} else {
			p.at.Y += grow(p.at.Y, -1, cleared) - at
			t.Pending = append(t.Pending, p)
		}
	}
	for _, p := range f.Fixed {
		if p.at.Y < room {
			h.Fixed = append(h.Fixed, p)
		} else {
			p.at.Y -= room
			t.Fixed = append(t.Fixed, p)
		}
	}

	// The two boxes.
	edges := [2]unit{f.Border[0] + f.Pad[0], f.Border[2] + f.Pad[2]}
	ended := (f.hard || fits) && f.Size.Y <= room
	if h.Size.Y = room; ended {
		h.Size.Y = f.Size.Y
	}
	content := edges[0] + f.tall // where its contents end
	if f.Box.Part == TableRow || f.Box.Part == TableGroup {
		content = f.Size.Y
	}
	left := unit(0)
	if !fits {
		left = max(0, content-at+grow(content, -1, cleared))
		// Only a formatting root grows to enclose floats. In ordinary
		// flow later siblings can still place lines alongside them.
		if floats > 0 && f.floatRoot && content >= f.Size.Y-edges[1] {
			left = max(left, floats)
		}
	}
	switch {
	case ended:
		t.Size.Y = 0
	case f.hard:
		t.Size.Y = f.Size.Y - room
	default:
		t.Size.Y = left + edges[1]
		if f.Size.Y > content+edges[1] {
			t.Size.Y = max(t.Size.Y, f.Size.Y-room) // a limit or its container made it taller
		}
	}
	var was slice
	if f.part != nil {
		was = *f.part
	} else {
		was = slice{whole: f.Size.Y, pad: f.Pad, after: asks([]*Fragment{f}, false)}
	}
	upper, lower := was, was
	upper.bottom = upper.bottom || !ended
	lower.before, lower.top, lower.bottom = was.before+h.Size.Y, true, was.bottom || ended
	if f.Box.Bullet != "" && (f.part == nil || was.marker) {
		_, here := h.firstBaseline()
		_, later := t.firstBaseline()
		upper.marker = here || !later
		lower.marker = !upper.marker
	}
	h.part, t.part = &upper, &lower
	if !ended {
		h.Margin[2], h.Border[2], h.Pad[2] = 0, 0, 0
	} else {
		t.Margin[2], t.Border[2], t.Pad[2] = 0, 0, 0
	}
	used := h.Size.Y
	t.Margin[0], t.Border[0], t.Pad[0] = 0, max(0, f.Border[0]-used), max(0, f.Pad[0]-max(0, used-f.Border[0]))
	t.tall = max(0, left-t.Border[0]-t.Pad[0])
	if n > 0 && len(t.Lines) > 0 && t.columnTrim.rise != 0 {
		t.startColumn()
	}
	t.least = max(0, f.least-used)
	if !fits && len(grown) > 0 && t.Size.Y == 0 && len(t.Children)+len(t.Lines)+len(t.Pending)+len(t.Fixed) == 0 {
		return head, nil
	}
	if fits && ended && len(t.Children)+len(t.Lines)+len(t.Pending)+len(t.Fixed) == 0 {
		return f, nil // nothing went on
	}
	if len(f.Behind) > 0 {
		t.Behind = slices.Clone(f.Behind)
		for i := range t.Behind {
			t.Behind[i].area = t.Behind[i].area.Sub(pt(0, used))
		}
	}
	return head, tail
}

// own cuts a box at its own best place, as it is beside the rest of the column.
// One that has none goes to the next column, if push says it can.
func (c *cutter) own(k *Fragment, room unit, push bool) (head, tail *Fragment) {
	top := k.Pos.Y
	// A float that can't be cut goes on whole, and so does one that only its
	// margin keeps from fitting.
	if end := top + k.Size.Y; push && floated(k.Box) && end+max(0, k.Margin[2]) > room && (k.solid() || k.Box.Style.Unbroken || end <= room) {
		return nil, k
	}
	if k.solid() {
		if push {
			return nil, k
		}
		c.tooTall = c.tooTall || !k.Box.Out
		return k, nil
	}
	if k.cols != nil && !push && top < room && top+k.Size.Y > room {
		return k.recolumn(room-top, c.trial)
	}
	s := k.overflowScan(room - top)
	cost := 0
	if k.Box.Style.Unbroken {
		cost = avoided
	}
	s.inside(k, 0, cost)
	switch {
	case s.cuts() && (!s.late && s.best.cost < avoided || !push):
		c.tooTall = c.tooTall || s.late || s.best.cost > 0
		return c.split(k, s.best, room-top, !push)
	case s.over && push:
		return nil, k
	case s.over:
		c.tooTall = true
		return k, nil
	}
	return c.split(k, breakpoint{at: endless}, room-top, !push)
}

// sliced returns the box to decorate for one piece of a split box. Its
// backgrounds are placed as if the box were whole.
func (f *Fragment) sliced(b *Box, d decoration.Box) (*Box, decoration.Box) {
	if b.Style.Cloned && b.columned() {
		return b, d
	}
	p := f.part
	whole := d
	whole.Border = b.Style.Borders.Widths()
	whole.Padding[0], whole.Padding[2] = p.pad[0].Round(), p.pad[2].Round()
	whole.Bounds.Min.Y -= p.before.Round()
	whole.Bounds.Max.Y = whole.Bounds.Min.Y + p.whole.Round()
	d.Whole = &whole
	if p.top {
		b = b.without(0)
	}
	if p.bottom {
		b = b.without(2)
	}
	return b, d
}

// startColumn removes the leading of the first line in a new column.
func (f *Fragment) startColumn() {
	by := f.columnTrim.rise
	f.moveDown(-by)
	f.tall = max(0, f.tall-by)
	if !f.hard {
		f.Size.Y = max(0, f.Size.Y-by)
	}
}
