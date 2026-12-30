// Package value parses, evaluates and formats CSS numbers, dimensions and calculations.
package value

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Length keeps percentages relative until layout knows the containing width.
type Length struct {
	expr               *Math // a calculation that waits for a percentage's base
	Value              float64
	Percent, Auto, Set bool
	Characters         bool
	CalcSize           bool // an explicit calc-size() still establishes fixed table layout
	Signed             bool // permit negative computed margins
	// Keyword is a size that isn't a length, such as min-content. The length is
	// automatic with one. A name that ends in () has the length as its argument.
	Keyword SizeKeyword
}

// SizeKeyword fits alongside the flags in Length, including the many
// lengths (margins, padding, offsets) that never carry a sizing keyword.
type SizeKeyword uint8

const (
	NoKeyword SizeKeyword = iota
	MinContent
	MaxContent
	FitContent
	Stretch
	Content
	FitContentFunc
	StretchFunc
)

var sizeNames = [...]string{
	MinContent: "min-content", MaxContent: "max-content", Content: "content",
	FitContent: "fit-content", FitContentFunc: "fit-content",
	Stretch: "stretch", StretchFunc: "stretch",
}

func (k SizeKeyword) HasArgument() bool {
	return k == FitContentFunc || k == StretchFunc
}

// Relative widths cannot supply a definite intrinsic flex size.
func (l Length) DependsOnBase() bool {
	return l.Percent || l.expr != nil && l.expr.hasPercent()
}

func (l Length) Pixels(base int) int {
	if l.Signed && l.expr != nil {
		v := l.Evaluate(float64(base))
		if math.IsNaN(v) {
			return 0
		}
		return int(math.Round(max(-16384, min(16384, v))))
	}
	if l.Value < 0 {
		l.Value = -l.Value
		return -int(math.Round(l.CSSPixels(float64(base))))
	}
	return int(math.Round(l.CSSPixels(float64(base))))
}

// CSSPixels preserves fractional sizes for typography and relative units.
func (l Length) CSSPixels(base float64) float64 {
	v := l.Evaluate(base)
	if !(v > 0) {
		return 0
	}
	return min(v, 16384)
}

func Unit(v string, em, root float64, viewport int) (Length, bool) {
	if strings.Contains(v, "(") {
		return Length{}, false
	}
	return ParseLength(v, em, root, viewport)
}

func (l Length) Evaluate(base float64) float64 {
	if l.expr != nil {
		// Clamp only after resolving percentages and evaluating the entire
		// expression, so NaN propagates through nested comparisons.
		result := l.expr.evaluate(base)
		if math.IsNaN(result) {
			return 0
		}
		return max(-maxNumber, min(maxNumber, result))
	}
	if l.Percent {
		return l.Value * base / 100
	}
	return l.Value
}

// Laid evaluates a length for layout. A percentage is in single precision, as in
// Chrome, so that a third of 960px written as 33.333333333333336% is a little
// under 320px.
func (l Length) Laid(base float64) float64 {
	if l.expr == nil && l.Percent {
		return float64(float32(float32(base)*float32(l.Value)) / 100)
	}
	return l.Evaluate(base)
}

func ParseLength(v string, em, root float64, viewport int) (Length, bool) {
	return ParseViewportLength(v, em, root, viewport, 0)
}

// ParseViewportLength resolves viewport units against CSS pixels.
func ParseViewportLength(v string, em, root float64, viewport, height int) (Length, bool) {
	units := Units{Length: func(unit string) (float64, bool) { return RelativeLength(unit, em, root, viewport, height) }}
	if !strings.Contains(v, "(") {
		n := scanNumber(v)
		if n == 0 {
			return Length{}, false
		}
		x, err := strconv.ParseFloat(v[:n], 64)
		if err != nil || !(x >= 0) || math.IsInf(x, 0) {
			return Length{}, false
		}
		unit := syntax.ASCIILower(v[n:])
		if unit == "" {
			return Length{Set: true}, x == 0
		}
		if unit == "px" {
			return Length{Set: true, Value: min(x, maxNumber)}, true
		}
		if unit == "%" {
			return Length{Set: true, Percent: true, Value: x}, true
		}
		m := (&Math{value: x, unit: unit}).Simplify(&units)
		return Length{Set: true, Value: min(m.value, maxNumber)}, m.unit == "px"
	}
	m, kind, ok := ParseMath(v, true)
	if !ok || kind != KindLength {
		return Length{}, false
	}
	m = m.Simplify(&units)
	// A zero length adds nothing to a percentage. Keep a zero percentage,
	// though, since its reference size may still be indefinite.
	if m.op == "+" && len(m.args) == 2 {
		a, b := m.args[0], m.args[1]
		if a.unit == "px" {
			a, b = b, a
		}
		if a.unit == "%" && b.unit == "px" && b.value == 0 {
			m = a
		}
	}
	if m.op == "" && (m.unit == "px" || m.unit == "%") {
		value := m.value
		if math.IsNaN(value) {
			value = 0
		}
		return Length{Set: true, Percent: m.unit == "%", Value: max(-maxNumber, min(maxNumber, value))}, true
	}
	return Length{Set: true, expr: m}, m.pixels()
}

// RelativeLength gives the pixels in one relative unit. Font metrics use the
// fallbacks that CSS allows when no font is at hand. Desktop windows have no
// retractable browser bars, so all the viewport sizes agree.
func RelativeLength(unit string, em, root float64, viewport, height int) (float64, bool) {
	switch unit {
	case "em", "ic":
		return em, true
	case "ex", "ch":
		return em / 2, true
	case "cap":
		return em * 0.7, true
	case "lh":
		return em * 1.2, true
	}
	if tail, ok := strings.CutPrefix(unit, "r"); ok {
		return RelativeLength(tail, root, root, viewport, height)
	}
	side := unit[strings.IndexByte(unit, 'v')+1:]
	if strings.HasPrefix(unit, "cq") {
		// Without a query container these follow the small viewport.
		side = unit[2:]
	}
	size := viewport
	switch side {
	case "w", "i":
		return float64(size) / 100, true
	case "h", "b":
		size = height
	case "min":
		size = min(viewport, height)
	case "max":
		size = max(viewport, height)
	default:
		return 0, false
	}
	return float64(size) / 100, height > 0
}

// pixels reports whether every relative unit in a calculation was resolved.
func (m *Math) pixels() bool {
	if m.op == "" {
		return m.unit == "" || mathUnits[m.unit].factor != 0
	}
	return !slices.ContainsFunc(m.args, func(arg *Math) bool { return !arg.pixels() })
}

func mathSpace(b byte) bool {
	return strings.IndexByte(" \t\r\n\f", b) >= 0
}

func (l Length) CSS() string {
	if !l.Set {
		return ""
	}
	if l.Keyword != NoKeyword {
		name := sizeNames[l.Keyword]
		if l.Keyword.HasArgument() {
			l.Keyword, l.Auto = NoKeyword, false
			return name + "(" + l.CSS() + ")"
		}
		return name
	}
	if l.Auto {
		return "auto"
	}
	if l.expr != nil {
		return l.expr.Text()
	}
	unit := "px"
	if l.Percent {
		unit = "%"
	} else if l.Characters {
		unit = "ch"
	}
	return FormatNumber(l.Value) + unit
}

// Times returns a length that is some number of times as long. A percentage
// stays as it is, as the length that it is a share of changes instead, and so
// does a number of characters, which are measured in the font.
func (l Length) Times(by float64) Length {
	switch {
	case l.expr != nil:
		l.expr = l.expr.times(by)
	case !l.Percent && !l.Characters:
		l.Value *= by
	}
	return l
}

func (m *Math) times(by float64) *Math {
	out := *m
	if m.op == "" && m.unit == "px" {
		out.value *= by
	}
	if m.args != nil {
		out.args = make([]*Math, len(m.args))
		for i, arg := range m.args {
			out.args[i] = arg.times(by)
		}
	}
	return &out
}

var relativeUnit = regexp.MustCompile(`(?i)[0-9.](em|ex|ch|ic|cap|lh|rem|rex|rch|ric|rcap|rlh|cq[a-z]+|[sld]?v[a-z]+|%)|sibling-`)

func HasRelativeUnit(s string) bool { return relativeUnit.MatchString(s) }
