// Package flex distributes free space and breaks flex items into lines.
package flex

import (
	"math"

	"github.com/elsebrowser/else/internal/render/box/alignment"

	"golang.org/x/image/math/fixed"
)

type unit = fixed.Int26_6

// Item describes the size constraints of a flex item in layout units.
type Item struct {
	Min, Max     float64 // the limits on size
	Base         float64 // the size before free space is shared
	Pad          float64 // the part of base that never shrinks
	Grow, Shrink float64
}

func (s *Item) Clamp(v float64) float64 {
	return max(s.Min, min(v, s.Max))
}

// Sizes shares a line's space among its items. An item that would pass one of
// its limits stops there, and the rest share again without it.
// It returns margin box sizes in the same order as the items.
func Sizes(n int, space unit, item func(int) *Item) []unit {
	sizes := make([]float64, n)
	active := make([]*Item, n) // nil once the size is frozen
	total := 0.
	for i := range active {
		s := item(i)
		active[i] = s
		sizes[i] = s.Clamp(s.Base)
		total += sizes[i]
	}
	growing := total < float64(space)
	factor := func(s *Item) float64 {
		if growing {
			return s.Grow
		}
		return s.Shrink
	}
	for i, s := range active {
		base := s.Base
		if factor(s) == 0 || growing && base > sizes[i] || !growing && base < sizes[i] {
			active[i] = nil
		}
	}
	first := math.NaN()
	for {
		free, sum, weight, open := float64(space), 0., 0., 0
		for i, s := range active {
			if s == nil {
				free -= sizes[i]
				continue
			}
			open++
			free -= s.Base
			sum += factor(s)
			weight += s.Shrink * (s.Base - s.Pad)
		}
		if open == 0 {
			break
		}
		if math.IsNaN(first) {
			first = free
		}
		// Factors totalling less than one share only that much of the space.
		if part := first * sum; sum < 1 && math.Abs(part) < math.Abs(free) {
			free = part
		}
		wrong := 0.
		for i, s := range active {
			if s == nil {
				continue
			}
			want := s.Base
			if growing {
				want += free * s.Grow / sum
			} else if weight > 0 {
				want += free * s.Shrink * (s.Base - s.Pad) / weight
			}
			sizes[i] = s.Clamp(want)
			wrong += sizes[i] - want
		}
		// When limits add more than they take, only the items held up by a
		// minimum are settled, and the other way round.
		for i, s := range active {
			if s == nil {
				continue
			}
			if math.Abs(wrong) < 1e-6 || wrong > 0 && sizes[i] == s.Min || wrong < 0 && sizes[i] == s.Max {
				active[i] = nil
			}
		}
	}
	return alignment.Round(sizes)
}
