package gridtrack

import (
	"slices"

	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/box/coord"

	"golang.org/x/image/math/fixed"
)

// Extend adds implicit tracks, whose sizes repeat after the explicit ones.
func Extend(tracks, auto []grid.Track, explicit, count int) []grid.Track {
	for len(tracks) < count {
		t := grid.Track{Auto: true}
		if len(auto) > 0 {
			t = auto[(len(tracks)-explicit)%len(auto)]
		}
		tracks = append(tracks, t)
	}
	return tracks
}

// Precede adds implicit tracks before the explicit ones, whose sizes repeat
// backwards from there.
func Precede(tracks, auto []grid.Track, count int) []grid.Track {
	if count == 0 {
		return tracks
	}
	before := make([]grid.Track, count, count+len(tracks))
	for i := range before {
		before[i] = grid.Track{Auto: true}
		if n := len(auto); n > 0 {
			before[i] = auto[n-1-(count-1-i)%n]
		}
	}
	return append(before, tracks...)
}

// repeat expands an auto-fill or auto-fit pattern to fill the space there is,
// or to at least fill it.
func repeat(in []grid.Track, w, gap unit, over bool) []grid.Track {
	gap = min(gap, Limit(len(in)))
	first, last, room, period, sized := -1, 0, w+gap, unit(0), true
	for i, t := range in {
		size := max(Length(t.Fixed, w, len(in)), Length(t.Min, w, len(in))) + gap
		if !t.AutoFill && !t.AutoFit {
			room -= size
			continue
		}
		if first < 0 {
			first = i
		}
		last = i + 1
		sized = sized && (t.Fixed.Set || t.Min.Set)
		period += max(fixed.I(1), size)
	}
	if first < 0 {
		return slices.Clone(in)
	}
	if !sized {
		return slices.Clone(in) // only grid-lanes finds the size of its content
	}
	if over {
		room += period - 1
	}
	n := max(1, min(int(room/period), 1+(grid.MaxTracks-len(in))/(last-first)))
	out := slices.Concat(in[:first], slices.Repeat(in[first:last], n), in[last:])
	for i := last; i < first+n*(last-first); i += last - first {
		out[i-1].Trail, out[i].Lead = "", ""
	}
	return out
}

// Repeat expands the automatic repetition of tracks in a size, or in the
// limits on one that is -1.
func Repeat(in []grid.Track, size unit, least, most, gap unit) []grid.Track {
	switch {
	case size >= 0:
		return repeat(in, size, gap, false)
	case most < coord.Endless:
		return repeat(in, max(most, least), gap, false)
	}
	return repeat(in, least, gap, true)
}

// Collapse drops the auto-fit tracks that nothing was placed in. It also
// returns where each track, and the end of the last, is among those kept.
func Collapse(tracks []grid.Track, used []bool) (kept []grid.Track, at []int) {
	// The template expansion owns its tracks. Compact in place, avoiding
	// a second copy of every track when there is nothing to collapse.
	at = make([]int, len(tracks)+1)
	n := 0
	for i := range tracks {
		at[i] = n
		if !tracks[i].AutoFit || used[i] {
			if n != i {
				tracks[n] = tracks[i]
			}
			n++
		}
	}
	at[len(tracks)] = n
	return tracks[:n], at
}

// RepeatContent expands a repetition whose tracks are sized by their content.
// The content decides that size as if the items could go in any track.
func RepeatContent(in []grid.Track, span func(int) int, needs [][]Claim, size, least, most, gap unit) []grid.Track {
	first := slices.IndexFunc(in, func(t grid.Track) bool { return t.AutoFill || t.AutoFit })
	last := first
	for last < len(in) && (in[last].AutoFill || in[last].AutoFit) {
		last++
	}
	n, longest := last-first, 1
	for i := range needs {
		longest = max(longest, span(i))
	}
	times := 1
	if longest > 1 {
		times = 2 + (longest-2)/n
	}
	trial := slices.Concat(in[:first], slices.Repeat(in[first:last], times), in[last:])
	_, sizes := Bounds(trial, LaneClaims(len(trial), needs, func(i int) Lane { return Lane{Span: span(i)} }), size, gap)
	sized := slices.Clone(in)
	for i := range sized {
		v := unit(0)
		switch {
		case i < first:
			v = sizes[i]
		case i >= last:
			v = sizes[i+n*(times-1)]
		default:
			for k := range times {
				v = max(v, sizes[i+n*k])
			}
		}
		sized[i].Min, sized[i].Fixed = value.Length{}, value.Length{Value: coord.Pixels(v), Set: true}
	}
	count := (len(Repeat(sized, size, least, most, gap)) - len(in) + n) / n
	return slices.Concat(in[:first], slices.Repeat(in[first:last], count), in[last:])
}
