package value

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Numeric describes how a property reads its numbers.
type Numeric struct {
	Integer   bool // round a calculation to a whole number
	Positive  bool // raise a negative calculation to zero
	Specified bool // keep relative units and calc(), as scripts read them back
	// Kinds of number the property takes, or none to accept any. Percentages
	// only mix with lengths in properties that take both.
	Kinds []int
}

// kinds gives what a calculation may be inside a function of the value.
func (how Numeric) kinds(functions []string) []int {
	if len(functions) == 0 {
		return how.Kinds
	}
	switch functions[len(functions)-1] {
	case "rotate", "rotatex", "rotatey", "rotatez", "skew", "skewx", "skewy":
		return []int{KindAngle}
	case "matrix", "matrix3d":
		return []int{KindNumber}
	case "scale", "scalex", "scaley", "scalez":
		return []int{KindNumber, KindPercent}
	case "translate", "translatex", "translatey", "translate3d":
		return []int{KindLength, KindPercent}
	case "translatez", "perspective", "blur":
		return []int{KindLength}
	case "color-mix":
		return []int{KindPercent}
	case "from", "rgb", "rgba", "color", "lab", "lch", "oklab", "oklch":
		return []int{KindNumber, KindPercent, KindAngle}
	}
	return nil
}

// ResolveNumbers replaces the math functions in a value with their results
// and its relative lengths with pixels, so that the property parsers only see
// plain numbers and calculations that wait for a percentage's base. It fails
// when a math function is malformed.
func ResolveNumbers(value string, units *Units, how Numeric) (string, bool) {
	if !strings.ContainsAny(value, "0123456789(") {
		return value, true
	}
	var out strings.Builder
	copied, i := 0, 0
	var functions []string
	replace := func(end int, text string) {
		out.WriteString(value[copied:i])
		out.WriteString(text)
		i, copied = end, end
	}
	for i < len(value) {
		c := value[i]
		switch {
		case c == '"' || c == '\'':
			for i++; i < len(value) && value[i] != c; i++ {
				if value[i] == '\\' {
					i++
				}
			}
			i++
			continue
		case c == '#' || c == '\\' || c == '@':
			i++
			i += max(scanName(value[i:]), 0)
			continue
		case strings.HasPrefix(value[i:], "/*"):
			end := strings.Index(value[i+2:], "*/")
			if end < 0 {
				i = len(value)
			} else {
				i += end + 4
			}
			continue
		}
		if n := scanNumber(value[i:]); n > 0 {
			size := scanName(value[i+n:])
			unit := syntax.ASCIILower(value[i+n : i+n+size])
			known, ok := mathUnits[unit]
			if ok && known.kind == KindLength && !how.Specified && (unit != "px" || value[i+n:i+n+size] != "px") {
				if x, err := strconv.ParseFloat(value[i:i+n], 64); err == nil {
					if r := (&Math{value: x, unit: unit}).Simplify(units); r.unit == "px" {
						replace(i+n+size, plainNumber(r.value)+"px")
						continue
					}
				}
			}
			if ok && known.kind != KindLength && known.factor != 0 && known.factor != 1 && !how.Specified {
				if x, err := strconv.ParseFloat(value[i:i+n], 64); err == nil {
					replace(i+n+size, plainNumber(x*known.factor)+known.name)
					continue
				}
			}
			i += n + size
			continue
		}
		n := scanName(value[i:])
		if n == 0 {
			if c == '(' {
				functions = append(functions, "")
			} else if c == ')' && len(functions) > 0 {
				functions = functions[:len(functions)-1]
			}
			i++
			continue
		}
		if i+n >= len(value) || value[i+n] != '(' {
			i += n
			continue
		}
		name := syntax.ASCIILower(value[i : i+n])
		if name == "url" || name == "src" || strings.HasPrefix(name, "--") || name == "var" || name == "attr" {
			_, rest, ok := syntax.FunctionArgs(value[i+n:])
			if !ok {
				return value, true
			}
			i = len(value) - len(rest)
			continue
		}
		if !IsMathFunction(name) {
			i += n + 1
			if colour := strings.TrimLeft(value[i:], " \t\n\r\f"); name != "shape" && len(colour) > 5 && syntax.ASCIILower(colour[:4]) == "from" && scanName(colour) == 4 {
				name = "from" // a relative colour
			}
			functions = append(functions, name)
			continue
		}
		_, rest, ok := syntax.FunctionArgs(value[i+n:])
		if !ok {
			rest = ""
		}
		end := len(value) - len(rest)
		kinds := how.kinds(functions)
		var names func(string) *Math
		if len(functions) > 0 && functions[len(functions)-1] == "from" {
			names = func(name string) *Math {
				if !slices.Contains(channels, name) {
					return nil
				}
				return &Math{op: "channel", mode: name}
			}
		}
		m, kind, ok := parseMath(value[i:end], kinds == nil || slices.Contains(kinds, KindLength) && slices.Contains(kinds, KindPercent), names)
		if !ok && len(functions) > 0 && strings.HasSuffix(functions[len(functions)-1], "conic-gradient") && strings.Contains(value[i:end], "%") {
			if angle, ok := AnglePercentage(value[i:end], how.Specified); ok {
				replace(end, angle)
				continue
			}
		}
		if !ok || kinds != nil && !slices.Contains(kinds, kind) {
			return "", false
		}
		if how.Specified {
			units = nil
		}
		m = m.Simplify(units)
		m = m.settled(kind, slices.Contains(kinds, KindLength))
		if how.Specified {
			replace(end, m.Text())
			continue
		}
		if m.op != "" {
			replace(end, m.Text())
			continue
		}
		v := m.value
		if math.IsNaN(v) || kind == KindAngle && math.IsInf(v, 0) {
			v = 0
		}
		if how.Positive || kind == KindResolution && len(functions) > 0 && (functions[len(functions)-1] == "image-set" || functions[len(functions)-1] == "-webkit-image-set") {
			v = max(v, 0)
		}
		if how.Integer && m.unit == "" {
			v = math.Floor(v + 0.5)
		}
		limit := float64(maxNumber)
		if kind == KindPercent && slices.Contains(kinds, KindNumber) && !slices.Contains(kinds, KindLength) {
			// A percentage representing a ratio is divided by 100.
			limit *= 100
		}
		v = max(-limit, min(limit, v))
		text := plainNumber(v) + m.unit
		if rest != "" && (scanNumber(rest) > 0 || scanName(rest) > 0 || rest[0] == '%') {
			text += " " // the bracket had kept what follows apart
		}
		replace(end, text)
	}
	if copied == 0 {
		return value, true
	}
	out.WriteString(value[copied:])
	return out.String(), true
}

var channels = strings.Fields("r g b h s l w a c x y z alpha")

// Channel evaluates a calculation in a colour. A percentage is of reference,
// which is 0 for a hue.
func Channel(s string, names map[string]float64, reference float64) (float64, bool) {
	m, kind, ok := parseMath(s, false, func(name string) *Math {
		v, ok := names[name]
		if !ok {
			return nil
		}
		return &Math{value: v}
	})
	hue := reference == 0
	if !ok || kind != KindNumber && !(kind == KindPercent && !hue) && !(kind == KindAngle && hue) {
		return 0, false
	}
	m = m.Simplify(nil)
	if m.op != "" && !m.definite() {
		return 0, false
	}
	v := m.evaluate(reference)
	if hue {
		v = math.Mod(v, 360)
	}
	if math.IsNaN(v) {
		v = 0
	}
	return max(-maxNumber, min(maxNumber, v)), true
}

// Infinite results become the largest value that layout units can hold.
const maxNumber = 33554400

func plainNumber(v float64) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// ReadNumber reads a value that is one number, dimension or calculation, and
// reports what kind it is. Percentages in a calculation count as lengths when
// asLength is set.
func ReadNumber(s string, asLength bool) (text string, kind int, integer, ok bool) {
	if n := scanNumber(s); n > 0 {
		unit := syntax.ASCIILower(s[n:])
		if unit == "" {
			return s, KindNumber, !strings.ContainsAny(s, ".eE"), true
		}
		known, ok := mathUnits[unit]
		return s[:n] + unit, known.kind, false, ok
	}
	m, kind, ok := ParseMath(s, asLength)
	if !ok {
		return "", 0, false, false
	}
	return m.Simplify(nil).settled(kind, asLength).Text(), kind, kind == KindNumber, true
}

// Radians reads a CSS angle or unitless zero.
func Radians(v string) (float64, bool) {
	if v == "0" {
		return 0, true
	}
	degrees, kind, ok := ResolveDimension(v, nil)
	return degrees * math.Pi / 180, ok && kind == KindAngle
}

// Plain writes a decimal without rounding or exponent notation.
func Plain(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// Factor reads a nonnegative flex or track factor.
func Factor(v string) (float64, bool) {
	x, err := Number(v)
	return x, err == nil && x >= 0
}

func Degrees(v string) (float64, bool) {
	x, ok := Radians(v)
	return math.Round(x*180/math.Pi*1e6) / 1e6, ok
}
