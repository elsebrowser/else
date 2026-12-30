package pathdata

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/value"
)

type Sink interface {
	MoveTo(float32, float32)
	LineTo(float32, float32)
	QuadTo(float32, float32, float32, float32)
	CubeTo(float32, float32, float32, float32, float32, float32)
	ClosePath()
}

// Pen maps path coordinates to pixels. Scale bounds the magnification
// used to choose how finely to sample arcs.
type Pen struct {
	Point func(x, y float64) (float64, float64)
	Scale float64
}

// Draw renders up to the first syntax error. Tracing requires a valid path.
// Strokes leave open subpaths open.
func (p Pen) Draw(z Sink, d string, budget *int, stroke bool) bool {
	trace, tracing := z.(*tracer)
	implicitClose := !stroke && !(tracing && trace.motion)
	var x, y, startX, startY float64
	var prev byte
	var controlX, controlY float32
	first, wrong := true, false
	for d = strings.TrimSpace(d); d != "" && !wrong; d = strings.TrimSpace(d) {
		cmd := d[0]
		d = d[1:]
		relative := cmd >= 'a' && cmd <= 'z'
		if relative {
			cmd -= 'a' - 'A'
		}
		if first && cmd != 'M' {
			return false
		}
		first = false
		if cmd == 'Z' {
			prev = cmd
			z.ClosePath()
			x, y = startX, startY
			continue
		}
		count := 0
		switch cmd {
		case 'H', 'V':
			count = 1
		case 'M', 'L', 'T':
			count = 2
		case 'Q', 'S':
			count = 4
		case 'A':
			count = 7
		case 'C':
			count = 6
		default:
			if tracing {
				return false
			}
			wrong = true
			continue
		}
		end := strings.IndexFunc(d, func(r rune) bool { return r != 'e' && r != 'E' && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') })
		if end < 0 {
			end = len(d)
		}
		values, ok := value.PathNumbers(d[:end], *budget, cmd == 'A')
		wrong = len(values) == 0 || len(values)%count != 0
		if !ok || wrong && tracing {
			return false
		}
		*budget -= len(values)
		values = values[:len(values)-len(values)%count]
		d = d[end:]
		for len(values) > 0 {
			if cmd == 'A' {
				prev = cmd
				nx, ny := values[5], values[6]
				if relative {
					nx += x
					ny += y
				}
				if !p.arc(z, x, y, nx, ny, values, budget) {
					return false
				}
				x, y = nx, ny
				values = values[count:]
				continue
			}
			px, py := p.Point(x, y)
			cx, cy := float32(px), float32(py)
			if cmd == 'S' && (prev == 'C' || prev == 'S') || cmd == 'T' && (prev == 'Q' || prev == 'T') {
				cx, cy = 2*cx-controlX, 2*cy-controlY
				if math.Abs(float64(cx)) > 16384 || math.Abs(float64(cy)) > 16384 {
					return false
				}
			}
			prev = cmd
			var coords [6]float32
			// Expand shorthand in local coordinates before transforming
			// coordinate pairs. A horizontal line can rotate into a vertical one.
			for i := 0; i < count; i += 2 {
				u, v := x, y
				if cmd != 'V' {
					u = values[i]
					if relative {
						u += x
					}
				}
				if cmd != 'H' {
					v = values[min(i+1, count-1)]
					if relative {
						v += y
					}
				}
				px, py = p.Point(u, v)
				if !(math.Abs(px) <= 16384 && math.Abs(py) <= 16384) {
					return false
				}
				coords[i], coords[i+1] = float32(px), float32(py)
				if i+2 >= count {
					x, y = u, v
				}
			}
			a, b := float32(px), float32(py)
			switch cmd {
			case 'M':
				if implicitClose {
					z.ClosePath()
				}
				z.MoveTo(a, b)
				startX, startY = x, y
				cmd = 'L'
			case 'L', 'V', 'H':
				z.LineTo(a, b)
			case 'T':
				controlX, controlY = cx, cy
				z.QuadTo(cx, cy, a, b)
			case 'S':
				controlX, controlY = coords[0], coords[1]
				z.CubeTo(cx, cy, controlX, controlY, a, b)
			case 'Q':
				controlX, controlY = coords[0], coords[1]
				z.QuadTo(coords[0], coords[1], a, b)
			case 'C':
				controlX, controlY = coords[2], coords[3]
				z.CubeTo(coords[0], coords[1], coords[2], coords[3], a, b)
			}
			values = values[count:]
		}
	}
	if implicitClose {
		z.ClosePath()
	}
	return !first
}

// Convert an endpoint arc to a unit circle, then sample it
// in device pixels. Charge each segment against the path work budget.
func (p Pen) arc(z Sink, x, y, u, v float64, a []float64, budget *int) bool {
	rx, ry := a[0], a[1]
	if rx <= 0 || ry <= 0 || (a[3] != 0 && a[3] != 1) || (a[4] != 0 && a[4] != 1) {
		return false
	}
	if x == u && y == v {
		return true
	}
	sin, cos := math.Sincos(a[2] * math.Pi / 180)
	dx, dy := ((x-u)*cos+(y-v)*sin)/(2*rx), ((y-v)*cos-(x-u)*sin)/(2*ry)
	r := math.Hypot(dx, dy)
	if !(r > 0 && r < 1e12) {
		return false
	}
	if r > 1 {
		rx *= r
		ry *= r
		dx /= r
		dy /= r
		r = 1
	}
	k := math.Sqrt(1-r*r) / r
	if a[3] == a[4] {
		k = -k
	}
	cx, cy := k*dy, -k*dx
	start := math.Atan2(dy-cy, dx-cx)
	sweep := math.Atan2(-dy-cy, -dx-cx) - start
	if a[4] == 1 && sweep < 0 {
		sweep += 2 * math.Pi
	}
	if a[4] == 0 && sweep > 0 {
		sweep -= 2 * math.Pi
	}
	steps := math.Ceil(math.Abs(sweep) * math.Sqrt(max(rx, ry)*p.Scale))
	if !(steps >= 1 && steps <= float64(*budget)) {
		return false
	}
	*budget -= int(steps)
	for i := 1; i <= int(steps); i++ {
		t := start + sweep*float64(i)/steps
		along, across := rx*(cx+math.Cos(t)), ry*(cy+math.Sin(t))
		px, py := p.Point((x+u)/2+along*cos-across*sin, (y+v)/2+along*sin+across*cos)
		if !(math.Abs(px) <= 16384 && math.Abs(py) <= 16384) {
			return false
		}
		z.LineTo(float32(px), float32(py))
	}
	return true
}

// Flatten samples a cubic curve as line segments within the work budget.
func Flatten(x0, y0, a, b, c, d, x, y float32, work *int, line func(float32, float32)) {
	curvature := max(math.Hypot(float64(x0-2*a+c), float64(y0-2*b+d)), math.Hypot(float64(a-2*c+x), float64(b-2*d+y)))
	steps := max(1, int(math.Ceil(math.Sqrt(6*curvature))))
	for i := 1; i <= steps && *work >= 0; i++ {
		u := float32(i) / float32(steps)
		v := 1 - u
		line(v*v*v*x0+3*v*u*(v*a+u*c)+u*u*u*x, v*v*v*y0+3*v*u*(v*b+u*d)+u*u*u*y)
	}
}
