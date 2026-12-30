package colour

import (
	"encoding/hex"
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/image/colornames"
)

// Context is what a colour takes from the element it is on.
type Context struct {
	Current *Colour // the element's colour, for currentcolor
	Dark    bool    // the scheme that light-dark() and the system colours follow
}

// Read reads a colour, keeping the space it was written in.
func Read(v string, ctx Context) (Colour, bool) {
	return read(asWritten(syntax.ASCIILower(strings.TrimSpace(v))), ctx, 0)
}

func read(v string, ctx Context, depth int) (Colour, bool) {
	open := strings.IndexByte(v, '(')
	if open < 0 {
		return named(v, ctx)
	}
	body, rest, ok := syntax.FunctionArgs(v[open:])
	if !ok || rest != "" || depth > 16 {
		return Colour{}, false
	}
	switch name := v[:open]; name {
	case "color-mix":
		return mix(body, ctx, depth+1)
	case "light-dark":
		pair := syntax.SplitValues(body, true)
		if len(pair) != 2 {
			return Colour{}, false
		}
		light, ok := read(pair[0], ctx, depth+1)
		dark, valid := read(pair[1], ctx, depth+1)
		if ctx.Dark {
			light = dark
		}
		return light, ok && valid
	case "contrast-color":
		c, ok := read(strings.TrimSpace(body), ctx, depth+1)
		return contrast(c), ok
	default:
		return function(name, body, ctx, depth+1)
	}
}

func named(v string, ctx Context) (Colour, bool) {
	switch v {
	case "transparent":
		return Colour{Space: "srgb", Legacy: true}, true
	case "currentcolor":
		if ctx.Current == nil {
			return Colour{}, false
		}
		return *ctx.Current, true
	case "rebeccapurple":
		return Opaque(color.NRGBA{102, 51, 153, 255}), true
	}
	if !strings.HasPrefix(v, "#") {
		if c, ok := System(v, ctx.Dark); ok {
			return Opaque(color.NRGBA(c)), true // these are all opaque
		}
		c, ok := colornames.Map[v]
		return Opaque(color.NRGBA(c)), ok
	}
	v = v[1:]
	if len(v) == 3 || len(v) == 4 {
		var expanded string
		for _, c := range v {
			expanded += string(c) + string(c)
		}
		v = expanded
	}
	if len(v) != 6 && len(v) != 8 {
		return Colour{}, false
	}
	b, err := hex.DecodeString(v)
	if err != nil {
		return Colour{}, false
	}
	if len(b) == 3 {
		b = append(b, 255)
	}
	return Opaque(color.NRGBA{R: b[0], G: b[1], B: b[2], A: b[3]}), true
}

// cutSlash splits at a slash outside parentheses.
func cutSlash(s string) (string, string, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '/':
			if depth == 0 {
				return s[:i], s[i+1:], true
			}
		}
	}
	return s, "", false
}

// channel reads one channel of a colour. Percentages are of reference, which
// is 0 for a hue. Names holds the channels of the origin of a relative colour.
func channel(s string, names map[string]float64, reference float64) (float64, bool) {
	v, ok := names[s]
	switch {
	case ok:
	case strings.Contains(s, "("):
		v, ok = value.Channel(s, names, reference)
	case reference == 0:
		return hueValue(s)
	default:
		return colourValue(s, reference)
	}
	if reference == 0 {
		v = turn(v)
	}
	return v, ok
}

// turn brings a hue within one turn. One too large to tell is none.
func turn(v float64) float64 {
	if math.IsNaN(v) || math.Abs(v) >= 33554400 {
		return 0
	}
	if v = math.Mod(v, 360); v < 0 {
		v += 360
	}
	return v
}

// functions are the colour functions, with what a percentage of each of
// their channels is of: nothing for a hue.
var functions = map[string][3]float64{
	"rgb": {255, 255, 255}, "hsl": {0, 100, 100}, "hwb": {0, 100, 100}, "lab": {100, 125, 125}, "lch": {100, 150, 0},
	"oklab": {1, 0.4, 0.4}, "oklch": {1, 0.4, 0}, "color": {1, 1, 1},
}

var colourChannels = map[string][3]string{
	"rgb": {"r", "g", "b"}, "hsl": {"h", "s", "l"}, "hwb": {"h", "w", "b"}, "lab": {"l", "a", "b"}, "lch": {"l", "c", "h"},
	"oklab": {"l", "a", "b"}, "oklch": {"l", "c", "h"}, "xyz": {"x", "y", "z"}, "color": {"r", "g", "b"},
}

// predefined are the spaces of color(), which color-mix() can also work in.
var predefined = []string{"srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020", "xyz", "xyz-d50", "xyz-d65"}

// shape is how a colour function is written: its name without the a of rgba
// and hsla, the space of its channels and their names in a relative colour.
type shape struct {
	base, space string
	references  [3]float64
	keys        [3]string
}

// shapeOf reads the name of a colour function and the space that color()
// starts with, which is taken from parts.
func shapeOf(name string, parts []string, relative bool) (shape, []string, bool) {
	s := shape{base: name}
	switch name {
	case "rgba":
		s.base = "rgb"
	case "hsla":
		s.base = "hsl"
	}
	var ok bool
	if s.references, ok = functions[s.base]; !ok {
		return s, nil, false
	}
	if relative {
		if len(parts) < 3 {
			return s, nil, false
		}
		parts = parts[2:]
	}
	s.space, s.keys = s.base, colourChannels[s.base]
	switch s.base {
	case "rgb":
		s.space = "srgb"
	case "color":
		if len(parts) != 4 || !slices.Contains(predefined, parts[0]) {
			return s, nil, false
		}
		if s.space, parts = parts[0], parts[1:]; strings.HasPrefix(s.space, "xyz") {
			s.keys = colourChannels["xyz"]
		}
		if s.space == "xyz" {
			s.space = "xyz-d65"
		}
	}
	return s, parts, len(parts) == 3
}

// function reads rgb(), hsl(), hwb(), lab(), lch(), oklab(), oklch() and
// color(), each of which can also change the channels of another colour.
func function(name, body string, ctx Context, depth int) (Colour, bool) {
	if name == "rgb" || name == "rgba" || name == "hsl" || name == "hsla" {
		if parts := syntax.SplitTop(body, ','); len(parts) > 1 {
			return commas(strings.TrimSuffix(name, "a"), parts)
		}
	}
	channels, opacity, translucent := cutSlash(body)
	parts := syntax.SplitValues(strings.TrimSpace(channels), false)
	relative := len(parts) > 1 && parts[0] == "from"
	how, values, ok := shapeOf(name, parts, relative)
	if !ok {
		return Colour{}, false
	}
	out := Colour{Space: how.space, Alpha: 1}
	var names map[string]float64
	var origin Colour
	if relative {
		if origin, ok = read(parts[1], ctx, depth); !ok {
			return Colour{}, false
		}
		origin = origin.To(how.space)
		from := origin.channels()
		if how.base == "rgb" {
			from = each(from, func(v float64) float64 { return v * 255 })
		}
		names = map[string]float64{how.keys[0]: from[0], how.keys[1]: from[1], how.keys[2]: from[2], "alpha": origin.alpha()}
		out.Alpha, out.Missing[3] = origin.Alpha, origin.Missing[3]
	} else {
		out.Legacy = how.base == "rgb" || how.base == "hsl" || how.base == "hwb"
	}
	for i, part := range values {
		// A channel that the origin does not have is not in the result either.
		if k := slices.Index(how.keys[:], part); part == "none" || relative && k >= 0 && origin.Missing[k] {
			out.Missing[i] = true
			continue
		}
		if out.C[i], ok = channel(part, names, how.references[i]); !ok {
			return Colour{}, false
		}
	}
	if opacity = strings.TrimSpace(opacity); translucent {
		if out.Missing[3] = opacity == "none" || relative && opacity == "alpha" && origin.Missing[3]; out.Missing[3] {
			out.Alpha = 0
		} else if out.Alpha, ok = channel(opacity, names, 1); !ok {
			return Colour{}, false
		}
	}
	out.Alpha = min(1, max(0, out.Alpha))
	switch how.base {
	case "rgb":
		out.C = each(out.C, func(v float64) float64 {
			if !relative {
				v = min(255, max(0, v))
			}
			return v / 255
		})
	case "hsl":
		if !relative {
			out.C[1] = max(0, out.C[1])
		}
	case "lab", "lch", "oklab", "oklch":
		out.C[0] = min(how.references[0], max(0, out.C[0]))
		if how.references[2] == 0 {
			out.C[1] = max(0, out.C[1])
		}
	}
	return out, true
}

// commas reads the older form of rgb() and hsl(), with commas between
// channels that are all numbers or all percentages.
func commas(base string, parts []string) (Colour, bool) {
	if len(parts) != 3 && len(parts) != 4 {
		return Colour{}, false
	}
	out := Colour{Space: "srgb", Alpha: 1, Legacy: true}
	if base == "hsl" {
		out.Space = "hsl"
	}
	percentages := false
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "none" || part == "" || strings.ContainsAny(part, " \t\n\r\f/") {
			return Colour{}, false
		}
		percent := strings.HasSuffix(part, "%")
		if strings.Contains(part, "(") {
			_, kind, _, ok := value.ReadNumber(part, false)
			percent = ok && kind == value.KindPercent
		}
		reference := 255.0
		switch {
		case i == 3:
			reference = 1
		case base == "hsl" && i == 0:
			reference = 0
		case base == "hsl":
			if reference = 100; !percent {
				return Colour{}, false
			}
		case i > 0 && percent != percentages:
			return Colour{}, false
		}
		percentages = percent
		x, ok := channel(part, nil, reference)
		if !ok {
			return Colour{}, false
		}
		switch {
		case i == 3:
			out.Alpha = min(1, max(0, x))
		case base == "hsl":
			if out.C[i] = x; i == 1 {
				out.C[i] = max(0, x)
			}
		default:
			out.C[i] = min(255, max(0, x)) / 255
		}
	}
	return out, true
}
