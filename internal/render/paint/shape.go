package paint

import (
	"image"
	"math"
)

// Shape is the outline of something that isn't a rectangle.
type Shape struct {
	Lines         [][][2]float64 // from the corner of the bounds of what has it
	Fill, EvenOdd bool           // it covers what is inside its lines, by either rule
	Reach         float64        // how far on either side of its lines it covers
	// Box is a box with round corners instead, from the same corner, which has
	// the radii in Corners.
	Box     image.Rectangle
	Corners [4]image.Point
}

// In reports whether a pixel of the page is on what was hit.
func (h *Hit) In(at image.Point) bool {
	if !at.In(h.Bounds) || h.Shape != nil && !h.Shape.covers(at.Sub(h.Bounds.Min)) {
		return false
	}
	for _, s := range h.Cuts {
		if !s.covers(at.Sub(h.Bounds.Min)) {
			return false
		}
	}
	return true
}

func (s *Shape) covers(at image.Point) bool {
	return s.Contains(float64(at.X)+.5, float64(at.Y)+.5)
}

// Contains tests a point in the shape's local coordinate system.
func (s *Shape) Contains(x, y float64) bool {
	if !s.Box.Empty() {
		return s.rounded(x, y)
	}
	turns := 0
	for _, line := range s.Lines {
		for i, a := range line {
			// The inside of a line that is left open is as if it were closed.
			b := line[(i+1)%len(line)]
			if s.Reach > 0 && i+1 < len(line) && distance(x, y, a, b) <= s.Reach {
				return true
			}
			if (a[1] <= y) == (b[1] <= y) {
				continue
			}
			// A line there and back crosses at the very same point both ways.
			turn := 1
			if a[1] > b[1] {
				a, b, turn = b, a, -1
			}
			if a[0]+(y-a[1])/(b[1]-a[1])*(b[0]-a[0]) > x {
				turns += turn
			}
		}
	}
	if s.EvenOdd {
		turns %= 2
	}
	return s.Fill && turns != 0
}

// rounded reports whether a point is inside the corners of the box, which are
// made smaller together if they don't fit it.
func (s *Shape) rounded(x, y float64) bool {
	c, fit := s.Corners, 1.
	wide, tall := float64(s.Box.Dx()), float64(s.Box.Dy())
	for _, side := range [4][2]float64{{float64(c[0].X + c[1].X), wide}, {float64(c[3].X + c[2].X), wide}, {float64(c[0].Y + c[3].Y), tall}, {float64(c[1].Y + c[2].Y), tall}} {
		if side[0] > side[1] {
			fit = min(fit, side[1]/side[0])
		}
	}
	x, y = x-float64(s.Box.Min.X), y-float64(s.Box.Min.Y)
	for i, r := range c {
		rx, ry := float64(r.X)*fit, float64(r.Y)*fit
		dx, dy := rx-x, ry-y
		if i == 1 || i == 2 {
			dx = x - wide + rx
		}
		if i >= 2 {
			dy = y - tall + ry
		}
		if rx > 0 && ry > 0 && dx > 0 && dy > 0 && dx*dx/(rx*rx)+dy*dy/(ry*ry) > 1 {
			return false
		}
	}
	return true
}

// distance is how far a point is from a line between two others.
func distance(x, y float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	along := 0.
	if long := dx*dx + dy*dy; long > 0 {
		along = max(0, min(1, ((x-a[0])*dx+(y-a[1])*dy)/long))
	}
	return math.Hypot(x-a[0]-along*dx, y-a[1]-along*dy)
}
