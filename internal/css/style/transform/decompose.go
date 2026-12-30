package transform

import (
	"math"

	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// parts are what a matrix does, one kind of change at a time. A vector is
// scaled first, then sheared, turned, moved and seen in perspective.
type parts struct {
	move, scale, shear [3]float64
	turn               [4]float64 // a quaternion, with its real part last
	view               [4]float64
}

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// less returns a without some of b.
func less(a, b [3]float64, by float64) [3]float64 {
	return [3]float64{a[0] - b[0]*by, a[1] - b[1]*by, a[2] - b[2]*by}
}

// decompose splits a matrix as CSS Transforms does to animate it. One that
// flattens what it draws has no parts.
func (m solid) decompose() (p parts, ok bool) {
	if m[15] == 0 {
		return p, false
	}
	for i := range 15 {
		m[i] /= m[15]
	}
	m[15] = 1
	last := [3]float64{m[12], m[13], m[14]}
	p.move = [3]float64{m[3], m[7], m[11]}
	var col [3][3]float64
	for i := range col {
		col[i] = [3]float64{m[i], m[4+i], m[8+i]}
	}
	det := dot(col[0], cross(col[1], col[2]))
	if math.Abs(det) < 1e-12 {
		return p, false
	}
	p.view[3] = 1
	if last != [3]float64{} {
		// The rows of the inverse are the cross products of the columns.
		for i := range col {
			row := cross(col[(i+1)%3], col[(i+2)%3])
			for j := range row {
				p.view[j] += last[i] * row[j] / det
			}
		}
		p.view[3] = 1 - p.view[0]*m[3] - p.view[1]*m[7] - p.view[2]*m[11]
	}
	size := func(i int) {
		p.scale[i] = math.Sqrt(dot(col[i], col[i]))
		for j := range 3 {
			col[i][j] /= p.scale[i]
		}
	}
	size(0)
	p.shear[0] = dot(col[0], col[1])
	col[1] = less(col[1], col[0], p.shear[0])
	size(1)
	p.shear[0] /= p.scale[1]
	p.shear[1] = dot(col[0], col[2])
	col[2] = less(col[2], col[0], p.shear[1])
	p.shear[2] = dot(col[1], col[2])
	col[2] = less(col[2], col[1], p.shear[2])
	size(2)
	p.shear[1] /= p.scale[2]
	p.shear[2] /= p.scale[2]
	if det < 0 {
		if m.plane() {
			// Mirror the axis that has turned the furthest.
			i := 1
			if col[0][0] < col[1][1] {
				i = 0
			}
			p.scale[i] = -p.scale[i]
			p.shear[0] = -p.shear[0]
			col[i] = less([3]float64{}, col[i], 1)
		} else {
			for i := range col {
				p.scale[i] = -p.scale[i]
				col[i] = less([3]float64{}, col[i], 1)
			}
		}
	}
	x, y, z := col[0][0], col[1][1], col[2][2]
	p.turn = [4]float64{
		math.Copysign(math.Sqrt(max(1+x-y-z, 0))/2, col[1][2]-col[2][1]),
		math.Copysign(math.Sqrt(max(1-x+y-z, 0))/2, col[2][0]-col[0][2]),
		math.Copysign(math.Sqrt(max(1-x-y+z, 0))/2, col[0][1]-col[1][0]),
		math.Sqrt(max(1+x+y+z, 0)) / 2,
	}
	return p, true
}

func (p parts) compose() solid {
	view := solid{0: 1, 5: 1, 10: 1, 12: p.view[0], 13: p.view[1], 14: p.view[2], 15: p.view[3]}
	x, y, z, w := p.turn[0], p.turn[1], p.turn[2], p.turn[3]
	turned := solid{
		1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w), p.move[0],
		2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w), p.move[1],
		2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y), p.move[2],
		0, 0, 0, 1,
	}
	sheared := solid{0: 1, 1: p.shear[0], 2: p.shear[1], 5: 1, 6: p.shear[2], 10: 1, 15: 1}
	return view.mul(turned).mul(sheared).mul(solid{0: p.scale[0], 5: p.scale[1], 10: p.scale[2], 15: 1})
}

// Slerp returns the turn part of the way from one quaternion to another.
func Slerp(from, to [4]float64, part float64) (q [4]float64) {
	cos := 0.
	for i := range from {
		cos += from[i] * to[i]
	}
	if cos < 0 {
		// Choose the representative closest to the identity for
		// the endpoint with the larger rotation.
		flip := &to
		if from[3] < to[3] {
			flip = &from
		}
		for i := range flip {
			flip[i] = -flip[i]
		}
		cos = -cos
	}
	u, v := 1-part, part
	if cos < 1-1e-12 {
		theta := math.Acos(cos)
		u, v = math.Sin(u*theta)/math.Sin(theta), math.Sin(v*theta)/math.Sin(theta)
	}
	for i := range q {
		q[i] = u*from[i] + v*to[i]
	}
	return q
}

// MixMatrices interpolates what two lists of transforms do as a whole.
func MixMatrices(from, to string, part float64) (string, bool) {
	return join(from, to, func(a, b parts) parts {
		mix := func(a, b []float64) {
			for i := range a {
				a[i] += (b[i] - a[i]) * part
			}
		}
		mix(a.move[:], b.move[:])
		mix(a.scale[:], b.scale[:])
		mix(a.shear[:], b.shear[:])
		mix(a.view[:], b.view[:])
		a.turn = Slerp(a.turn, b.turn, part)
		return a
	})
}

// AddMatrices puts what one list of transforms does on top of another.
func AddMatrices(under, over string) (string, bool) {
	return join(under, over, func(a, b parts) parts {
		for i := range 3 {
			a.move[i] += b.move[i]
			a.scale[i] += b.scale[i] - 1
			a.shear[i] += b.shear[i]
			a.view[i] += b.view[i]
		}
		a.view[3] += b.view[3] - 1
		a.turn = Product(a.turn, b.turn)
		return a
	})
}

// Product is the quaternion that turns as y does and then as x does.
func Product(x, y [4]float64) (q [4]float64) {
	for i := range 3 {
		j, k := (i+1)%3, (i+2)%3
		q[i] = x[3]*y[i] + y[3]*x[i] + x[j]*y[k] - x[k]*y[j]
	}
	q[3] = x[3]*y[3] - x[0]*y[0] - x[1]*y[1] - x[2]*y[2]
	return q
}

func join(from, to string, both func(a, b parts) parts) (string, bool) {
	m, _, okM := ReadTransform(from)
	n, _, okN := ReadTransform(to)
	if !okM || !okN {
		return "", false
	}
	a, okA := solid(m).decompose()
	b, okB := solid(n).decompose()
	if !okA || !okB {
		return "", false
	}
	m = both(a, b).compose()
	for i, v := range m {
		if r := math.Round(v); math.Abs(v-r) < 1e-12 {
			m[i] = r // what no list can turn by keeps to the page
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", false
		}
	}
	return solid(m).write(cssvalue.Plain), true
}
