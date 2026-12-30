package box

import (
	"image/color"
	"slices"
)

// Keep the specified width even when a later style declaration hides a side.
type Border struct {
	CurrentWeight  float64
	SpecifiedWidth int
	Style          string
	Explicit       bool
	Colour         color.RGBA
	Written        color.NRGBA
}

// Borders are ordered clockwise from the top.
type Borders [4]Border

func DefaultBorders(width int, solid bool) Borders {
	b := Border{SpecifiedWidth: width}
	if solid {
		b.Style = "solid"
	}
	return Borders{b, b, b, b}
}

// Width is the space a visible border occupies.
func (s Border) Width() int {
	if s.Style == "" || s.Style == "none" || s.Style == "hidden" {
		return 0
	}
	return s.SpecifiedWidth
}

func (b Borders) Widths() (w [4]int) {
	for i, s := range b {
		w[i] = s.Width()
	}
	return
}

func (b Borders) Horizontal() int { w := b.Widths(); return w[1] + w[3] }
func (b Borders) Vertical() int   { w := b.Widths(); return w[0] + w[2] }

func (b Borders) Styles() (out [4]string) {
	for i, s := range b {
		out[i] = s.Style
	}
	return
}

func (b Borders) Colours(current color.RGBA) (out [4]color.RGBA) {
	for i, s := range b {
		out[i] = current
		if s.Explicit {
			out[i] = s.Colour
		}
	}
	return
}

// Wins reports whether a border shows over another where the two collapse
// into one line.
func (b Borders) Wins(side int, other Borders, at int) bool {
	x, y := b[side], other[at]
	if x.Style == "hidden" || y.Style == "hidden" {
		return x.Style == "hidden" && y.Style != "hidden"
	}
	rank := []string{"inset", "groove", "outset", "ridge", "dotted", "dashed", "solid", "double"}
	v, w := b.Widths()[side], other.Widths()[at]
	return v > w || v == w && v > 0 && slices.Index(rank, x.Style) > slices.Index(rank, y.Style)
}

// Take copies one border from another box, with the width given.
func (b *Borders) Take(side int, from Borders, at, width int, current color.RGBA) {
	b[side] = Border{SpecifiedWidth: width, Style: from[at].Style, Explicit: true, Colour: from.Colours(current)[at]}
}

// Unseen keeps the width of a border on one side and paints nothing there.
func (b *Borders) Unseen(side int) {
	b[side].Explicit, b[side].Colour = true, color.RGBA{}
}

// Collapse gives a border in relief the style for its half of a line between
// cells. Every line of a table is a ridge if it is inset, or a groove if it is
// outset, and the table has the outer half of those around it. A line too thin
// for two halves is plain.
func (b *Borders) Collapse(side int, whole, table bool) {
	s := &b[side].Style
	switch *s {
	case "inset", "ridge":
		*s = map[bool]string{true: "outset", false: "inset"}[table]
	case "outset", "groove":
		*s = map[bool]string{true: "inset", false: "outset"}[table]
	default:
		return
	}
	if whole {
		*s = "solid"
	}
}

func (b *Border) Magnify(by float64) {
	if b.SpecifiedWidth > 0 {
		b.SpecifiedWidth = max(1, int(float64(b.SpecifiedWidth)*by))
	}
}

// EdgeOrder expands one to four shorthand values into clockwise order.
var EdgeOrder = [4][4]int{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 1, 2, 1}, {0, 1, 2, 3}}
