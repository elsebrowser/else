// Package gridtrack expands grid tracks, places items and sizes tracks from their claims.
package gridtrack

import (
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/box/coord"

	"golang.org/x/image/math/fixed"
)

type unit = fixed.Int26_6

// Claim is what an item asks of the tracks it covers along one axis.
type Claim struct {
	At, Span int
	Min, Max unit
	Word     unit   // its min-content size, which Min can be less than
	Baseline unit   // the baseline it shares
	Side     int    // 1 for a first baseline, 2 for a last, or 0 for neither
	Firm     bool   // Min is a size the item was given, which a track's limit cannot cut
	Edge     unit   // its margins, borders and padding, which no limit cuts
	Loose    *Claim // shared by what an item asks of each track it could be in
}

// Fixed tracks may be wider in WPT builds. Leave room for the other
// tracks and gaps in the signed 26.6 coordinate space.
func Length(l value.Length, base unit, count int) unit {
	v := l.Laid(coord.Pixels(base))
	if !(v > 0) {
		return 0
	}
	return min(Limit(count), coord.Units(v))
}

func Limit(count int) unit {
	return min(fixed.I(resource.MaxGridBreadth), (coord.Endless-1)/unit(max(1, count*2-1)))
}

// ContentMinimum reports whether a track's own minimum is that of its content.
func ContentMinimum(t grid.Track) bool { return t.MinAuto || t.MinIntrinsic || t.MinMaxContent }

// Bounds returns the smallest and largest useful size of each track. A
// percentage of an unknown size counts as auto.
func Bounds(tracks []grid.Track, claims []Claim, avail, gap unit) (lo, hi []unit) {
	return Measure(tracks, claims, avail, gap, false)
}

// Measure is bounds, and where the largest sizes are wanted for the width of a
// grid's content, counts all of each item across several tracks.
func Measure(tracks []grid.Track, claims []Claim, avail, gap unit, content bool) (lo, hi []unit) {
	lo, hi = make([]unit, len(tracks)), make([]unit, len(tracks))
	fixed := func(l value.Length) bool { return l.Set && (!l.DependsOnBase() || avail >= 0) }
	auto := func(t grid.Track) bool { return ContentMinimum(t) || t.Min.Set && !fixed(t.Min) }
	base := max(0, avail)
	for i, t := range tracks {
		if fixed(t.Fixed) {
			hi[i] = Length(t.Fixed, base, len(tracks))
			if !auto(t) {
				lo[i] = hi[i]
			}
		}
		if fixed(t.Min) {
			lo[i] = Length(t.Min, base, len(tracks))
			hi[i] = max(lo[i], hi[i])
		}
	}
	if len(claims) == 0 {
		return lo, hi
	}
	// Shorter spans are settled first, so a longer one adds only what the
	// tracks it covers do not already have.
	// Items in a fraction come last and together.
	late := func(c Claim) bool {
		return slices.ContainsFunc(tracks[c.At:c.At+c.Span], func(t grid.Track) bool { return t.Flex })
	}
	order := func(c Claim) int {
		if late(c) {
			return len(tracks) + 1
		}
		return c.Span
	}
	claims = slices.Clone(claims)
	slices.SortStableFunc(claims, func(a, b Claim) int { return order(a) - order(b) })
	// A track is settled once it has a size of its own, or once shorter
	// spans have given it one. Longer spans then leave it alone if they
	// cover others that are not.
	settled := make([]bool, len(tracks))
	for i, t := range tracks {
		settled[i] = fixed(t.Fixed)
	}
	raise := func(sizes, by []unit) {
		for i, v := range by {
			sizes[i] += v
			by[i] = 0
		}
	}
	addLo, addHi, wide := make([]unit, len(tracks)), make([]unit, len(tracks)), make([]unit, len(tracks))
	fraction := 0.
	for len(claims) > 0 {
		n := 1
		for n < len(claims) && order(claims[n]) == order(claims[0]) {
			n++
		}
		same := claims[:n]
		claims = claims[n:]
		// Every item takes the least it can be before any asks for its words,
		// and all of them do that before any asks for all it holds. The last
		// step is for a grid as wide as its content.
		for step := range 4 {
			if step == 3 && !content {
				break
			}
			for _, c := range same {
				var least, at []int
				limited, spare := true, unit(0)
				needLo, needHi, needWord, needAll, flexible, flex := c.Min-gap*unit(c.Span-1), c.Max-gap*unit(c.Span-1), c.Word-gap*unit(c.Span-1), c.Max-gap*unit(c.Span-1), 0., false
				for i := c.At; i < c.At+c.Span; i++ {
					t := tracks[i]
					flexible, flex = flexible+t.Fraction, flex || t.Flex
					limited = limited && fixed(t.Fixed) && !t.MinIntrinsic && !t.MinMaxContent
					spare += max(0, hi[i]-lo[i])
					needLo, needHi, needWord, needAll = needLo-lo[i], needHi-hi[i], needWord-lo[i], needAll-lo[i]
					if !fixed(t.Min) && (auto(t) || !fixed(t.Fixed)) {
						least = append(least, i)
					}
				}
				if limited && !c.Firm {
					// An automatic minimum is within a fixed maximum, but for
					// the item's own edges.
					needLo = min(needLo, max(spare, needLo-c.Min+c.Edge))
				}
				if flex && step == 0 {
					// The fractions share what the item has beyond the other tracks.
					share := needHi
					for i := c.At; i < c.At+c.Span; i++ {
						if tracks[i].Flex {
							share += hi[i]
						}
					}
					fraction = max(fraction, float64(share)/max(1, flexible))
				}
				if flex && c.Span > 1 {
					// An item across several tracks asks only the fractions among
					// them for room, each by its share, and only for its own edges
					// or a size its style gives it, unless the grid is as wide as
					// its content.
					var open []int
					total := 0.
					for _, i := range least {
						if tracks[i].Flex {
							open = append(open, i)
							total += tracks[i].Fraction
						}
					}
					if !c.Firm && !content {
						needLo = min(needLo, needLo-c.Min+c.Edge)
					}
					edge, done := 0., unit(0)
					for j, i := range open {
						if total >= 1 {
							edge += float64(needLo) * tracks[i].Fraction / total
						} else {
							edge = float64(needLo) * float64(j+1) / float64(len(open))
						}
						add := unit(math.Round(edge)) - done
						done += add
						if step == 0 {
							addLo[i] = max(addLo[i], add)
						}
					}
					continue
				}
				need := []unit{needLo, needWord, needAll, needAll}[step]
				if need <= 0 {
					continue
				}
				for _, i := range least {
					t := tracks[i]
					all := t.MinMaxContent || t.MaxContent && !t.MinAuto && !t.MinIntrinsic && !t.Min.Set
					words := all || t.MinIntrinsic || t.MinContent && !t.MinAuto && !t.Min.Set
					if step == 0 || step == 1 && words || step == 2 && all || step == 3 && !words {
						at = append(at, i)
					}
				}
				if len(at) == 0 {
					continue
				}
				if step == 3 {
					// Tracks with no minimum but the item's own share the rest
					// of one across several. Those that all have a fixed maximum
					// take no more than it.
					if c.Span == 1 {
						continue
					}
					if limited {
						need = min(need, spare)
					}
					left := func(i int) unit {
						if settled[i] {
							return max(0, hi[i]-lo[i])
						}
						return coord.Unbounded
					}
					for j, v := range ration(need, at, left) {
						wide[at[j]] = max(wide[at[j]], lo[at[j]]+v)
					}
					continue
				}
				adds := make([]unit, c.Span)
				give := func(to []int) {
					need = portion(need, len(to), func(n int) unit {
						if i := to[n]; settled[i] {
							return max(0, hi[i]-lo[i]-adds[i-c.At])
						}
						return coord.Unbounded
					}, func(n int, v unit) { adds[to[n]-c.At] += v })
				}
				// Those whose largest size is that of their content go past it
				// first: of all their content, when that is what is shared out.
				past := slices.DeleteFunc(slices.Clone(at), func(i int) bool {
					return fixed(tracks[i].Fixed) || step == 2 && tracks[i].MinContent
				})
				fits := len(past) > 0
				// The tracks a step leaves alone take what it has left over, if
				// nothing has given them a largest size yet, before those it is
				// for go past theirs. One that is only as wide as its words, or
				// has a limit, does so only if the others have to.
				var rest, others []int
				for i := c.At; i < c.At+c.Span; i++ {
					switch t := tracks[i]; {
					case settled[i] || slices.Contains(at, i):
					case !slices.Contains(least, i):
						if !t.Flex {
							others = append(others, i)
						}
					case !fits || !fixed(t.Fit) && !t.MinContent:
						rest = append(rest, i)
					}
				}
				give(at)
				give(rest)
				give(others)
				if !fits {
					past = at
				}
				for n, i := range past {
					v := need / unit(len(past)-n)
					adds[i-c.At] += v
					need -= v
				}
				for n, v := range adds {
					addLo[c.At+n] = max(addLo[c.At+n], v)
				}
			}
			raise(lo, addLo)
		}
		for i := range hi {
			hi[i] = max(hi[i], lo[i], wide[i])
		}
		for _, c := range same {
			var most []int
			needHi, needWord, flex := c.Max-gap*unit(c.Span-1), c.Word-gap*unit(c.Span-1), false
			for i := c.At; i < c.At+c.Span; i++ {
				needHi, needWord = needHi-hi[i], needWord-hi[i]
				flex = flex || tracks[i].Flex
				if t := tracks[i]; !fixed(t.Fixed) && !t.Flex {
					most = append(most, i)
				}
			}
			if flex && c.Span > 1 {
				continue
			}
			open := func(i int) unit {
				if settled[i] {
					return 0
				}
				return coord.Unbounded
			}
			// Every track takes its share of the item's words, then those
			// that can hold all of it share the rest.
			adds := ration(needWord, most, open)
			var rest, restAt []int
			for j, i := range most {
				needHi -= adds[j]
				if !tracks[i].MinContent {
					rest, restAt = append(rest, i), append(restAt, j)
				}
			}
			for j, v := range ration(needHi, rest, open) {
				adds[restAt[j]] += v
			}
			for j, i := range most {
				add := adds[j]
				if t := tracks[i]; fixed(t.Fit) { // a share of an unknown size is no limit
					add = max(0, min(add, Length(t.Fit, base, len(tracks))-hi[i]))
				}
				addHi[i] = max(addHi[i], add)
			}
		}
		raise(hi, addHi)
		for _, c := range same {
			for i := c.At; i < c.At+c.Span && !late(c); i++ {
				settled[i] = true
			}
		}
	}
	// A fraction is large enough for the smallest size of every track with one.
	for i, t := range tracks {
		if t.Flex {
			fraction = max(fraction, float64(lo[i])/max(1, t.Fraction))
		}
	}
	for i, t := range tracks {
		if t.Flex {
			hi[i] = max(lo[i], unit(math.Round(fraction*t.Fraction)))
		}
	}
	return lo, hi
}

// portion divides space equally among n tracks as far as each has room, and
// returns what is left.
func portion(space unit, n int, room func(int) unit, give func(int, unit)) unit {
	for space > 0 {
		var open []int
		for j := range n {
			if room(j) > 0 {
				open = append(open, j)
			}
		}
		if len(open) == 0 {
			break
		}
		for k, j := range open {
			add := min(space/unit(len(open)-k), room(j))
			give(j, add)
			space -= add
		}
	}
	return max(0, space)
}

// ration divides space equally among tracks, as far as each has room, then
// divides what is left regardless.
func ration(space unit, tracks []int, room func(int) unit) []unit {
	out := make([]unit, len(tracks))
	open := make([]int, 0, len(tracks))
	for space > 0 {
		open = open[:0]
		for j, i := range tracks {
			if out[j] < room(i) {
				open = append(open, j)
			}
		}
		if len(open) == 0 {
			break
		}
		for n, j := range open {
			add := min(space/unit(len(open)-n), room(tracks[j])-out[j])
			out[j] += add
			space -= add
		}
	}
	for j := range out {
		add := max(0, space) / unit(len(out)-j)
		out[j] += add
		space -= add
	}
	return out
}

// Fit chooses track sizes for a known amount of space.
func Fit(tracks []grid.Track, lo, hi []unit, avail, gap unit, stretch bool) []unit {
	sizes := slices.Clone(lo)
	free := avail - gap*unit(len(tracks)-1)
	for _, v := range sizes {
		free -= v
	}
	// Tracks grow equally to their largest useful size.
	for free > 0 {
		var open []int
		for i, t := range tracks {
			if !t.Flex && sizes[i] < hi[i] {
				open = append(open, i)
			}
		}
		if len(open) == 0 {
			break
		}
		for j, i := range open {
			left := unit(len(open) - j)
			add := min(hi[i]-sizes[i], (free+left-1)/left)
			sizes[i] += add
			free -= add
		}
	}
	// Fractions share what is left, except where a minimum is larger.
	var flexible []int
	total := 0.
	for i, t := range tracks {
		if t.Flex {
			flexible = append(flexible, i)
			total += t.Fraction
			free += sizes[i]
		}
	}
	if len(flexible) > 0 {
		for {
			n := len(flexible)
			fraction := float64(free) / max(1, total)
			flexible = slices.DeleteFunc(flexible, func(i int) bool {
				if float64(lo[i]) <= fraction*tracks[i].Fraction {
					return false
				}
				free -= lo[i]
				total -= tracks[i].Fraction
				return true
			})
			if len(flexible) < n {
				continue
			}
			// Edges are rounded instead of sizes, so the total is exact.
			edge, done := 0., unit(0)
			for _, i := range flexible {
				edge += fraction * tracks[i].Fraction
				sizes[i] = unit(math.Round(edge)) - done
				done += sizes[i]
			}
			free -= done
			break
		}
	}
	if stretch && free > 0 {
		var autos []int
		for i, t := range tracks {
			if t.Auto {
				autos = append(autos, i)
			}
		}
		for j, i := range autos {
			add := free / unit(len(autos)-j)
			sizes[i] += add
			free -= add
		}
	}
	return sizes
}
