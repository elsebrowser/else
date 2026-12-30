package style

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/property"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/background"
	"github.com/elsebrowser/else/internal/css/style/shape"
	short "github.com/elsebrowser/else/internal/css/style/shorthand"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

func insetEnds(from, to string, size float64) (string, string) {
	if from != to {
		auto := cssvalue.Plain(max(1, math.Round(size/20))) + "px"
		if from == "auto" {
			from = auto
		}
		if to == "auto" {
			to = auto
		}
	}
	return from, to
}

// Pair corresponding edges before interpolation or additive composition.
// The fill flag belongs to the entire slice, not to an individual edge.
func borderImageEdges(text string) string {
	v, fill := strings.CutSuffix(text, " fill")
	t, ok := syntax.Tokens(v)
	if !ok {
		return text
	}
	sides, ok := short.Sides(t)
	if !ok {
		return text
	}
	if fill {
		sides = append(sides, "fill")
	}
	return strings.Join(sides, " ")
}

func clampNonnegativeComponents(text string) string {
	fields := syntax.SplitValues(text, false)
	for i, field := range fields {
		if n, u, ok := cssvalue.Dimension(field); ok && n < 0 {
			fields[i] = "0" + u
		}
	}
	return strings.Join(fields, " ")
}

// still is whether a value of the transform property has no functions.
func still(text string) bool {
	switch syntax.ASCIILower(strings.TrimSpace(text)) {
	case "none", "initial", "unset":
		return true
	}
	return false
}

// mix returns the value of a property part of the way from one value to
// another. The two are mixed number by number if they are written alike, and
// otherwise the value changes over in the middle.
func (a *resolver) mix(name, from, to string, part float64) string {
	if from == to {
		return from
	}
	if name == "transform" {
		if still(from) {
			from = "none"
		}
		if still(to) {
			to = "none"
		}
	}
	kind := properties[standardName(name)].Interpolation
	if kind == property.InterpolateDiscrete {
		// Only gradients with matching functions and compatible stops
		// can interpolate. Keep other image changes discrete.
		if name == "background-image" && background.IsGradient(from) && background.IsGradient(to) {
			x, okX := syntax.Tokens(from)
			y, okY := syntax.Tokens(to)
			if okX && okY && len(x) == 1 && len(y) == 1 {
				if result, ok := anim.MixToken(x[0], y[0], part); ok {
					return result
				}
			}
		}
		if part < .5 {
			return from
		}
		return to
	}
	switch name {
	case "font-variation-settings", "transform":
		// The easing function is serialized with limited precision.
		part = math.Round(part*1e6) / 1e6
	case "letter-spacing":
		if from == "normal" {
			from = "0px"
		}
		if to == "normal" {
			to = "0px"
		}
	case "rotate":
		if text, ok := anim.Rotate(from, to, part, false); ok {
			return text
		}
	case "outline-width":
		// Cubic easing values can land just short of an integer pixel.
		part = math.Round(part*1e5) / 1e5
	case "offset-position", "offset-anchor", "offset-distance":
		if name == "offset-distance" && (part == 0 && strings.HasSuffix(from, "%") || part == 1 && strings.HasSuffix(to, "%")) {
			break
		}
		x, okX := syntax.Tokens(inNumbers(name, from))
		y, okY := syntax.Tokens(inNumbers(name, to))
		if okX && okY {
			if result, ok := anim.MixTokens(x, y, part); ok {
				return result
			}
		}
	case "offset-path":
		if path, ok := mixMotionPaths(from, to, part); ok {
			return path
		}
	case "text-decoration-inset":
		pair := func(v string) string {
			if len(syntax.SplitValues(v, false)) == 1 {
				return v + " " + v
			}
			return v
		}
		from, to = pair(from), pair(to)
		fallthrough
	case "text-decoration-thickness", "text-underline-offset":
		if strings.Contains(from+to, "%") {
			x, okX := syntax.Tokens(from)
			y, okY := syntax.Tokens(to)
			if okX && okY {
				if result, ok := anim.MixTokens(x, y, part); ok {
					return result
				}
			}
		}
	}
	if part != 1 && trackList(name) {
		if out, ok := anim.MixTracks(from, to, part); ok {
			return out
		}
		if part >= .5 {
			return to
		}
		return from
	}
	if name == "box-shadow" || name == "text-shadow" {
		if out, ok := anim.MixShadows(Specified, name, from, to, part); ok {
			return out
		}
	}
	if name == "clip-path" || name == "shape-outside" || name == "offset-path" && !strings.Contains(from+to, "ray(") {
		// Discard easing noise before extrapolating lengths and arc flags.
		part = math.Round(part*1e6) / 1e6
		if ends := part == 0 || part == 1; !ends || shape.Redrawn(name, from, to) {
			out, ok := readShape.Join(name, from, to, part, func(a, b []syntax.Token) (string, bool) { return anim.MixTokens(a, b, part) })
			if ok {
				if out, ok := Specified(name, out); ok {
					return shape.Interpolated(out)
				}
			}
		}
		if part < .5 {
			return from
		}
		return to
	}
	if kind == property.InterpolateLayers {
		from, to = anim.BackgroundEnds(name, from, to)
	}
	// Individual transforms interpolate from the identity even at
	// progress zero, retaining the dimensions of both endpoints.
	if !filterList(name) && (name != "transform" || from != "none" && to != "none") && name != "scale" && name != "translate" && name != "border-image-width" && kind != property.InterpolateLayers {
		if part == 0 {
			return from
		}
		if part == 1 {
			return to
		}
	}
	if kind == property.InterpolateEdges {
		from, to = borderImageEdges(from), borderImageEdges(to)
	}
	from, to = inNumbers(name, from), inNumbers(name, to)
	if strings.HasPrefix(name, "--") {
		return a.registered[name].Mix(from, to, part)
	}
	// What shows at either end shows all the way.
	switch {
	case name == "visibility" && (from == "visible" || to == "visible"):
		return "visible"
	case name == "display" && from == "none":
		// A box is there for as long as it is on its way in or out.
		if part <= 0 {
			return from
		}
		return to
	case name == "display" && to == "none":
		if part >= 1 {
			return to
		}
		return from
	case name == "overlay":
		if part <= 0 || part < 1 && from == "auto" {
			return from
		}
		return to
	case name == "content-visibility" && (from == "hidden" || to == "hidden"):
		// What is in the element shows until the very end.
		switch {
		case part <= 0:
			return from
		case part >= 1 || from == "hidden":
			return to
		}
		return from
	}
	x, okX := syntax.Tokens(from)
	y, okY := syntax.Tokens(to)
	if okX && okY {
		// A sum that comes to less than a property takes is the least it takes.
		if _, below := Specified(name, "-1px"); !below {
			for _, t := range [][]syntax.Token{x, y} {
				if len(t) == 1 && anim.IsMath(t[0]) {
					if text := "max(0px, " + t[0].Text + ")"; strings.Contains(t[0].Text, "calc") {
						// Keep sums linear when their terms cannot go below zero.
						if m, kind, ok := cssvalue.ParseMath(t[0].Text, true); ok && kind == cssvalue.KindLength && m.Simplify(nil).NonnegativeSum() {
							continue
						}
						if _, ok := Specified(name, text); ok {
							if list, ok := syntax.Tokens(text); ok {
								t[0] = list[0]
							}
						}
					}
				}
			}
		}
		if name == "transform" {
			if from == "none" {
				x = nil
			} else if to == "none" {
				y = nil
			}
			if out, ok := anim.MixTransforms(x, y, part); ok {
				return out
			}
			if part < .5 {
				return from
			}
			return to
		}
		// What starts from nothing starts from the same functions at rest.
		if from == "none" {
			x = anim.Identity(name, y)
		} else if to == "none" {
			y = anim.Identity(name, x)
		}
		// Transform lists of unequal length match the remaining functions
		// against their identities. Individual transforms omit trailing axes.
		if len(x) < len(y) {
			x = anim.ExtendTransform(name, x, y)
		} else if len(y) < len(x) {
			y = anim.ExtendTransform(name, y, x)
		}
		if out, ok := anim.MixTokens(x, y, part); ok {
			if filterList(name) {
				if strings.Contains(out, "url(") {
					if part < .5 {
						return from
					}
					return to
				}
				return clampFilters(out)
			}
			if kind == property.InterpolateEdges || name == "font-size-adjust" {
				return clampNonnegativeComponents(out)
			}
			if kind == property.InterpolateLayers && strings.HasSuffix(name, "-size") && (part < 0 || part > 1) {
				out = anim.ClampBackgroundSize(out)
			}
			// Easing can overshoot a property's range.
			switch kind {
			case property.InterpolateNonnegative:
				if v, unit, ok := cssvalue.Dimension(out); ok && v < 0 {
					return "0" + unit
				}
			case property.InterpolateInteger:

				if v, err := cssvalue.Number(out); err == nil {
					out = cssvalue.Plain(math.Floor(v + .5))
				}
			}
			if _, ok := Specified(name, out); ok {
				return out
			}
		}
	}
	if part < .5 {
		return from
	}
	return to
}

// inNumbers writes a value with numbers in place of the keywords that stand for
// them, to be mixed with another.
func inNumbers(name, value string) string {
	if name == "font-variation-settings" {
		if text, ok := Specified(name, value); ok && !syntax.WideKeyword(text) && !undetermined(text) {
			return computedSettings(nil, text)
		}
	}
	if filterList(name) {
		return computedFilter(nil, value)
	}
	if name == "outline-width" {
		switch syntax.ASCIILower(value) {
		case "hairline", "thin":
			return "1px"
		case "medium":
			return "3px"
		case "thick":
			return "5px"
		}
	}
	switch name {
	case "offset-path":
		// An omitted ray size and an explicit closest-side are equivalent.
		if strings.HasPrefix(value, "ray(") {
			return tidyMotionPath(value)
		}
	case "offset-position", "offset-anchor":
		if v, ok := Specified(name, value); ok {
			c := Computed{Inherited: Initial()}
			return computedMotionPosition(&c, v)
		}
	case "offset-rotate":
		if v, ok := Specified(name, value); ok {
			if v == "auto" || v == "auto 0deg" {
				return "auto 0deg"
			}
			return computedMotionRotation(nil, v)
		}
	}
	if name == "perspective-origin" || name == "object-position" {
		if fields := syntax.SplitValues(value, false); len(fields) == 4 {
			if xy := cssvalue.FromEdges(fields); len(xy) == 2 {
				value = strings.Join(xy, " ")
			}
		}
		return anim.OriginLengths(value)
	}
	if name == "transform-origin" {
		return anim.OriginLengths(value)
	}
	return fontNumber(name, value)
}

// fontNumber is the number that a keyword of a font property stands for.
func fontNumber(name, value string) string {
	if name == "font-stretch" {
		name = "font-width"
	}
	if name == "font-size-adjust" {
		return strings.TrimPrefix(value, "ex-height ")
	}
	low := syntax.ASCIILower(value)
	switch {
	case name == "font-weight" && low == "normal":
		return "400"
	case name == "font-weight" && low == "bold":
		return "700"
	case name == "font-style" && low == "normal":
		return "oblique 0deg"
	case name == "font-style" && low == "oblique":
		return "oblique 14deg"
	case name == "font-width" && low == "normal":
		return "100%"
	case name == "font-width" && cssvalue.FontWidthPercent(low) != 0:
		return cssvalue.Plain(cssvalue.FontWidthPercent(low)) + "%"
	}
	return value
}

// combine puts a value on top of the one that is under it, which for lists of
// functions or shadows is to put it after them unless they accumulate.
func combine(name, under, value string, accumulate bool) (string, bool) {
	kind := properties[standardName(name)].Interpolation
	if name == "font-variation-settings" {
		under, value = inNumbers(name, under), inNumbers(name, value)
	}
	if name == "font-size-adjust" {
		under, value = strings.TrimPrefix(under, "ex-height "), strings.TrimPrefix(value, "ex-height ")
		if value == "none" {
			return value, true
		}
	}
	if under == "none" || under == "" {
		return value, true
	}
	if value == "none" {
		if name == "perspective" {
			return value, true
		}
		return under, true
	}
	if filterList(name) || name == "offset-path" {
		under, value = inNumbers(name, under), inNumbers(name, value)
	}
	if name == "rotate" {
		return anim.Rotate(under, value, 0, true)
	}
	if kind == property.InterpolateLayers {
		under, value = anim.BackgroundEnds(name, under, value)
	}
	if kind == property.InterpolateEdges {
		under, value = borderImageEdges(under), borderImageEdges(value)
	}
	if name == "object-position" || name == "perspective-origin" || name == "transform-origin" || name == "outline-width" || name == "offset-position" || name == "offset-anchor" || name == "offset-rotate" {
		under, value = inNumbers(name, under), inNumbers(name, value)
		if name == "offset-rotate" && strings.HasPrefix(under, "auto ") && strings.HasPrefix(value, "auto ") {
			a, okA := cssvalue.Degrees(under[5:])
			b, okB := cssvalue.Degrees(value[5:])
			if okA && okB {
				return "auto " + cssvalue.Plain(a+b) + "deg", true
			}
		}
	}
	x, okX := syntax.Tokens(under)
	y, okY := syntax.Tokens(value)
	if !okX || !okY {
		return "", false
	}
	if name == "translate" || name == "scale" || name == "transform-origin" {
		if len(x) < len(y) {
			x = anim.ExtendTransform(name, x, y)
		} else if len(y) < len(x) {
			y = anim.ExtendTransform(name, y, x)
		}
	}
	rest := 0.0
	switch name {
	case "clip-path", "shape-outside":
		text, ok := readShape.Join(name, under, value, 0.5, func(a, b []syntax.Token) (string, bool) {
			out := make([]string, len(a))
			for i := range a {
				one, ok := anim.Sum(a[i], b[i], 1, 0)
				if !ok {
					return "", false
				}
				out[i] = one
			}
			return strings.Join(out, " "), len(out) > 0
		})
		if ok {
			_, ok = Specified(name, text)
		}
		return text, ok
	case "transform", "filter", "backdrop-filter":
		if name == "transform" && accumulate {
			for i := range min(len(x), len(y)) {
				x[i], y[i] = anim.PairTransforms(x[i], y[i])
			}
		}
		if !accumulate || !slices.EqualFunc(x[:min(len(x), len(y))], y[:min(len(x), len(y))], func(a, b syntax.Token) bool { return a.Folded == b.Folded }) {
			if accumulate && filterList(name) {
				return value, true
			}
			if accumulate {
				if sum, ok := transform.AddMatrices(under, value); ok {
					return sum, true
				}
			}
			return under + " " + value, true
		}
		var out []string
		for i := range max(len(x), len(y)) {
			switch {
			case i >= len(y):
				out = append(out, grammar.TokenText(x[i:i+1]))
			case i >= len(x):
				out = append(out, grammar.TokenText(y[i:i+1]))
			default:
				rest := 0.0
				switch x[i].Folded {
				case "url":
					return value, true
				case "drop-shadow":
					shadow, ok := anim.PairShadows(Specified, "text-shadow", grammar.TokenText(x[i].Args), grammar.TokenText(y[i].Args), func(a, b syntax.Token) (string, bool) {
						if left, ok := anim.ReadChannels(a.Text); ok {
							right, ok := anim.ReadChannels(b.Text)
							if !ok {
								return "", false
							}
							for j := range left {
								left[j] += right[j]
							}
							return left.Text(), true
						}
						return anim.Sum(a, b, 1, 0)
					})
					if !ok {
						return value, true
					}
					out = append(out, "drop-shadow("+shadow+")")
					continue
				case "brightness", "opacity", "saturate", "contrast":
					rest = 1
				}
				one, ok := anim.Sum(x[i], y[i], 1, rest)
				if !ok {
					return "", false
				}
				out = append(out, one)
			}
		}
		return strings.Join(out, " "), true
	case "text-shadow", "box-shadow":
		if !accumulate {
			return under + ", " + value, true
		}
		return anim.PairShadows(Specified, name, under, value, func(a, b syntax.Token) (string, bool) { return anim.Sum(a, b, 1, 0) })
	case "scale":
		if !accumulate && len(x) == len(y) {
			// Addition concatenates scale operations, multiplying each axis.
			var factors []string
			for i := range x {
				a, okA := transform.ScaleFactor(x[i].Text)
				b, okB := transform.ScaleFactor(y[i].Text)
				if !okA || !okB {
					return "", false
				}
				factors = append(factors, cssvalue.Plain(a*b))
			}
			return strings.Join(factors, " "), true
		}
		rest = 1
	}
	if len(x) != len(y) {
		return "", false
	}
	var out []string
	for i := range x {
		if x[i].Text == y[i].Text && x[i].Text == "," {
			out[len(out)-1] += ","
			continue
		}
		one, ok := anim.Sum(x[i], y[i], 1, rest)
		if !ok {
			return "", false
		}
		out = append(out, one)
	}
	text := strings.Join(out, " ")
	// Keep sums of legacy colours in their original interpolation space
	// when the result fits in sRGB. Preserve extended channels otherwise.
	if strings.HasSuffix(name, "-color") && strings.HasPrefix(text, "color(srgb ") {
		a, okA := colour.Read(under, colour.Context{})
		b, okB := colour.Read(value, colour.Context{})
		if okA && okB && a.Legacy && b.Legacy {
			if c, ok := anim.ReadChannels(text); ok && c[3] >= 1 && max(c[0], c[1], c[2]) <= 1 {
				return c.Text(), true
			}
		}
	}
	_, ok := Specified(name, text)
	return text, ok
}
