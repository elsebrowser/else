package box

import (
	"image"
	"math"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/box/coord"

	"golang.org/x/image/math/fixed"
)

// Boxes are placed in 64ths of a pixel, as Chrome places them. They are
// rounded to whole pixels only when they are painted or reported, so
// fractions neither add up down a page nor get lost.
type (
	unit  = fixed.Int26_6
	point = fixed.Point26_6
	rect  = fixed.Rectangle26_6
)

const (
	unbounded = coord.Unbounded
	endless   = coord.Endless
)

func px(n int) unit         { return fixed.I(n) }
func units(v float64) unit  { return coord.Units(v) }
func pixels(v unit) float64 { return coord.Pixels(v) }

// resolve returns the size of a length, given what a percentage is of.
func resolve(l styles.Length, base unit) unit {
	v := l.Laid(pixels(base))
	if math.IsNaN(v) || v < 0 && !l.Signed && l.Value >= 0 {
		return 0
	}
	return units(max(-16384, min(16384, v)))
}

func pt(x, y unit) point { return point{X: x, Y: y} }

func box(x0, y0, x1, y1 unit) rect { return rect{Min: pt(x0, y0), Max: pt(x1, y1)} }

func whole(p image.Point) point { return pt(px(p.X), px(p.Y)) }

// snap returns the whole pixels that a rectangle is painted on. Each edge is
// rounded by itself, so boxes that touch still do.
func snap(r rect) image.Rectangle {
	return image.Rectangle{Min: snapPoint(r.Min), Max: snapPoint(r.Max)}
}

func snapPoint(p point) image.Point { return image.Pt(p.X.Round(), p.Y.Round()) }

func snapEdges(e [4]unit) (out [4]int) {
	for i, v := range e {
		out[i] = v.Round()
	}
	return out
}
