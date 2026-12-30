package style

import (
	"regexp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// ScrollSnap is where a box that scrolls comes to rest, and where what is in it
// does. A style has none until one of its rules says something about either.
type ScrollSnap struct {
	Axis      string    // x, y, block, inline, both or pair, or empty for a box that doesn't snap
	Mandatory bool      // it always rests at a snap position, not only when near one
	Align     [2]string // start, center or end along the block and inline axes, or empty
	Always    bool      // scrolling can't pass it
	Margin    [4]float64
	Padding   [4]Length // clockwise from the top, unset for auto
}

// scrollSides gives a logical scroll margin or padding, or a shorthand of
// several sides, as one declaration for each physical side it sets.
func (c *Computed) scrollSides(name, v string) []parser.Declaration {
	if !strings.HasPrefix(name, "scroll-margin") && !strings.HasPrefix(name, "scroll-padding") {
		return nil
	}
	list, ok := longhands(name, v)
	if !ok {
		list = []parser.Declaration{{Name: name, Value: v}}
	}
	for i := range list {
		list[i].Name = c.scrollSide(list[i].Name)
	}
	return list
}

// scrollSide is the physical side that a logical scroll margin or padding is on.
func (c *Computed) scrollSide(name string) string {
	plain, scrolls := strings.CutPrefix(name, "scroll-")
	property, rest, ok := strings.Cut(plain, "-")
	axis, edge, logical := strings.Cut(rest, "-")
	if !scrolls || !ok || !logical || property != "margin" && property != "padding" {
		return name
	}
	start, sides := edge == "start", [2]string{"top", "bottom"}
	if (axis == "inline") != c.Sideways {
		sides = [2]string{"left", "right"}
	}
	switch {
	case axis == "block":
		start = start != (c.Sideways && c.VerticalRL)
	default:
		start = start != (c.RTL != (c.Sideways && c.BottomUp))
	}
	if start {
		return "scroll-" + property + "-" + sides[0]
	}
	return "scroll-" + property + "-" + sides[1]
}

// scrollProperty applies one of the properties of scroll snapping.
func (c *Computed) scrollProperty(name, v string, parent *Computed, root float64) {
	if v = syntax.ASCIILower(v); strings.TrimSpace(v) == "" {
		return
	}
	was, from := ScrollSnap{}, ScrollSnap{}
	if c.Snap != nil {
		was = *c.Snap
	}
	if v == "inherit" && parent != nil && parent.Snap != nil {
		from = *parent.Snap
	}
	wide := syntax.WideKeyword(v)
	now := was
	switch name {
	case "scroll-snap-type":
		if now.Axis, now.Mandatory = from.Axis, from.Mandatory; !wide && v != "none" {
			axis, strictness, _ := strings.Cut(v, " ")
			now.Axis, now.Mandatory = axis, strings.TrimSpace(strictness) == "mandatory"
		}
	case "scroll-snap-align":
		if now.Align = from.Align; !wide {
			fields := strings.Fields(v)
			for i := range now.Align {
				if now.Align[i] = fields[min(i, len(fields)-1)]; now.Align[i] == "none" {
					now.Align[i] = ""
				}
			}
		}
	case "scroll-snap-stop":
		if now.Always = from.Always; !wide {
			now.Always = v == "always"
		}
	default:
		property, side, _ := strings.Cut(strings.TrimPrefix(name, "scroll-"), "-")
		i := slices.Index([]string{"top", "right", "bottom", "left"}, side)
		if i < 0 {
			return
		}
		if property == "margin" {
			if now.Margin[i] = from.Margin[i]; !wide {
				l, _ := length(v, c.Size, root, c.viewport)
				now.Margin[i] = l.CSSPixels(0)
			}
			break
		}
		if now.Padding[i] = from.Padding[i]; !wide {
			now.Padding[i], _ = length(v, c.Size, root, c.viewport)
			if v == "auto" {
				now.Padding[i] = Length{}
			}
		}
	}
	if now != was {
		c.Snap = &now // another style may share the old one
	}
}

// negativeSides are the lengths below zero in a scroll padding.
var negativeSides = regexp.MustCompile(`(^|\s)-[0-9.]+(?:[a-z]+|%)?`)

// computedScrollPadding is a length with its sums worked out, or auto.
func computedScrollPadding(c *Computed, v string) string {
	l, ok := length(v, c.Size, c.Size, c.viewport)
	if v == "auto" || !ok {
		return v
	}
	return l.CSS()
}
