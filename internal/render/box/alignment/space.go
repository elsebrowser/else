// Package alignment distributes layout space in fixed-point units.
package alignment

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"golang.org/x/image/math/fixed"
)

type unit = fixed.Int26_6

// Starts returns where each track begins once spare space is distributed.
func Starts(sizes []unit, avail, gap unit, mode string) []unit {
	free := avail - gap*unit(len(sizes)-1)
	for _, v := range sizes {
		free -= v
	}
	n := unit(len(sizes))
	at, between, mode := distribution(mode, free, n)
	out := make([]unit, n)
	for i, v := range sizes {
		out[i] = at
		// Divide cumulative space so rounding cannot move the final edge.
		if mode == "space-between" && n > 1 && free > 0 {
			out[i] += unit(int64(free) * int64(i) / int64(n-1))
		}
		at += v + gap + between
	}
	return out
}

// Start returns the offset for a single item, including distributed alignment.
func Start(mode string, free unit) unit {
	at, _, _ := distribution(mode, free, 1)
	return at
}

func distribution(mode string, free, n unit) (at, between unit, effective string) {
	mode = strings.TrimPrefix(mode, "unsafe ")
	if rest, safe := strings.CutPrefix(mode, "safe "); safe {
		if mode = rest; free < 0 {
			mode = "start"
		}
	}
	at = offset(mode, free)
	switch mode {
	case "space-around":
		between = max(0, free) / max(1, n)
		at = between / 2
	case "space-evenly":
		between = max(0, free) / (n + 1)
		at = between
	}
	return at, between, mode
}

// Portions divides space in proportion to some weights, or equally when
// they are all zero.
func Portions(space unit, weights []float64) []unit {
	total := 0.
	for _, v := range weights {
		total += v
	}
	out := make([]float64, len(weights))
	for i, v := range weights {
		if total == 0 {
			v = 1
		}
		out[i] = float64(space) * v / cmp.Or(total, float64(len(weights)))
	}
	return Round(out)
}

// Round rounds sizes in units. It rounds edges instead of sizes, so a full line
// stays full.
func Round(sizes []float64) []unit {
	out := make([]unit, len(sizes))
	edge, done := 0., unit(0)
	for i, v := range sizes {
		edge += v
		out[i] = unit(math.Round(edge)) - done
		done += out[i]
	}
	return out
}

func Stretched(mode string) bool { return Ordinary(mode) || mode == "stretch" }

// Ordinary reports whether an alignment is left to the kind of box.
func Ordinary(mode string) bool { return mode == "" || mode == "normal" }

// Mirror returns an alignment as it is when seen in a mirror. Right-to-left
// containers are laid out like others, but measured from their right.
func Mirror(mode string) string {
	rest, side, found := cutLast(mode)
	switch side {
	case "left":
		side = "right"
	case "right":
		side = "left"
	}
	if found {
		return rest + " " + side
	}
	return side
}

func cutLast(s string) (rest, last string, found bool) {
	if i := strings.LastIndexByte(s, ' '); i >= 0 {
		return s[:i], s[i+1:], true
	}
	return "", s, false
}

// Offset returns where one box goes in the space it leaves. One that is too
// big stays at the start unless its alignment is unsafe.
func Offset(mode string, free unit) unit {
	if free < 0 && !strings.HasPrefix(mode, "unsafe ") {
		return 0
	}
	return Start(mode, free)
}

// Resolve self-start and self-end against the item's own axis direction.
func Self(mode string, turned bool) string {
	rest, side, _ := cutLast(mode)
	if side != "self-start" && side != "self-end" {
		return mode
	}
	if (side == "self-end") != turned {
		return strings.TrimSpace(rest + " end")
	}
	return strings.TrimSpace(rest + " start")
}

// In a vertical RTL container, logical start is at the bottom.
// Flex-start already follows the mapped flex direction.
func FlipLogical(mode string) string {
	prefix, side, _ := cutLast(mode)
	switch side {
	case "start":
		return strings.TrimSpace(prefix + " end")
	case "end":
		return strings.TrimSpace(prefix + " start")
	}
	return mode
}

// ReverseMain returns how to justify n items from the other end of a line.
func ReverseMain(justify string, n int) string {
	justify = strings.TrimPrefix(justify, "unsafe ")
	if rest, safe := strings.CutPrefix(justify, "safe "); safe {
		return "safe " + ReverseMain(rest, n)
	}
	switch justify {
	case "", "normal", "stretch", "flex-start":
		return "flex-end"
	case "flex-end":
		return "flex-start"
	case "space-between":
		if n == 1 {
			return "flex-end"
		}
	}
	return justify
}

// ReverseCross returns how to align an item in a line whose cross axis is
// reversed, by wrap-reverse.
func ReverseCross(align string) string {
	rest, safe := strings.CutPrefix(align, "safe ")
	switch rest {
	case "", "normal", "stretch", "flex-start", "baseline":
		rest = "flex-end"
	case "flex-end", "last baseline":
		rest = "flex-start"
	}
	if safe {
		rest = "safe " + rest
	}
	return rest
}

// CrossOffset returns an item's offset from the start of its line's cross axis,
// given the space it leaves there.
func CrossOffset(align string, spare unit, before, after bool) unit {

	switch {
	case before && after:
		return max(0, spare) / 2
	case before:
		return max(0, spare)
	case after:
		return 0
	}
	if rest, safe := strings.CutPrefix(align, "safe "); safe {
		if align = rest; spare < 0 {
			return 0
		}
	}
	return offset(align, spare)
}

func offset(align string, spare unit) unit {
	switch align {
	case "center":
		return spare / 2
	case "end", "flex-end", "right", "last baseline":
		return spare
	}
	return 0
}

// Baseline is the baseline that some of the items of a line or a row are on.
type Baseline struct{ Rise, Drop unit }

// Join adds an item to those on a baseline, given the baseline of its margin
// box.
func (s *Baseline) Join(at, size unit) {
	s.Rise, s.Drop = max(s.Rise, at), max(s.Drop, size-at)
}

// Extent includes the gaps between tracks.
func Extent(sizes []unit, gap unit) unit {
	total := unit(max(0, len(sizes)-1)) * gap
	for _, v := range sizes {
		total += v
	}
	return total
}

// LineStarts returns where each line of a wrapping container starts. The lines
// run from the far end with wrap-reverse.
func LineStarts(sizes []unit, avail, gap unit, mode string, reverse bool) []unit {
	if !reverse {
		return Starts(sizes, avail, gap, mode)
	}
	sizes = slices.Clone(sizes)
	slices.Reverse(sizes)
	out := Starts(sizes, avail, gap, ReverseMain(mode, len(sizes)))
	slices.Reverse(out)
	return out
}
