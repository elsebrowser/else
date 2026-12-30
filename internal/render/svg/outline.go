package svg

import (
	"image"
	"math"

	"golang.org/x/image/vector"
)

// outline keeps the lines of a path so that only the pixels within its bounds
// are rasterized. Drawings can have hundreds of small paths on a large canvas.
type outline struct {
	parts []outlinePart
	low   [2]float32
	high  [2]float32
}

// outlinePart is a move, line or curve through its points, or closes the path
// if it has none.
type outlinePart struct {
	points [6]float32
	count  int
	move   bool
}

func (o *outline) add(move bool, points ...float32) {
	part := outlinePart{count: len(points), move: move}
	copy(part.points[:], points)
	for i, v := range points {
		if axis := i % 2; len(o.parts) == 0 && i < 2 {
			o.low[axis], o.high[axis] = v, v
		} else {
			o.low[axis], o.high[axis] = min(o.low[axis], v), max(o.high[axis], v)
		}
	}
	o.parts = append(o.parts, part)
}

func (o *outline) reset()                          { o.parts = o.parts[:0] }
func (o *outline) MoveTo(x, y float32)             { o.add(true, x, y) }
func (o *outline) LineTo(x, y float32)             { o.add(false, x, y) }
func (o *outline) QuadTo(a, b, x, y float32)       { o.add(false, a, b, x, y) }
func (o *outline) CubeTo(a, b, c, d, x, y float32) { o.add(false, a, b, c, d, x, y) }
func (o *outline) ClosePath() {
	if len(o.parts) > 0 {
		o.parts = append(o.parts, outlinePart{})
	}
}

// area is the part of a canvas of this size that the path can cover. Curves
// stay within their control points.
func (o *outline) area(size image.Point) image.Rectangle {
	if len(o.parts) == 0 {
		return image.Rectangle{}
	}
	floor := func(v float32) int { return int(math.Floor(float64(v))) }
	ceil := func(v float32) int { return int(math.Ceil(float64(v))) }
	r := image.Rectangle{Min: image.Pt(floor(o.low[0]), floor(o.low[1])), Max: image.Pt(ceil(o.high[0]), ceil(o.high[1]))}
	return r.Intersect(image.Rectangle{Max: size})
}

// draw fills the path within an area, which is relative to the canvas.
func (o *outline) draw(r *vector.Rasterizer, dst *image.RGBA, src image.Image, area image.Rectangle) {
	if area.Empty() {
		return
	}
	r.Reset(area.Dx(), area.Dy())
	x, y := float32(area.Min.X), float32(area.Min.Y)
	for _, part := range o.parts {
		p := part.points
		switch {
		case part.move:
			r.MoveTo(p[0]-x, p[1]-y)
		case part.count == 0:
			r.ClosePath()
		case part.count == 2:
			r.LineTo(p[0]-x, p[1]-y)
		case part.count == 4:
			r.QuadTo(p[0]-x, p[1]-y, p[2]-x, p[3]-y)
		default:
			r.CubeTo(p[0]-x, p[1]-y, p[2]-x, p[3]-y, p[4]-x, p[5]-y)
		}
	}
	drawPath(r, dst, src, area)
}
