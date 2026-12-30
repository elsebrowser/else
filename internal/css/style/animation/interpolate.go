// Package animation evaluates CSS easing functions and combines animated values.
// The style package selects keyframes and applies the results to elements.
package animation

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

func IsMath(t syntax.Token) bool {
	return t.Function && value.IsMathFunction(t.Folded)
}

func MixTokens(a, b []syntax.Token, part float64) (string, bool) {
	if len(a) != len(b) || len(a) == 0 {
		return "", false
	}
	var out strings.Builder
	for i := range a {
		s, ok := MixToken(a[i], b[i], part)
		if !ok {
			return "", false
		}
		if i > 0 && s != "," {
			out.WriteByte(' ')
		}
		out.WriteString(s)
	}
	return out.String(), true
}

func MixToken(a, b syntax.Token, part float64) (string, bool) {
	if a.Text == b.Text {
		return a.Text, true
	}
	if !a.Function && !b.Function {
		x, unit, okX := value.Dimension(a.Text)
		y, other, okY := value.Dimension(b.Text)
		if okX != okY {
			return "", false
		}
		if okX {
			// A zero has no unit of its own.
			if x == 0 && unit == "" {
				unit = other
			}
			if y == 0 && other == "" {
				other = unit
			}
			if unit == other {
				return value.Plain(x+(y-x)*part) + unit, true
			}
			if unit == "" || other == "" {
				return "", false
			}
		}
		if okX {
			return "calc(" + a.Text + "*" + value.Plain(1-part) + " + " + b.Text + "*" + value.Plain(part) + ")", true
		}
	}
	// A colour may be one that only an element can settle, such as currentcolor.
	if _, ok := colour.Specified(syntax.ASCIILower(a.Text)); ok {
		if _, ok := colour.Specified(syntax.ASCIILower(b.Text)); ok {
			if text, ok := colour.Between(a.Text, b.Text, part); ok {
				return text, true
			}
			share := min(max(part, 0), 1) * 100
			return "color-mix(in oklab, " + a.Text + " " + value.Plain(100-share) + "%, " + b.Text + " " + value.Plain(share) + "%)", true
		}
		return "", false
	}
	// Anchor geometry can change between samples. Keep each endpoint
	// intact until layout can resolve both queries in the same calc().
	numeric := func(t syntax.Token) bool {
		return IsMath(t) || t.Function && (t.Folded == "anchor" || t.Folded == "anchor-size")
	}
	if numeric(a) || numeric(b) {
		for _, t := range []syntax.Token{a, b} {
			if _, _, ok := value.Dimension(t.Text); !ok && !numeric(t) {
				return "", false
			}
		}
		if a.Text == "0" { // of a length, or a plain number
			return "calc((" + b.Text + ")*" + value.Plain(part) + ")", true
		}
		if b.Text == "0" {
			return "calc((" + a.Text + ")*" + value.Plain(1-part) + ")", true
		}
		return "calc((" + a.Text + ")*" + value.Plain(1-part) + " + (" + b.Text + ")*" + value.Plain(part) + ")", true
	}
	if a.Function && b.Function && a.Folded == b.Folded {
		if a.Folded == "perspective" && len(a.Args) == 1 && len(b.Args) == 1 {
			x, okX := nearness(a.Args[0])
			y, okY := nearness(b.Args[0])
			if okX && okY {
				return perspective(x + (y-x)*part), true
			}
		}
		args, ok := MixTokens(a.Args, b.Args, part)
		return a.Name() + "(" + args + ")", ok
	}
	return "", false
}
