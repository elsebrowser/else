package shape

import (
	"math"

	"github.com/elsebrowser/else/internal/render/paint"
)

// Command is one of the commands that draw a shape().
type Command struct {
	Verb     string // move, line, hline, vline, curve, smooth, arc or close
	By       bool   // whether To is measured from where the last command ended
	To       [2]paint.Extent
	Controls []Control
	Radii    [2]paint.Extent
	Even     bool // whether there is one radius, a share of the size of the whole box
	Turn     float64
	CW       bool
	Large    bool
}

// Control is a control point, measured from the start or end of its curve
// or the origin of the box.
type Control struct {
	At   [2]paint.Extent
	From string
}

// Trace draws the commands of a shape() in a box, with curves as short
// straight lines.
func Trace(commands []Command, w, h float64) [][][2]float64 {
	type point = [2]float64
	var lines [][]point
	var at, start, control point
	var prev string // the kind of curve that a smooth one can carry on from
	open := false
	to := func(p point) {
		if !open {
			lines, open = append(lines, []point{at}), true
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], p)
	}
	size := point{w, h}
	place := func(e [2]paint.Extent, from point) (p point) {
		for i := range p {
			p[i] = from[i] + e[i].Of(size[i])
		}
		return p
	}
	cubic := func(a, b, end point) {
		reach := math.Hypot(a[0]-at[0], a[1]-at[1]) + math.Hypot(b[0]-a[0], b[1]-a[1]) + math.Hypot(end[0]-b[0], end[1]-b[1])
		steps := max(1, int(math.Ceil(math.Sqrt(min(reach, 1<<16))*2)))
		for i := 1; i <= steps; i++ {
			t := float64(i) / float64(steps)
			u := 1 - t
			var p point
			for k := range p {
				p[k] = u*u*u*at[k] + 3*u*u*t*a[k] + 3*u*t*t*b[k] + t*t*t*end[k]
			}
			to(p)
		}
	}
	quadratic := func(c, end point) {
		var a, b point
		for k := range a {
			a[k], b[k] = (at[k]+2*c[k])/3, (end[k]+2*c[k])/3
		}
		cubic(a, b, end)
	}
	for _, c := range commands {
		from := point{}
		if c.By {
			from = at
		}
		end := place(c.To, from)
		curve := ""
		var controls [2]point
		for i, control := range c.Controls {
			controls[i] = place(control.At, map[string]point{"start": at, "end": end}[control.From])
		}
		mirrored := func(kind string) point {
			if prev != kind {
				return at
			}
			return point{2*at[0] - control[0], 2*at[1] - control[1]}
		}
		switch c.Verb {
		case "move":
			start, open = end, false
		case "line":
			to(end)
		case "hline":
			end[1] = at[1]
			to(end)
		case "vline":
			end[0] = at[0]
			to(end)
		case "curve":
			if len(c.Controls) == 1 {
				quadratic(controls[0], end)
				curve, control = "quadratic", controls[0]
			} else {
				cubic(controls[0], controls[1], end)
				curve, control = "cubic", controls[1]
			}
		case "smooth":
			if len(c.Controls) == 0 {
				control = mirrored("quadratic")
				quadratic(control, end)
				curve = "quadratic"
			} else {
				cubic(mirrored("cubic"), controls[0], end)
				curve, control = "cubic", controls[0]
			}
		case "arc":
			whole := size
			if c.Even {
				whole[0] = math.Hypot(w, h) / math.Sqrt2
				whole[1] = whole[0]
			}
			for _, p := range ArcPoints(at, end, math.Abs(c.Radii[0].Of(whole[0])), math.Abs(c.Radii[1].Of(whole[1])), c.Turn, c.Large, c.CW) {
				to(p)
			}
		case "close":
			if open {
				to(start)
			}
			end, open = start, false
		}
		at, prev = end, curve
	}
	return lines
}

// ArcPoints follows an ellipse from one point to another, as the arcs of SVG do.
func ArcPoints(from, to [2]float64, rx, ry, turn float64, large, cw bool) [][2]float64 {
	if rx == 0 || ry == 0 || from == to {
		return [][2]float64{to}
	}
	// Turn and squash the plane so that the ellipse is a circle of radius one
	// and the middle of the two points is at the origin.
	sin, cos := math.Sincos(turn)
	dx, dy := (from[0]-to[0])/2, (from[1]-to[1])/2
	x, y := (cos*dx+sin*dy)/rx, (cos*dy-sin*dx)/ry
	r := math.Hypot(x, y)
	if r > 1 { // Too small to reach, so it is as large as it has to be.
		rx, ry, x, y, r = rx*r, ry*r, x/r, y/r, 1
	}
	k := math.Sqrt(1-r*r) / r
	if large == cw {
		k = -k
	}
	cx, cy := k*y, -k*x
	start := math.Atan2(y-cy, x-cx)
	sweep := math.Atan2(-y-cy, -x-cx) - start
	if cw && sweep < 0 {
		sweep += 2 * math.Pi
	} else if !cw && sweep > 0 {
		sweep -= 2 * math.Pi
	}
	steps := max(1, int(math.Ceil(math.Abs(sweep)*math.Sqrt(min(max(rx, ry, 1), 1<<16))*1.5)))
	out := make([][2]float64, 0, steps)
	for i := 1; i < steps; i++ {
		s, c := math.Sincos(start + sweep*float64(i)/float64(steps))
		u, v := rx*(cx+c), ry*(cy+s)
		out = append(out, [2]float64{(from[0]+to[0])/2 + cos*u - sin*v, (from[1]+to[1])/2 + sin*u + cos*v})
	}
	return append(out, to)
}
