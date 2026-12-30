package value

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Dimension splits a literal into its number and lower-case unit. The caller
// decides which units are allowed, including whether the unit can be absent.
func Dimension(s string) (float64, string, bool) {
	n := scanNumber(s)
	if n == 0 {
		return 0, "", false
	}
	unit := syntax.ASCIILower(s[n:])
	if unit != "" && unit != "%" && strings.Trim(unit, "abcdefghijklmnopqrstuvwxyz") != "" {
		return 0, "", false
	}
	v, err := Number(s[:n])
	return v, unit, err == nil
}

// Ratio reads a unitless number or a percentage of one.
func Ratio(s string) (float64, bool) {
	v, unit, ok := Dimension(s)
	if unit == "%" {
		return v / 100, ok
	}
	return v, ok && unit == ""
}

// ResolveDimension reads a single number, dimension or calculation in its
// canonical unit. Percentages stand alone. Unresolved units need more context.
func ResolveDimension(s string, units *Units) (float64, int, bool) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "(") {
		v, unit, ok := Dimension(s)
		if !ok || unit == "" {
			return v, KindNumber, ok
		}
		u, ok := mathUnits[unit]
		if !ok {
			return 0, 0, false
		}
		if u.factor != 0 {
			return v * u.factor, u.kind, true
		}
		if units == nil || units.Length == nil {
			return 0, 0, false
		}
		scale, ok := units.Length(unit)
		return v * scale, u.kind, ok
	}
	m, kind, ok := ParseMath(s, false)
	if !ok {
		return 0, 0, false
	}
	m = m.Simplify(units).settled(kind, false)
	if m.op != "" || !m.pixels() {
		return 0, 0, false
	}
	if math.IsNaN(m.value) {
		return 0, kind, true
	}
	return Any.Clamp(m.value), kind, true
}

// CalculatedNumber works out a calculation in a descriptor.
func CalculatedNumber(text string) (float64, bool) {
	if !strings.Contains(text, "(") {
		return 0, false
	}
	size := InitialFontSize
	units := Units{Length: func(unit string) (float64, bool) { return RelativeLength(unit, size, size, 0, 0) }}
	v, kind, ok := ResolveDimension(text, &units)
	return v, ok && kind == KindNumber
}
