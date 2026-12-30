package paint

import (
	"cmp"
	"image"
	"math"
	"slices"

	"golang.org/x/net/html"
)

// SnapPort is a box that scrolls, or the page, that comes to rest where what is
// in it says. An axis is 0 across and 1 down.
type SnapPort struct {
	Node      *html.Node
	Axes      [2]bool // that it snaps on
	Pair      bool    // align both axes to the same area
	Mandatory bool
	Size      image.Point // that is seen of what scrolls
	Padding   [4]int      // of that, clockwise from the top, which areas don't align with
	Areas     []SnapArea  // in tree order
	Least     image.Point // and most that it scrolls, for a box in the page
	Most      image.Point
}

// SnapArea is part of what scrolls, with its scroll margin, in pixels from
// where that starts.
type SnapArea struct {
	Node   *html.Node
	Order  int
	Bounds image.Rectangle
	Align  [2]SnapAlign
	Always bool // scrolling can't pass it
}

type SnapAlign uint8

const (
	SnapNone SnapAlign = iota
	SnapStart
	SnapCenter
	SnapEnd
)

func along(p image.Point, axis int) int {
	if axis == 0 {
		return p.X
	}
	return p.Y
}

func set(p *image.Point, axis, to int) {
	if axis == 0 {
		p.X = to
	} else {
		p.Y = to
	}
}

// view is the part of the port that areas align with, from its start.
func (p *SnapPort) view(axis int) (from, to int) {
	if axis == 0 {
		return p.Padding[3], p.Size.X - p.Padding[1]
	}
	return p.Padding[0], p.Size.Y - p.Padding[2]
}

// At is how far the port scrolls to align an area, as far as it can.
func (p *SnapPort) At(a *SnapArea, axis int, least, most image.Point) int {
	from, to := p.view(axis)
	low, high := along(a.Bounds.Min, axis), along(a.Bounds.Max, axis)
	at := low - from
	switch a.Align[axis] {
	case SnapCenter:
		at = (low+high)/2 - (from+to)/2
	case SnapEnd:
		at = high - to
	}
	return max(along(least, axis), min(at, along(most, axis)))
}

// To is a place with the port scrolled along one axis to align an area.
func (p *SnapPort) To(at image.Point, a *SnapArea, axis int, least, most image.Point) image.Point {
	set(&at, axis, p.At(a, axis, least, most))
	return at
}

// Seen is whether any of an area is in view along an axis.
func (p *SnapPort) Seen(a *SnapArea, axis, at int) bool {
	from, to := p.view(axis)
	low, high := along(a.Bounds.Min, axis), along(a.Bounds.Max, axis)
	if low == high {
		return low >= at+from && low <= at+to
	}
	return high > at+from && low < at+to
}

// Snap returns where the port rests after it was scrolled from one place to
// another. A scroll that has a direction doesn't go back past where it started.
func (p *SnapPort) Snap(start, to, least, most image.Point, directed bool) image.Point {
	return p.snap(snapper{p, start, to, least, most, directed, false})
}

// Page is where the port rests after it was scrolled by a page, which doesn't
// go past an area that hasn't been seen.
func (p *SnapPort) Page(start, to, least, most image.Point) image.Point {
	return p.snap(snapper{p, start, to, least, most, true, true})
}

func (p *SnapPort) snap(s snapper) image.Point {
	start, to, directed := s.start, s.to, s.directed
	var found [2][]rest // the nearest first
	for axis := range found {
		if !directed || along(start, axis) != along(to, axis) {
			found[axis] = s.rests(axis)
		}
	}
	if p.Pair {
		return s.paired(found)
	}
	// The nearest place that is right for both axes has what gives each in
	// view on the other. Of two as near, what comes first in the page wins.
	best, nearest, first := to, -1, 0
	for _, x := range found[0] {
		dx := x.at - to.X
		if nearest >= 0 && dx*dx > nearest {
			break
		}
		for _, y := range found[1] {
			dy := y.at - to.Y
			by, order := dx*dx+dy*dy, x.area.Order+y.area.Order
			if nearest >= 0 && by > nearest {
				break
			}
			if (nearest < 0 || by < nearest || order < first) && p.Seen(x.area, 1, y.at) && p.Seen(y.area, 0, x.at) {
				best, nearest, first = image.Pt(x.at, y.at), by, order
			}
		}
	}
	if nearest >= 0 {
		return best
	}
	// Otherwise the nearest on either axis, with that in view as it is.
	for axis := range found {
		for _, r := range found[axis] {
			by := r.at - along(to, axis)
			if p.Seen(r.area, 1-axis, along(to, 1-axis)) {
				if by *= by; nearest < 0 || by < nearest {
					best, nearest = to, by
					set(&best, axis, r.at)
				}
				break
			}
		}
	}
	return best
}

// A paired destination comes from a single area. For a relative scroll
// prefer the candidate most closely aligned with the requested direction.
func (s snapper) paired(found [2][]rest) image.Point {
	delta := s.to.Sub(s.start)
	best := s.to
	score := math.Inf(1)
	for axis, list := range found {
		if len(list) == 0 || delta != (image.Point{}) && along(delta, axis) == 0 {
			continue
		}
		nearest := abs(list[0].at - along(s.to, axis))
		for _, r := range list {
			if abs(r.at-along(s.to, axis)) > nearest {
				break
			}
			target := image.Pt(s.At(r.area, 0, s.least, s.most), s.At(r.area, 1, s.least, s.most))
			off := target.Sub(s.to)
			distance := math.Hypot(float64(off.X), float64(off.Y))
			if s.directed && delta.X != 0 && delta.Y != 0 {
				v := target.Sub(s.start)
				if v == (image.Point{}) {
					continue
				}
				distance = -(float64(v.X)*float64(delta.X) + float64(v.Y)*float64(delta.Y)) / math.Hypot(float64(v.X), float64(v.Y))
			}
			if distance < score {
				best, score = target, distance
			}
		}
	}
	return best
}

// rest is somewhere to stop along an axis, and an area that says so.
type rest struct {
	at   int
	area *SnapArea
}

type snapper struct {
	*SnapPort
	start, to, least, most image.Point
	directed, page         bool
}

// passes is whether resting at a place goes past an area not yet in view.
func (s snapper) passes(at, axis int) bool {
	from, to := s.view(axis)
	start := along(s.start, axis)
	for i := range s.Areas {
		a := &s.Areas[i]
		low, high := along(a.Bounds.Min, axis), along(a.Bounds.Max, axis)
		if a.Align[axis] == SnapNone || low >= start+from && high <= start+to {
			continue
		}
		if at > start && low >= start+from && low < at+from || at < start && high <= start+to && high > at+to {
			return true
		}
	}
	return false
}

// rests are the places to stop along an axis, with the nearest first.
func (s snapper) rests(axis int) (found []rest) {
	if !s.Axes[axis] {
		return nil
	}
	least, most := along(s.least, axis), along(s.most, axis)
	from, want := along(s.start, axis), max(least, min(along(s.to, axis), most))
	alone := s.directed && along(s.start, 1-axis) == along(s.to, 1-axis)
	ahead := func(place int) bool {
		return !s.directed || place != from && (place > from) == (want > from)
	}
	var stop *rest // the first that can't be passed
	var areas []*SnapArea
	for i := range s.Areas {
		a := &s.Areas[i]
		if a.Align[axis] == SnapNone || alone && !s.Seen(a, 1-axis, along(s.to, 1-axis)) {
			continue
		}
		areas = append(areas, a)
		place := s.At(a, axis, s.least, s.most)
		if !ahead(place) {
			continue
		}
		found = append(found, rest{place, a})
		if s.directed && a.Always && (stop == nil || abs(place-from) < abs(stop.at-from)) {
			stop = &rest{place, a}
		}
	}
	for _, a := range areas {
		if place, ok := s.within(a, areas, axis, want); ok && place >= least && place <= most && ahead(place) {
			found = append(found, rest{place, a})
		}
	}
	if len(found) == 0 && s.directed && s.Mandatory {
		s.directed = false
		return s.rests(axis)
	}
	if s.page && slices.ContainsFunc(found, func(r rest) bool { return !s.passes(r.at, axis) }) {
		found = slices.DeleteFunc(found, func(r rest) bool { return s.passes(r.at, axis) })
	}
	found = slices.DeleteFunc(found, func(r rest) bool {
		return stop != nil && abs(r.at-from) > abs(stop.at-from) || !s.Mandatory && abs(r.at-want) > along(s.Size, axis)/3
	})
	slices.SortStableFunc(found, func(a, b rest) int {
		return cmp.Or(cmp.Compare(abs(a.at-want), abs(b.at-want)), cmp.Compare(a.area.Order, b.area.Order))
	})
	return found
}

// within is the nearest place where an area larger than the port fills it, and
// so can be scrolled freely, with none of the areas inside it in view.
func (s snapper) within(a *SnapArea, seen []*SnapArea, axis, want int) (at int, ok bool) {
	from, to := s.view(axis)
	size := to - from
	low, high := along(a.Bounds.Min, axis), along(a.Bounds.Max, axis)
	if high-low <= size {
		return 0, false
	}
	type part struct{ low, high int }
	var inner []part
	for _, b := range seen {
		l, h := along(b.Bounds.Min, axis), along(b.Bounds.Max, axis)
		if b != a && h > low && l < high && (l > low || h < high) {
			inner = append(inner, part{l, h})
		}
	}
	slices.SortFunc(inner, func(a, b part) int { return a.low - b.low })
	before := low
	try := func(start, end, next int) {
		// Between two areas that are further apart than the port, it can rest
		// after the first even if some of the second is in view.
		if end -= size; end < start && next-before <= size {
			return
		}
		place := max(start, min(want+from, end)) - from
		if !ok || abs(place-want) < abs(at-want) {
			at, ok = place, true
		}
	}
	start := low
	for _, b := range inner {
		if b.low > start {
			try(start, b.low, b.low)
		}
		start, before = max(start, b.high), b.low
	}
	if high-size >= start {
		try(start, high, high)
	}
	return at, ok
}

// Covered is whether an area larger than the port fills it along an axis, with
// nothing else to rest at nearer.
func (p *SnapPort) Covered(a *SnapArea, axis int, at image.Point) bool {
	from, to := p.view(axis)
	low, high := along(a.Bounds.Min, axis), along(a.Bounds.Max, axis)
	return a.Align[axis] != SnapNone && high-low > to-from && low <= along(at, axis)+from && high >= along(at, axis)+to
}

// Aligned are the areas in view that are aligned along an axis.
func (p *SnapPort) Aligned(axis int, at, least, most image.Point) (areas []*SnapArea) {
	if !p.Axes[axis] {
		return nil
	}
	for i := range p.Areas {
		a := &p.Areas[i]
		if p.Pair && p.At(a, 1-axis, least, most) != along(at, 1-axis) {
			continue
		}
		if a.Align[axis] != SnapNone && p.At(a, axis, least, most) == along(at, axis) && p.Seen(a, 1-axis, along(at, 1-axis)) {
			areas = append(areas, a)
		}
	}
	return areas
}

func abs(n int) int { return max(n, -n) }
