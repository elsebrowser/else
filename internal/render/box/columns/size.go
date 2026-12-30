package columns

import (
	"golang.org/x/image/math/fixed"
)

type unit = fixed.Int26_6

// Width returns the used width, count and step. Zero width or count means auto.
func Width(w, gap, width unit, n int) (unit, int, unit) {
	if width > 0 {
		fits := max(1, int((w+gap)/(width+gap)))
		// Independently rounded fractional widths and gaps can push an
		// exact fit just past the available width (e.g. 2ch + 4ch + 2ch).
		if n == fits+1 && (width%fixed.I(1) != 0 || gap%fixed.I(1) != 0) &&
			int64(n)*int64(width+gap)-int64(w+gap) <= int64(n) {
			fits = n
		}
		if n == 0 || fits < n {
			n = fits
		}
	}
	n = max(1, n)
	each := max(0, (w-gap*unit(n-1))/unit(n))
	return each, n, each + gap
}

// Balance finds the smallest height that fits. The probe reports the
// space actually used on success or the minimum extra space needed on failure.
func Balance(lo, hi unit, probe func(unit) (fits bool, space unit)) unit {
	for lo < hi {
		mid := (lo + hi) / 2
		if fits, used := probe(mid); fits {
			hi = min(mid, max(lo, used))
		} else {
			lo = mid + max(1, used)
		}
	}
	return hi
}
