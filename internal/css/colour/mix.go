package colour

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// InterpolationMethod reads the space and the way round the hues that color-mix() starts
// with, and how they are written back.
func InterpolationMethod(text string) (space, hue string, ok bool) {
	fields := strings.Fields(text)
	if len(fields) < 2 || fields[0] != "in" {
		return "", "", false
	}
	space, hue = fields[1], "shorter"
	if space == "xyz" {
		space = "xyz-d65"
	}
	if _, known := functions[space]; !known && !slices.Contains(predefined, space) || space == "rgb" || space == "color" {
		return "", "", false
	}
	switch len(fields) {
	case 2:
		return space, hue, true
	case 4:
		hue = fields[2]
		return space, hue, fields[3] == "hue" && hueChannel(space) >= 0 && slices.Contains([]string{"shorter", "longer", "increasing", "decreasing"}, hue)
	}
	return "", "", false
}

// share splits one argument of color-mix() into its colour and how much of
// it there is, which may come first and is empty if it is left out.
func share(part string) (colour, amount string, ok bool) {
	fields := syntax.SplitValues(part, false)
	portion := func(s string) bool {
		return strings.HasSuffix(s, "%") || strings.Contains(s, "(") && !known(s)
	}
	switch {
	case len(fields) == 1:
		return fields[0], "", fields[0] != ""
	case len(fields) != 2:
		return "", "", false
	case portion(fields[0]) && !portion(fields[1]):
		return fields[1], fields[0], true
	case portion(fields[1]) && !portion(fields[0]):
		return fields[0], fields[1], true
	}
	return "", "", false
}

// known is whether a function is one that makes a colour.
func known(s string) bool {
	name, _, _ := strings.Cut(s, "(")
	switch name {
	case "color-mix", "light-dark", "contrast-color", "rgba", "hsla":
		return true
	}
	_, ok := functions[name]
	return ok
}

// weights gives each colour of a mix its share out of 100. A colour with
// none written takes an equal part of what the others leave.
func weights(amounts []float64, written []bool) {
	sum, bare := 0.0, 0
	for i, w := range amounts {
		if written[i] {
			sum += w
		} else {
			bare++
		}
	}
	for i := range amounts {
		if !written[i] {
			amounts[i] = max(0, (100-sum)/float64(bare))
		}
	}
}

// mix implements color-mix() in any colour space, interpolating
// premultiplied channels and taking the hues the way round that is asked for.
func mix(body string, ctx Context, depth int) (Colour, bool) {
	parts := syntax.SplitValues(body, true)
	space, hue := "oklab", "shorter"
	if len(parts) > 0 && strings.HasPrefix(parts[0], "in ") {
		var ok bool
		if space, hue, ok = InterpolationMethod(parts[0]); !ok {
			return Colour{}, false
		}
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return Colour{}, false
	}
	colours := make([]Colour, len(parts))
	amounts, written := make([]float64, len(parts)), make([]bool, len(parts))
	for i, part := range parts {
		text, amount, ok := share(part)
		if !ok {
			return Colour{}, false
		}
		if amount != "" {
			w, unit, valid := value.Dimension(amount)
			if !valid || unit != "%" {
				return Colour{}, false
			}
			// A share written outside these is refused before it gets here,
			// so this one was calculated.
			amounts[i], written[i] = min(100, max(0, w)), true
		}
		if colours[i], ok = read(text, ctx, depth); !ok {
			return Colour{}, false
		}
	}
	weights(amounts, written)
	// Each colour is mixed into those before it by its share of them all.
	out, total := colours[0].To(space), amounts[0]
	out.Legacy = false
	for i, c := range colours[1:] {
		total += amounts[i+1]
		t := 0.5
		if total > 0 {
			t = amounts[i+1] / total
		}
		out = Blend(out, c.To(space), t, hue)
	}
	// Shares that come to less than the whole leave the rest transparent.
	out.Alpha *= min(1, total/100)
	return out, true
}

// Blend is the colour a share t of the way from a to b, which are in the
// same space. A channel missing from one is that of the other.
func Blend(a, b Colour, t float64, method string) Colour {
	out := Colour{Space: a.Space}
	for i := range 3 {
		switch {
		case a.Missing[i] && b.Missing[i]:
			out.Missing[i] = true
		case a.Missing[i]:
			a.C[i] = b.C[i]
		case b.Missing[i]:
			b.C[i] = a.C[i]
		}
	}
	switch {
	case a.Missing[3] && b.Missing[3]:
		out.Missing[3] = true
		a.Alpha, b.Alpha = 1, 1
	case a.Missing[3]:
		a.Alpha = b.Alpha
	case b.Missing[3]:
		b.Alpha = a.Alpha
	}
	hue := hueChannel(a.Space)
	if hue >= 0 && !out.Missing[hue] {
		switch d := b.C[hue] - a.C[hue]; {
		case method == "shorter" && d > 180, method == "longer" && d > 0 && d < 180, method == "decreasing" && d > 0:
			a.C[hue] += 360
		case method == "shorter" && d < -180, method == "longer" && d > -180 && d <= 0, method == "increasing" && d < 0:
			b.C[hue] += 360
		}
	}
	alpha := min(1, a.Alpha*(1-t)+b.Alpha*t)
	for i := range 3 {
		switch {
		case out.Missing[i]:
		case i == hue:
			out.C[i] = turn(a.C[i]*(1-t) + b.C[i]*t)
		case alpha > 0:
			out.C[i] = (a.C[i]*a.Alpha*(1-t) + b.C[i]*b.Alpha*t) / alpha
		}
	}
	if !out.Missing[3] {
		out.Alpha = alpha
	}
	return out
}

// Between is the colour part of the way from one to another, as an animation
// shows it: in sRGB for two that are written in the old ways, and in Oklab for
// any others. It is false for one that depends on the element it is on.
func Between(from, to string, part float64) (string, bool) {
	a, okA := Read(from, Context{})
	b, okB := Read(to, Context{})
	if !okA || !okB {
		return "", false
	}
	if a.Legacy && b.Legacy {
		// Legacy colours interpolate from their computed 8-bit channels.
		a, b = Opaque(a.NRGBA()), Opaque(b.NRGBA())
		part = math.Round(part*1e5) / 1e5 // an easing is only as exact as it is written
		out := Blend(a.To("srgb"), b.To("srgb"), part, "shorter")
		out.Legacy = true
		return out.Text(), true
	}
	return Blend(a.To("oklab"), b.To("oklab"), part, "shorter").Text(), true
}
