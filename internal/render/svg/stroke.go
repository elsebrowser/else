package svg

import (
	"math"

	"github.com/elsebrowser/else/internal/render/svg/pathdata"
)

type vec [2]float64

func (p vec) add(d vec, by float64) vec { return vec{p[0] + d[0]*by, p[1] + d[1]*by} }
func (p vec) side() vec                 { return vec{-p[1], p[0]} }

// contour is one run of a line, which goes back to its start if it is closed.
type contour struct {
	points []vec
	closed bool
}

// strokePath collects the lines of a path to draw along, in pixels.
type strokePath struct {
	contours []contour
	work     *int
}

func (p *strokePath) last() *contour { return &p.contours[len(p.contours)-1] }
func (p *strokePath) MoveTo(x, y float32) {
	p.contours = append(p.contours, contour{points: []vec{{float64(x), float64(y)}}})
}
func (p *strokePath) ClosePath() {
	c := p.last()
	start := c.points[0]
	if n := len(c.points); n > 1 {
		if c.closed = true; c.points[n-1] == start {
			c.points = c.points[:n-1]
		}
		c.closed = len(c.points) > 1
	} else {
		c.points = append(c.points, start.add(vec{1}, 1e-6))
	}
	p.contours = append(p.contours, contour{points: []vec{start}})
}
func (p *strokePath) LineTo(x, y float32) {
	c, q := p.last(), vec{float64(x), float64(y)}
	*p.work--
	if from := c.points[len(c.points)-1]; from != q {
		c.points = append(c.points, q)
	} else if len(c.points) == 1 {
		// A line of no length still has its caps.
		c.points = append(c.points, q.add(vec{1}, 1e-6))
	}
}
func (p *strokePath) QuadTo(a, b, x, y float32) {
	from := p.last().points[len(p.last().points)-1]
	px, py := float32(from[0]), float32(from[1])
	p.CubeTo((px+2*a)/3, (py+2*b)/3, (x+2*a)/3, (y+2*b)/3, x, y)
}
func (p *strokePath) CubeTo(a, b, c, d, x, y float32) {
	from := p.last().points[len(p.last().points)-1]
	pathdata.Flatten(float32(from[0]), float32(from[1]), a, b, c, d, x, y, p.work, p.LineTo)
}

func (c contour) length() (sum float64) {
	for i := 1; i < len(c.points); i++ {
		sum += math.Hypot(c.points[i][0]-c.points[i-1][0], c.points[i][1]-c.points[i-1][1])
	}
	return sum
}

// dash cuts the lines into dashes. The lengths alternate between a dash and
// the gap after it.
func (p *strokePath) dash(lengths []float64, offset float64) {
	total := 0.
	for _, v := range lengths {
		if !(v >= 0) {
			return
		}
		total += v
	}
	if len(lengths)%2 == 1 {
		lengths = append(lengths[:len(lengths):len(lengths)], lengths...)
		total *= 2
	}
	if !(total > 0) || math.IsNaN(offset) || math.IsInf(offset, 0) {
		return
	}
	first, left := 0, math.Mod(offset, total)
	if left < 0 {
		left += total
	}
	for left > lengths[first] || left > 0 && left == lengths[first] {
		left -= lengths[first]
		if first++; first == len(lengths) {
			first = 0
			if left <= 0 {
				break
			}
		}
	}
	var out []contour
	for _, c := range p.contours {
		start, closed := len(out), c.closed
		if closed {
			c = contour{points: append(c.points[:len(c.points):len(c.points)], c.points[0])}
		}
		if len(c.points) < 2 {
			continue
		}
		pieces := c.length() / total * float64(len(lengths))
		if *p.work -= int(min(pieces, 1e9)); *p.work < 0 {
			return
		}
		i, room := first, lengths[first]-left
		run := []vec{c.points[0]}
		for k := 1; k < len(c.points); k++ {
			from, to := c.points[k-1], c.points[k]
			size := math.Hypot(to[0]-from[0], to[1]-from[1])
			d := vec{(to[0] - from[0]) / size, (to[1] - from[1]) / size}
			at := 0.
			for size-at > room {
				at += room
				q := from.add(d, at)
				if i%2 == 0 {
					if len(run) == 1 && run[0] == q {
						q = q.add(d, 1e-6)
					}
					out = append(out, contour{points: append(run, q)})
				}
				run = []vec{from.add(d, at)}
				i = (i + 1) % len(lengths)
				room = lengths[i]
			}
			room -= size - at
			run = append(run, to)
		}
		if i%2 == 0 && len(run) > 1 {
			if closed && first%2 == 0 && len(out) > start {
				// The dash goes on past where the shape closes.
				out[start].points = append(run, out[start].points[1:]...)
			} else {
				out = append(out, contour{points: run, closed: closed && len(out) == start && first%2 == 0})
			}
		}
	}
	p.contours = out
}

// stroke adds the area of a line to an outline.
type stroke struct {
	*outline
	radius    float64
	cap, join string
	miter     float64
	work      *int
}

// area adds a polygon. They all wind the same way, so they add up where they
// meet, and are no darker where they overlap.
func (s *stroke) area(points ...vec) {
	twice := 0.
	for i, p := range points {
		q := points[(i+1)%len(points)]
		twice += p[0]*q[1] - p[1]*q[0]
	}
	if twice == 0 {
		return
	}
	for i := range points {
		p := points[i]
		if twice < 0 {
			p = points[len(points)-1-i]
		}
		if i == 0 {
			s.MoveTo(float32(p[0]), float32(p[1]))
		} else {
			s.LineTo(float32(p[0]), float32(p[1]))
		}
	}
	s.ClosePath()
	*s.work -= 16 + int(math.Sqrt(math.Abs(twice)))
}

// fan adds a sector of the circle around p, from the direction d.
func (s *stroke) fan(p, d vec, angle float64) {
	steps := max(1, int(math.Ceil(math.Abs(angle)*math.Sqrt(s.radius)*2)))
	points := []vec{p}
	for i := 0; i <= steps; i++ {
		sin, cos := math.Sincos(angle * float64(i) / float64(steps))
		points = append(points, p.add(vec{d[0]*cos - d[1]*sin, d[0]*sin + d[1]*cos}, s.radius))
	}
	s.area(points...)
}

// end adds a cap at p, where a line that goes in the direction d stops.
func (s *stroke) end(p, d vec) {
	n := d.side()
	switch s.cap {
	case "round":
		s.fan(p, vec{-n[0], -n[1]}, math.Pi)
	case "square":
		a, b := p.add(n, s.radius), p.add(n, -s.radius)
		s.area(a, a.add(d, s.radius), b.add(d, s.radius), b)
	}
}

// corner fills the gap outside a turn at p from the direction d to e.
func (s *stroke) corner(p, d, e vec) {
	cross, dot := d[0]*e[1]-d[1]*e[0], d[0]*e[0]+d[1]*e[1]
	side := -1.
	if cross < 0 {
		side = 1
	}
	n, m := d.side(), e.side()
	n, m = vec{n[0] * side, n[1] * side}, vec{m[0] * side, m[1] * side}
	if s.join == "round" {
		s.fan(p, n, math.Atan2(cross, dot))
		return
	}
	a, b := p.add(n, s.radius), p.add(m, s.radius)
	if s.join != "bevel" && 2 <= s.miter*s.miter*(1+dot) {
		s.area(p, a, p.add(vec{n[0] + m[0], n[1] + m[1]}, s.radius/(1+dot)), b)
		return
	}
	s.area(p, a, b)
}

func (s *stroke) contour(c contour) {
	n := len(c.points)
	if n < 2 {
		return
	}
	count := n - 1
	if c.closed {
		count = n
	}
	var first, last vec
	for i := 0; i < count && *s.work >= 0; i++ {
		p, q := c.points[i], c.points[(i+1)%n]
		size := math.Hypot(q[0]-p[0], q[1]-p[1])
		d := vec{(q[0] - p[0]) / size, (q[1] - p[1]) / size}
		side := d.side()
		s.area(p.add(side, s.radius), q.add(side, s.radius), q.add(side, -s.radius), p.add(side, -s.radius))
		if i > 0 {
			s.corner(p, last, d)
		} else {
			first = d
		}
		last = d
	}
	if c.closed {
		s.corner(c.points[0], last, first)
		return
	}
	s.end(c.points[0], vec{-first[0], -first[1]})
	s.end(c.points[n-1], last)
}
