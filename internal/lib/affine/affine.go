// Package affine composes CSS transforms in document coordinates.
package affine

import (
	"image"
	"math"
)

// Matrix holds a homogeneous 2D transform a row at a time, with one less than
// the last entry, so that the first six numbers alone are a flat transform. The
// other three are only set by perspective.
type Matrix [9]float64

// near is the least share of its distance from the viewer that a point is
// drawn at. Anything nearer, or behind the viewer, is not seen.
const near = 1.0 / 1024

func Translate(x, y float64) Matrix { return Matrix{1, 0, x, 0, 1, y} }

// Flat reports whether parallel lines stay parallel.
func (m *Matrix) Flat() bool { return m[6] == 0 && m[7] == 0 && m[8] == 0 }

// Mul returns m*n, so n acts on points first.
func (m Matrix) Mul(n Matrix) Matrix {
	out := Matrix{
		m[0]*n[0] + m[1]*n[3], m[0]*n[1] + m[1]*n[4], m[0]*n[2] + m[1]*n[5] + m[2],
		m[3]*n[0] + m[4]*n[3], m[3]*n[1] + m[4]*n[4], m[3]*n[2] + m[4]*n[5] + m[5],
	}
	if m.Flat() && n.Flat() {
		return out
	}
	for row := range 2 {
		out[3*row] += m[3*row+2] * n[6]
		out[3*row+1] += m[3*row+2] * n[7]
		out[3*row+2] += m[3*row+2] * n[8]
	}
	w := 1 + m[8]
	return Homography(out[0], out[1], out[2], out[3], out[4], out[5],
		m[6]*n[0]+m[7]*n[3]+w*n[6], m[6]*n[1]+m[7]*n[4]+w*n[7], m[6]*n[2]+m[7]*n[5]+w*(1+n[8]))
}

// Homography makes a matrix of all nine numbers. One that has everything at the
// same distance is flat, and shows nothing if that is behind the viewer.
func Homography(a, b, c, d, e, f, g, h, w float64) Matrix {
	if math.Abs(g) < 1e-12 && math.Abs(h) < 1e-12 {
		if w < near {
			return Matrix{}
		}
		return Matrix{a / w, b / w, c / w, d / w, e / w, f / w}
	}
	return Matrix{a, b, c, d, e, f, g, h, w - 1}
}

func (m Matrix) Around(x, y float64) Matrix {
	if !m.Flat() {
		return Translate(x, y).Mul(m).Mul(Translate(-x, -y))
	}
	m[2] += x - m[0]*x - m[1]*y
	m[5] += y - m[3]*x - m[4]*y
	return m
}

// Scaled returns the same transform for a page drawn a number of times larger.
func (m Matrix) Scaled(by float64) Matrix {
	m[2] *= by
	m[5] *= by
	m[6] /= by
	m[7] /= by
	return m
}

func (m Matrix) Inverse() (Matrix, bool) {
	if !m.Flat() {
		w := 1 + m[8]
		a, b, c := m[4]*w-m[5]*m[7], m[5]*m[6]-m[3]*w, m[3]*m[7]-m[4]*m[6]
		d := m[0]*a + m[1]*b + m[2]*c
		if math.Abs(d) < 1e-12 {
			return Matrix{}, false
		}
		return Matrix{
			a / d, (m[2]*m[7] - m[1]*w) / d, (m[1]*m[5] - m[2]*m[4]) / d,
			b / d, (m[0]*w - m[2]*m[6]) / d, (m[2]*m[3] - m[0]*m[5]) / d,
			c / d, (m[1]*m[6] - m[0]*m[7]) / d, (m[0]*m[4]-m[1]*m[3])/d - 1,
		}, true
	}
	d := m[0]*m[4] - m[1]*m[3]
	if math.Abs(d) < 1e-12 {
		return Matrix{}, false
	}
	return Matrix{m[4] / d, -m[1] / d, (m[1]*m[5] - m[4]*m[2]) / d, -m[3] / d, m[0] / d, (m[3]*m[2] - m[0]*m[5]) / d}, true
}

// Apply returns where a point goes, and its share of the distance from the
// viewer, which is not above zero for a point that isn't seen.
func (m *Matrix) Apply(x, y float64) (tx, ty, w float64) {
	tx, ty = m[0]*x+m[1]*y+m[2], m[3]*x+m[4]*y+m[5]
	if m.Flat() {
		return tx, ty, 1
	}
	w = m[6]*x + m[7]*y + 1 + m[8]
	at := max(w, near)
	return tx / at, ty / at, w
}

// Polygon returns where the corners of an area go, less the part of it that is
// too near the viewer to be seen.
func (m *Matrix) Polygon(line [][2]float64) [][2]float64 {
	out := make([][2]float64, 0, len(line)+2)
	if m.Flat() {
		for _, p := range line {
			x, y, _ := m.Apply(p[0], p[1])
			out = append(out, [2]float64{x, y})
		}
		return out
	}
	for i, p := range line {
		q := line[(i+1)%len(line)]
		x, y, w := m.Apply(p[0], p[1])
		_, _, v := m.Apply(q[0], q[1])
		if w >= near {
			out = append(out, [2]float64{x, y})
		}
		if (w >= near) != (v >= near) {
			t := (near - w) / (v - w)
			x, y, _ = m.Apply(p[0]+t*(q[0]-p[0]), p[1]+t*(q[1]-p[1]))
			out = append(out, [2]float64{x, y})
		}
	}
	return out
}

// Corners returns the corners of a rectangle, clockwise.
func Corners(b image.Rectangle) [][2]float64 {
	l, t, r, d := float64(b.Min.X), float64(b.Min.Y), float64(b.Max.X), float64(b.Max.Y)
	return [][2]float64{{l, t}, {r, t}, {r, d}, {l, d}}
}

func (m Matrix) Bounds(b image.Rectangle) image.Rectangle {
	if b.Empty() {
		return image.Rectangle{}
	}
	if !m.Flat() {
		return Around(m.Polygon(Corners(b)))
	}
	x, y := float64(b.Min.X+b.Max.X)/2, float64(b.Min.Y+b.Max.Y)/2
	cx, cy := m[0]*x+m[1]*y+m[2], m[3]*x+m[4]*y+m[5]
	w, h := float64(b.Dx())/2, float64(b.Dy())/2
	dx, dy := math.Abs(m[0])*w+math.Abs(m[1])*h, math.Abs(m[3])*w+math.Abs(m[4])*h
	return image.Rect(int(math.Floor(cx-dx)), int(math.Floor(cy-dy)), int(math.Ceil(cx+dx)), int(math.Ceil(cy+dy)))
}

// Extent returns the corners of the box around some points.
func Extent(points [][2]float64) (low, high [2]float64) {
	if len(points) == 0 {
		return low, high
	}
	low, high = points[0], points[0]
	for _, p := range points {
		for i, v := range p {
			low[i], high[i] = min(low[i], v), max(high[i], v)
		}
	}
	return low, high
}

// Around returns the whole pixels around some points, within reason.
func Around(points [][2]float64) image.Rectangle {
	if len(points) == 0 {
		return image.Rectangle{}
	}
	low, high := Extent(points)
	// Rounding errors must not add a pixel to an edge that is on one.
	whole := func(v float64) int { return int(max(-1<<26, min(1<<26, v))) }
	return image.Rect(whole(math.Floor(low[0]+1e-6)), whole(math.Floor(low[1]+1e-6)), whole(math.Ceil(high[0]-1e-6)), whole(math.Ceil(high[1]-1e-6)))
}
