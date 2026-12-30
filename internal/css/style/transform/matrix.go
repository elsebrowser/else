package transform

import (
	"math"

	"github.com/elsebrowser/else/internal/lib/affine"
)

// solid is a transform in three dimensions: the rows of a 4 by 4 matrix.
type solid [16]float64

func flat(m affine.Matrix) solid {
	return solid{m[0], m[1], 0, m[2], m[3], m[4], 0, m[5], 0, 0, 1, 0, 0, 0, 0, 1}
}

// mul returns m*n, so n acts on points first.
func (m solid) mul(n solid) (out solid) {
	for i := range out {
		for k := range 4 {
			out[i] += m[i&^3+k] * n[k*4+i&3]
		}
	}
	return out
}

// plane is whether the transform keeps to the plane of the page.
func (m solid) plane() bool {
	return m == flat(affine.Matrix{m[0], m[1], m[3], m[4], m[5], m[7]})
}

// project is how a box in the plane of the page looks from the front. A box
// that has lost its third dimension is not seen.
func (m solid) project() affine.Matrix {
	if m.det() == 0 {
		return affine.Matrix{}
	}
	return m.homography()
}

func (m solid) homography() affine.Matrix {
	return affine.Homography(m[0], m[1], m[3], m[4], m[5], m[7], m[12], m[13], m[15])
}

// away reports whether the back of a box is what shows.
func (m solid) away() bool {
	front := m[0]*(m[5]*m[15]-m[7]*m[13]) - m[1]*(m[4]*m[15]-m[7]*m[12]) + m[3]*(m[4]*m[13]-m[5]*m[12])
	return front*m.det() < -1e-9
}

func (m solid) det() float64 {
	out := 0.
	for i, sign := 0, 1.; i < 4; i, sign = i+1, -sign {
		var c [3]int
		for k, n := 0, 0; k < 4; k++ {
			if k != i {
				c[n] = k
				n++
			}
		}
		out += sign * m[i] * (m[4+c[0]]*(m[8+c[1]]*m[12+c[2]]-m[8+c[2]]*m[12+c[1]]) -
			m[4+c[1]]*(m[8+c[0]]*m[12+c[2]]-m[8+c[2]]*m[12+c[0]]) +
			m[4+c[2]]*(m[8+c[0]]*m[12+c[1]]-m[8+c[1]]*m[12+c[0]]))
	}
	return out
}

// turn rotates about the axis from the origin to a point.
func turn(x, y, z, angle float64) solid {
	d := math.Sqrt(x*x + y*y + z*z)
	if d == 0 {
		return flat(affine.Translate(0, 0))
	}
	x, y, z = x/d, y/d, z/d
	r := Rotation(angle)
	c, s := r[0], r[3]
	t := 1 - c
	return solid{
		t*x*x + c, t*x*y - s*z, t*x*z + s*y, 0,
		t*x*y + s*z, t*y*y + c, t*y*z - s*x, 0,
		t*x*z - s*y, t*y*z + s*x, t*z*z + c, 0,
		0, 0, 0, 1,
	}
}

// TransformSpace keeps depth until a descendant leaves a preserve-3d
// context. Projecting each transform separately loses the Z component
// that a later rotation can bring back into the plane of the page.
type TransformSpace struct{ matrix solid }

// Away reports whether what is seen of a box in a space is its back.
func (s *TransformSpace) Away() bool { return s.matrix.away() }

// Flattened is the space of a plane that is drawn with a matrix.
func Flattened(m *affine.Matrix) *TransformSpace {
	if m == nil {
		return &TransformSpace{flat(affine.Translate(0, 0))}
	}
	s := flat(*m)
	s[12], s[13], s[15] = m[6], m[7], 1+m[8]
	return &TransformSpace{s}
}

// Moved is the space for boxes that are measured from somewhere else.
func (s *TransformSpace) Moved(x, y float64) *TransformSpace {
	return &TransformSpace{s.matrix.mul(flat(affine.Translate(x, y)))}
}

// Seen is the space inside a box with perspective, for a viewer at a distance
// in front of a point.
func (s *TransformSpace) Seen(x, y, from float64) *TransformSpace {
	eye := flat(affine.Translate(0, 0))
	eye[14] = -1 / from
	return &TransformSpace{s.matrix.mul(flat(affine.Translate(x, y))).mul(eye).mul(flat(affine.Translate(-x, -y)))}
}

// Homography is how the plane looks from the front.
func (s *TransformSpace) Homography() affine.Matrix { return s.matrix.homography() }

// Nearness returns the shares of a place on the page that add up to how near
// the plane is to the viewer there, given the way back from the page to it.
func (s *TransformSpace) Nearness(back *affine.Matrix) (out [3]float64) {
	z := s.matrix[8:12]
	w := [9]float64(*back)
	w[8]++
	for i := range out {
		out[i] = z[0]*w[i] + z[1]*w[3+i] + z[3]*w[6+i]
	}
	return out
}

func (t *Transform) ProjectIn(ox, oy, depth float64, parent *TransformSpace, outer *affine.Matrix, x, y, w, h float64) (affine.Matrix, *TransformSpace) {
	var space solid
	switch {
	case parent != nil:
		space = parent.matrix
	case outer != nil:
		space = Flattened(outer).matrix
	default:
		space = flat(affine.Translate(0, 0))
	}
	if t != nil {
		x += ox
		y += oy
		before, after := flat(affine.Translate(x, y)), flat(affine.Translate(-x, -y))
		before[11], after[11] = depth, -depth
		space = space.mul(before).mul(t.Matrix3D(w, h)).mul(after)
	}
	return space.project(), &TransformSpace{space}
}
