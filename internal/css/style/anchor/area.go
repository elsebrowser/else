// Package anchor parses and resolves CSS position areas.
package anchor

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// A single axis-specific term spans the other axis. Ambiguous pairs
// are written in block, inline order.
func Parse(raw string) ([2]string, bool)      { return parse(raw, false) }
func ParseQuery(raw string) ([2]string, bool) { return parse(raw, true) }

func parse(raw string, query bool) ([2]string, bool) {
	var area [2]string
	if raw == "none" {
		return area, true
	}
	parts := strings.Fields(raw)
	if len(parts) == 0 || len(parts) > 2 {
		return area, false
	}
	axis := [2]int{-1, -1}
	for i, s := range parts {
		side := strings.TrimPrefix(s, "span-")
		switch side {
		case "left", "right", "x-start", "x-end", "self-x-start", "self-x-end", "inline-start", "inline-end", "self-inline-start", "self-inline-end":
			axis[i] = 0
		case "top", "bottom", "y-start", "y-end", "self-y-start", "self-y-end", "block-start", "block-end", "self-block-start", "self-block-end":
			axis[i] = 1
		case "start", "end", "self-start", "self-end":
		default:
			if s != "center" && s != "span-all" && !(query && s == "any") {
				return area, false
			}
		}
	}
	if len(parts) == 1 {
		if axis[0] < 0 {
			return [2]string{parts[0], parts[0]}, true
		}
		if query {
			parts = append(parts, "any")
		} else {
			parts = append(parts, "span-all")
		}
	}
	if axis[0] < 0 {
		axis[0] = 1
		if axis[1] == 1 {
			axis[0] = 0
		}
	} else if axis[0] == axis[1] {
		return area, false
	}
	area[axis[0]], area[1-axis[0]] = parts[0], parts[1]
	return area, true
}

// Physical areas serialize x before y, logical areas block before inline.
// A pair of ambiguous keywords retains the author's order.
func Specified(raw string) string {
	raw = syntax.ASCIILower(raw)
	area, ok := Parse(raw)
	if !ok {
		return ""
	}
	a, b, pair := strings.Cut(raw, " ")
	if !pair {
		return a
	}
	group := func(word string) string {
		switch side := strings.TrimPrefix(word, "span-"); side {
		case "center", "all":
			return ""
		case "start", "end":
			return "relative"
		case "self-start", "self-end":
			return "self-relative"
		case "block-start", "block-end", "inline-start", "inline-end":
			return "logical"
		case "self-block-start", "self-block-end", "self-inline-start", "self-inline-end":
			return "self-logical"
		default:
			return "physical"
		}
	}
	x, y := group(a), group(b)
	if x != "" && y != "" && x != y {
		return ""
	}
	if a == b {
		return a
	}
	if x == "" {
		x = y
	}
	if x == "" || strings.HasSuffix(x, "relative") {
		return raw
	}
	if a == "span-all" {
		return b
	}
	if b == "span-all" {
		return a
	}

	if x == "physical" {
		return area[0] + " " + area[1]
	}
	return area[1] + " " + area[0]
}

// Logical pairs are already in block, inline order. Spell out the axis
// only when the other component covers the whole span.
func Computed(raw string) string {
	a, b, pair := strings.Cut(raw, " ")
	if !pair {
		return raw
	}
	if a == "span-all" || b == "span-all" {
		word, axis := a, "block-"
		if a == "span-all" {
			word, axis = b, "inline-"
		}
		if word == "center" {
			return raw
		}
		if i := strings.LastIndexByte(word, '-') + 1; word[i:] == "start" || word[i:] == "end" {
			return word[:i] + axis + word[i:]
		}
		return raw
	}
	a = strings.Replace(a, "block-", "", 1)
	b = strings.Replace(b, "inline-", "", 1)
	if a == b {
		return a
	}
	return a + " " + b
}

// Axes describes the writing mode and the direction of each physical axis.
type Axes struct{ Vertical, Right, Bottom bool }

func (a Axes) reversed(i int) bool {
	if i == 0 {
		return a.Right
	}
	return a.Bottom
}

func (axes Axes) Layout(area [2]string, self Axes) [2]string { return axes.physical(area, self, false) }
func (axes Axes) Query(area [2]string, self Axes) [2]string  { return axes.physical(area, self, true) }

// A query compares axes in the original writing mode. Layout already has
// physical axes for unqualified start/end pairs.
func (axes Axes) physical(area [2]string, self Axes, query bool) [2]string {
	vertical := axes.Vertical
	for _, word := range area {
		side, own := strings.CutPrefix(strings.TrimPrefix(word, "span-"), "self-")
		if own {
			vertical = self.Vertical
		}
		switch {
		case side == "left" || side == "right" || side == "top" || side == "bottom" || strings.HasPrefix(side, "x-") || strings.HasPrefix(side, "y-"):
			vertical = false
		case side == "start" || side == "end":
			vertical = query && vertical
		case side == "center" || side == "all" || side == "any":
			continue
		}
		break
	}
	if vertical {
		area[0], area[1] = area[1], area[0]
	}
	for i, word := range area {
		side, span := strings.CutPrefix(word, "span-")
		if !strings.HasSuffix(side, "start") && !strings.HasSuffix(side, "end") {
			continue
		}
		reverse := axes.reversed(i)
		if strings.HasPrefix(side, "self-") {
			reverse = self.reversed(i)
		}
		high := strings.HasSuffix(side, "end") != reverse
		area[i] = [2]string{"left", "top"}[i]
		if high {
			area[i] = [2]string{"right", "bottom"}[i]
		}
		if span {
			area[i] = "span-" + area[i]
		}
	}
	return area
}
