// Package coord shares fixed-point layout conversions and limits.
package coord

import "golang.org/x/image/math/fixed"

type unit = fixed.Int26_6

const (
	Unbounded unit = 1 << 26 // a width with no limit
	Endless   unit = 1 << 30 // a height with no limit, which a long page can near
)

// Units converts pixels, dropping what is less than a 64th so that shares of
// a width never add up to more than it.
func Units(v float64) unit {
	if v < 0 {
		return -Units(-v)
	}
	return unit(min(v*64+1e-4, float64(Endless)))
}

func Pixels(v unit) float64 { return float64(v) / 64 }
