package animation

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Repeatable lists pair layers up to the least common multiple of their
// lengths. Resolve edge keywords before adding or interpolating coordinates.
func BackgroundEnds(name, from, to string) (string, string) {
	a, b := syntax.SplitValues(from, true), syntax.SplitValues(to, true)
	if len(a) == 0 || len(b) == 0 {
		return from, to
	}
	x, y := len(a), len(b)
	for y != 0 {
		x, y = y, x%y
	}
	layers := len(a) / x * len(b)
	if layers > syntax.MaxListItems || layers/len(a)*len(from)+layers/len(b)*len(to) > parser.MaxBytes {
		return from, to
	}
	expand := func(list []string) string {
		for i, part := range list {
			fields := syntax.SplitValues(part, false)
			switch name {
			case "background-position", "mask-position", "-webkit-mask-position":
				if len(fields) >= 3 {
					if xy := value.FromEdges(fields); len(xy) == 2 {
						part = strings.Join(xy, " ")
					}
				}
				list[i] = OriginLengths(part)
			case "background-size", "mask-size", "-webkit-mask-size":
				if len(fields) == 1 && !backgroundSizeKeyword(part) {
					list[i] = part + " auto"
				}
			default:
				if len(fields) == 2 {
					switch fields[0] {
					case "left", "top":
						list[i] = fields[1]
					case "right", "bottom":
						list[i] = "calc(100% - " + fields[1] + ")"
					}
				} else {
					list[i] = value.PositionText(part, func(v string) string { return v })
				}
			}
		}
		return strings.Join(repeatLayers(list, layers), ", ")
	}
	left, right := expand(a), expand(b)
	// One incompatible layer makes the whole list discrete, preserving
	// the original list lengths and keywords at both ends.
	if strings.HasSuffix(name, "-size") {
		x, okX := syntax.Tokens(left)
		y, okY := syntax.Tokens(right)
		if !okX || !okY || len(x) != len(y) {
			return from, to
		}
		for i, t := range x {
			if t.Text != y[i].Text && (backgroundSizeKeyword(t.Text) || backgroundSizeKeyword(y[i].Text)) {
				return from, to
			}
		}
	}
	return left, right
}

func repeatLayers(list []string, n int) []string {
	if len(list) == n {
		return list
	}
	out := make([]string, n)
	for i := range out {
		out[i] = list[i%len(list)]
	}
	return out
}

func backgroundSizeKeyword(text string) bool {
	return text == "auto" || text == "cover" || text == "contain"
}

func ClampBackgroundSize(text string) string {
	list, ok := syntax.Tokens(text)
	if !ok {
		return text
	}
	parts := make([]string, len(list))
	for i, t := range list {
		parts[i] = t.Text
		if x, unit, ok := value.Dimension(t.Text); ok && x < 0 {
			parts[i] = "0" + unit
		}
	}
	return grammar.Join(parts)
}

// OriginLengths writes a transform-origin with lengths in place of its
// keywords, across and then down.
func OriginLengths(value string) string {
	at := []string{"50%", "50%"}
	for i, word := range syntax.SplitValues(syntax.ASCIILower(value), false) {
		switch word {
		case "center":
		case "left":
			at[0] = "0%"
		case "right":
			at[0] = "100%"
		case "top":
			at[1] = "0%"
		case "bottom":
			at[1] = "100%"
		default:
			if i == 2 {
				at = append(at, word)
			} else if i < 2 {
				at[i] = word
			}
		}
	}
	return strings.Join(at, " ")
}
