package style

import (
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Corners run clockwise from the top left. Percentages resolve separately
// against the final border box width and height.
type Corners [4][2]Length

type Shadow struct {
	Inset        bool
	X, Y, Spread int
	Blur         float64
	Colour       color.RGBA
	Current      bool
	written      color.NRGBA
}

var cornerNames = [4]string{"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius"}

// copyCorners copies one corner of another style, or all four. Square corners
// that the page asked for are kept, as they take away the look of a control.
func (c *Computed) copyCorners(name string, from *Corners, browser bool) {
	if from == nil {
		if browser && (name == "border-radius" || c.Corners == nil) {
			c.Corners = nil
			return
		}
		square := Length{Set: true}
		from = &Corners{{square, square}, {square, square}, {square, square}, {square, square}}
	}
	corners := *from
	if name != "border-radius" {
		corners = Corners{}
		if c.Corners != nil {
			corners = *c.Corners
		}
		if i := slices.Index(cornerNames[:], name); i >= 0 {
			corners[i] = from[i]
		}
	}
	c.Corners = &corners
}

func (c *Computed) radius(name, v string, root float64) {
	var corners Corners
	if c.Corners != nil {
		corners = *c.Corners
	}
	parse := func(part string) (Edges, int) {
		fields := syntax.SplitValues(part, false)
		if len(fields) < 1 || len(fields) > 4 {
			return Edges{}, 0
		}
		var values Edges
		for i, x := range fields {
			d, ok := length(x, c.Size, root, c.viewport)
			// Oversized radii are reduced to fit the border box. Clamp
			// finite pixel values to the maximum layout extent first.
			if !ok {
				if v, unit, valid := value.Dimension(x); valid && unit == "px" && v > 16384 {
					d, ok = Length{Set: true, Value: 16384}, true
				}
			}
			if !ok {
				return Edges{}, 0
			}
			values[i] = d
		}
		return values, len(fields)
	}
	if name == "border-radius" {
		horizontal, vertical, slash := strings.Cut(v, "/")
		if !slash {
			vertical = horizontal
		}
		for axis, part := range []string{horizontal, vertical} {
			a, n := parse(part)
			if n == 0 {
				return
			}
			for i, k := range box.EdgeOrder[n-1] {
				corners[i][axis] = a[k]
			}
		}
	} else {
		a, n := parse(v)
		if n < 1 || n > 2 {
			return
		}
		if i := slices.Index(cornerNames[:], name); i >= 0 {
			corners[i] = [2]Length{a[0], a[n-1]}
		}
	}
	c.Corners = &corners
}

// shadows parses box-shadow, or text-shadow, which has no inset or spread.
func (c *Computed) shadows(v string, root float64, text bool) {
	list, most := &c.Shadows, 4
	if text {
		list, most = &c.TextShadows, 3
	}
	if v == "none" {
		*list = nil
		return
	}
	parts := syntax.SplitValues(v, true)
	if len(parts) == 0 || len(parts) > 16 {
		return
	}
	var shadows []Shadow
	for _, part := range parts {
		var dims [4]float64
		n := 0
		sh := Shadow{Current: true}
		hasColour := false
		for _, field := range syntax.SplitValues(part, false) {
			if field == "inset" {
				if sh.Inset || text {
					return
				}
				sh.Inset = true
				continue
			}
			if col, written, ok := colour.ParseWritten(field); ok || field == "currentcolor" {
				if hasColour {
					return
				}
				sh.Colour, sh.written, sh.Current, hasColour = col, written, !ok, true
				continue
			}
			raw, negative := strings.CutPrefix(field, "-")
			d, ok := length(raw, c.Size, root, c.viewport)
			if !ok || d.Percent || n >= most || negative && n == 2 {
				return
			}
			dims[n] = d.CSSPixels(0)
			if negative {
				dims[n] *= -1
			}
			n++
		}
		if n < 2 {
			return
		}
		sh.X, sh.Y = int(math.Round(dims[0])), int(math.Round(dims[1]))
		sh.Blur, sh.Spread = dims[2], int(math.Round(dims[3]))
		shadows = append(shadows, sh)
	}
	*list = shadows
}
