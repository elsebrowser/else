package value

import (
	"errors"
	"math"
	"strconv"
)

// Range holds the values of a property that a real page would use. A page
// may write any number at all, and one that reaches layout or painting sizes
// a loop or a buffer there, so each is read through the range that is sane
// for it. A value outside is brought to the nearest end, as CSS does with
// the result of a calculation.
type Range struct{ Low, High float64 }

// Any is for a number with no narrower range. Its ends are the largest
// values that layout units can hold.
var Any = Range{-maxNumber, maxNumber}

// Clamp returns x within the range. NaN is the lowest value.
func (r Range) Clamp(x float64) float64 {
	if !(x >= r.Low) {
		return r.Low
	}
	return min(x, r.High)
}

// Whole is for a whole number with no narrower range, such as a counter.
var Whole = Range{math.MinInt32, math.MaxInt32}

var errNumber = errors.New("not a number")

// Number reads a number within the range. It refuses the forms that only Go
// reads, which are inf, nan, hexadecimal and digits with underscores.
func (r Range) Number(text string) (float64, error) {
	for i := range len(text) {
		if c := text[i] | 0x20; c >= 'a' && c <= 'z' && c != 'e' || text[i] == '_' {
			return 0, errNumber
		}
	}
	x, err := strconv.ParseFloat(text, 64)
	// A number too large to hold is read as infinite, and clamped.
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, errNumber
	}
	return r.Clamp(x), nil
}

// Whole reads a whole number within the range.
func (r Range) Whole(text string) (int, error) {
	x, err := strconv.Atoi(text)
	// One too large to hold is read as the largest, and clamped.
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, errNumber
	}
	// On 64-bit platforms float64(math.MaxInt) rounds up to 1<<63.
	n := r.Clamp(float64(x))
	if n >= math.MaxInt {
		return math.MaxInt, nil
	}
	if n <= math.MinInt {
		return math.MinInt, nil
	}
	return int(n), nil
}

// Number reads a number that a page wrote, for a value with no narrower
// range. Read every such number with this or with a Range, never with
// strconv, which takes infinity and numbers of any size.
func Number(text string) (float64, error) { return Whole.Number(text) }

// WholeNumber is Number for a whole number.
func WholeNumber(text string) (int, error) { return Whole.Whole(text) }

// Pixels returns a length's pixels within the range. A percentage is of base.
func (r Range) Pixels(l Length, base float64) float64 {
	return r.Clamp(l.CSSPixels(base))
}
