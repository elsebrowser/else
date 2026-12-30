package gridtrack

import (
	"slices"

	"github.com/elsebrowser/else/internal/render/box/coord"
)

// Lane holds the track span and placement of a grid-lanes item.
type Lane struct {
	At, Span    int
	Placed      bool // the item names its tracks
	next        int  // where the packer was to look for tracks before this item
	Start, Size unit // of its margin box, along the lanes
}

// opening is free space along a track. The last one in a track has no end.
type opening struct{ from, to unit }

// Packer puts items in tracks, each as near the start as it goes. With
// track-reverse it counts the tracks from the other end.
type Packer struct {
	free      [][]opening
	sizes     []unit // of the tracks, or nil if they aren't known
	gap       unit   // between the items of a track
	between   unit   // between tracks
	tolerance unit
	next      int // the track after the last item placed automatically
	dense     bool
	backwards bool
}

func NewPacker(tracks int, sizes []unit, gap, between, tolerance unit, dense, backwards bool) *Packer {
	p := &Packer{free: make([][]opening, tracks), sizes: slices.Clone(sizes), gap: gap, between: between, tolerance: tolerance, dense: dense, backwards: backwards}
	for i := range p.free {
		p.free[i] = []opening{{0, coord.Endless}}
	}
	if p.backwards {
		slices.Reverse(p.sizes)
	}
	return p
}

// turn returns the first of n tracks counted from the other end, if need be.
func (p *Packer) turn(at, n int) int {
	if p.backwards {
		return len(p.free) - at - n
	}
	return at
}

// top returns where an item goes after all that is in its tracks.
func (p *Packer) top(at, n int) (top unit) {
	for _, free := range p.free[at : at+n] {
		top = max(top, free[len(free)-1].from)
	}
	return top
}

// tied returns the first track from which one of the tops is within the
// tolerance of the least, starting at next if there is one there. A top that
// can't be used is coord.Endless.
func (p *Packer) tied(tops []unit, next int) int {
	first := -1
	most := min(slices.Min(tops)+min(p.tolerance, coord.Endless-1), coord.Endless-1)
	for at, top := range tops {
		if top == coord.Endless || top > most {
			continue
		}
		if at >= next {
			return at
		}
		if first < 0 {
			first = at
		}
	}
	return first
}

// Choose gives an item its tracks and its start, before its size is known.
func (p *Packer) Choose(i *Lane) {
	i.next = p.next
	if i.Placed {
		i.Start = p.top(p.turn(i.At, i.Span), i.Span)
		return
	}
	tops := make([]unit, len(p.free)-i.Span+1)
	for at := range tops {
		tops[at] = p.top(at, i.Span)
	}
	at := p.tied(tops, p.next)
	p.next = at + i.Span
	i.At, i.Start = p.turn(at, i.Span), tops[at]
}

// width returns the size of the tracks from one on.
func (p *Packer) width(at, n int) (w unit) {
	if p.sizes == nil {
		return 0
	}
	for _, v := range p.sizes[at : at+n] {
		w += v + p.between
	}
	return w
}

// fits returns the first place that some of the tracks all have room for an
// item, if it is in a space that was skipped in one of them.
func (p *Packer) fits(at, n int, size unit) unit {
	from, skipped := unit(0), false
	for i := 0; i < n; i++ {
		free := p.free[at+i]
		j := slices.IndexFunc(free, func(o opening) bool { return max(from, o.from)+size <= o.to })
		if j < 0 {
			return coord.Endless
		}
		if free[j].from > from {
			// It starts lower down, so look at every track again.
			from, i, skipped = free[j].from, -1, false
			continue
		}
		skipped = skipped || j < len(free)-1
	}
	if !skipped {
		return coord.Endless
	}
	return from
}

// Put places an item of a known size, moving it back into a skipped space of
// the same width if the packing is dense.
func (p *Packer) Put(i *Lane, size unit) {
	i.Size = size
	// A negative margin never lets the items after it start any higher.
	size = max(0, min(size+p.gap, coord.Endless-i.Start))
	at := p.turn(i.At, i.Span)
	if p.dense {
		tops := make([]unit, len(p.free)-i.Span+1)
		for k := range tops {
			tops[k] = coord.Endless
			if k != at && (i.Placed || p.width(k, i.Span) != p.width(at, i.Span)) {
				continue
			}
			tops[k] = p.fits(k, i.Span, size)
		}
		if k := p.tied(tops, 0); k >= 0 && (tops[k] < i.Start || tops[k] == i.Start && k < at) {
			at = k
			p.next = i.next // only the usual place of an item moves the next one on
			i.At, i.Start = p.turn(at, i.Span), tops[at]
		}
	}
	for k := at; k < at+i.Span; k++ {
		free := p.free[k]
		j := slices.IndexFunc(free, func(o opening) bool { return i.Start >= o.from && i.Start+size <= o.to })
		o := free[j]
		var left []opening
		if i.Start > o.from {
			left = append(left, opening{o.from, i.Start})
		}
		if i.Start+size < o.to {
			left = append(left, opening{i.Start + size, o.to})
		}
		p.free[k] = slices.Replace(free, j, j+1, left...)
	}
}

// Length returns how far the items reach.
func (p *Packer) Length() (most unit) {
	for _, free := range p.free {
		most = max(most, free[len(free)-1].from-p.gap)
	}
	return most
}

// Spare returns the space after an item that no other has, up to the end of
// the longest track.
func (p *Packer) Spare(i *Lane, length unit) unit {
	end := i.Start + max(0, i.Size+p.gap)
	least, at := coord.Endless, p.turn(i.At, i.Span)
	for _, free := range p.free[at : at+i.Span] {
		room := unit(0)
		for _, o := range free {
			if o.from == end {
				room = min(o.to, length+p.gap) - end
			}
		}
		least = min(least, room)
	}
	return max(0, least)
}

// LaneClaims returns what the items ask of the tracks, given what each asks of
// those it covers. One that is placed automatically could go anywhere, so it
// asks the same of them all.
func LaneClaims(tracks int, needs [][]Claim, item func(int) Lane) (out []Claim) {
	type ask struct {
		Claim
		n int // the tracks its item covers
	}
	var widest []ask // of the automatic items, for each way they cover tracks
	for n := range needs {
		i := item(n)
		for _, c := range needs[n] {
			if i.Placed {
				c.At += i.At
				out = append(out, c)
				continue
			}
			at := slices.IndexFunc(widest, func(w ask) bool {
				return w.n == i.Span && w.At == c.At && w.Span == c.Span && w.Loose == c.Loose && w.Side == c.Side && w.Baseline == c.Baseline
			})
			if at < 0 {
				widest = append(widest, ask{c, i.Span})
				continue
			}
			w := &widest[at]
			w.Min, w.Max, w.Word = max(w.Min, c.Min), max(w.Max, c.Max), max(w.Word, c.Word)
		}
	}
	for _, w := range widest {
		loose := w.Loose
		if loose == nil {
			loose = new(Claim)
		}
		for at := 0; at+w.n <= tracks; at++ {
			c := w.Claim
			c.At, c.Loose = c.At+at, loose
			out = append(out, c)
		}
	}
	return out
}
