package style

import (
	"math"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/shape"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"
)

func tidyMotionPath(s string) string {
	return shape.RewriteFunctions(readShape.ClipPath(s), func(t syntax.Token) (string, bool) {
		if t.Folded == "ray" {
			return strings.Replace(t.Text, " closest-side", "", 1), true
		}
		return t.Text, true
	})
}

func computedMotionPosition(c *Computed, s string) string {
	if s != "auto" && s != "normal" {
		if p, ok := c.parsePosition(s, Initial().Size); ok {
			return p.CSS()
		}
	}
	return s
}

func computedMotionRotation(_ *Computed, s string) string {
	if s == "auto 0deg" {
		return "auto"
	}
	if s == "reverse" {
		return "auto 180deg"
	}
	if rest, ok := strings.CutPrefix(s, "reverse "); ok {
		if v, ok := cssvalue.Degrees(rest); ok {
			return "auto " + cssvalue.Plain(180+v) + "deg"
		}
	}
	return s
}

func computedMotionPath(c *Computed, s string) string {
	s = tidyMotionPath(s)
	if !strings.HasPrefix(s, "ray(") {
		return computedShape(c, nil, s, true)
	}
	return shape.RewriteFunctions(s, func(t syntax.Token) (string, bool) {
		before, pos, ok := strings.Cut(t.Text, " at ")
		if !ok {
			return t.Text, true
		}
		return before + " at " + computedMotionPosition(c, strings.TrimSuffix(pos, ")")) + ")", true
	})
}

// Match absolute path commands directly so moves between subpaths and
// the two flags of each arc keep their SVG meaning.
func mixMotionPaths(from, to string, part float64) (string, bool) {
	if !strings.HasPrefix(from, "path(") || !strings.HasPrefix(to, "path(") {
		return "", false
	}
	read := func(s string) ([]string, string) {
		list, ok := syntax.Tokens(s)
		if !ok || len(list) == 0 {
			return nil, ""
		}
		text, ok := shape.PathText(list[0].Args, true)
		if !ok {
			return nil, ""
		}
		return strings.Fields(strings.TrimSuffix(strings.TrimPrefix(text, `path("`), `")`)), syntax.JoinTokens(list[1:])
	}
	x, box := read(from)
	y, other := read(to)
	if len(x) == 0 || len(x) != len(y) || box != other {
		return "", false
	}
	verb, index := "", 0
	for i, word := range x {
		if len(word) == 1 && word[0] >= 'A' && word[0] <= 'Z' {
			if word != y[i] {
				return "", false
			}
			verb, index = word, 0
			continue
		}
		a, errA := cssvalue.Number(word)
		b, errB := cssvalue.Number(y[i])
		if errA != nil || errB != nil {
			return "", false
		}
		if verb == "A" && (index == 3 || index == 4) {
			x[i] = "0"
			if a+(b-a)*part > 0 {
				x[i] = "1"
			}
		} else {
			x[i] = cssvalue.Plain(a + (b-a)*part)
		}
		index++
	}
	if box != "" {
		box = " " + box
	}
	return `path("` + strings.Join(x, " ") + `")` + box, true
}

// MotionPath keeps offsets in CSS pixels until the containing box is known.
type MotionPath struct {
	Box                                    string
	local                                  bool
	shape                                  *Shape
	ray                                    string
	direction, turn                        float64
	fixed, contain, auto, explicit, closed bool
	start, anchor, position                ObjectPosition
	distance                               paint.Extent
}

// Reference returns the local SVG geometry referenced by offset-path.
func (p *MotionPath) Reference(page *url.URL) string {
	if p != nil && p.shape != nil {
		if src := p.shape.File.Src; src != "" && page != nil {
			target, err := page.Parse(src)
			if err == nil && target.Fragment != "" {
				doc := *page
				id := target.Fragment
				doc.Fragment, doc.RawFragment = "", ""
				target.Fragment, target.RawFragment = "", ""
				if target.String() == doc.String() {
					return id
				}
			}
		}
		return p.shape.Ref
	}
	return ""
}

// Resolve returns a copy so elements sharing a style keep independent geometry.
func (p MotionPath) Resolve(shape *Shape) *MotionPath {
	if shape == nil || shape.Kind == "url" && len(shape.Lines) == 0 {
		shape = &Shape{Kind: "url", Lines: [][][2]float64{{{0, 0}}}}
		p.local = true
	}
	p.shape, p.explicit = shape, true
	path := strings.TrimSpace(shape.Path)
	p.closed = shape.Kind == "ellipse" || strings.HasSuffix(path, "z") || strings.HasSuffix(path, "Z")
	return &p
}

func (c *Computed) offsetProperty(name, raw string, root float64) {
	if name == "offset" {
		list, _ := longhands(name, raw)
		for _, d := range list {
			if d.Name != name {
				c.offsetProperty(d.Name, d.Value, root)
			}
		}
		return
	}
	v, ok := Specified(name, raw)
	if !ok {
		return
	}
	if c.Route == nil {
		c.Route = new(MotionPath)
	}
	p := c.Route
	switch name {
	case "offset-distance":
		p.distance, _ = c.extent(v, root)
	case "offset-rotate":
		v = computedMotionRotation(c, v)
		p.fixed = !strings.HasPrefix(v, "auto")
		p.turn, _ = cssvalue.Radians(strings.TrimPrefix(v, "auto "))
	case "offset-anchor":
		p.anchor, _ = c.parsePosition(v, root)
	case "offset-position":
		p.auto = v == "auto"
		p.position, _ = c.parsePosition(v, root)
	case "offset-path":
		p.ray, p.shape, p.Box, p.contain, p.closed, p.explicit = "", nil, "", false, false, false
		list, valid := syntax.Tokens(v)
		if !valid || len(list) == 0 {
			return
		}
		t := list[0]
		if len(list) > 1 {
			p.Box = list[1].Folded
		}
		p.local = t.Folded == "path"
		if t.Folded == "ray" {
			p.ray = "closest-side"
			for i, arg := range t.Args {
				switch arg.Folded {
				case "at":
					p.start, p.explicit = c.parsePosition(syntax.JoinTokens(t.Args[i+1:]), root)
					return
				case "contain":
					p.contain = true
				case "closest-side", "closest-corner", "farthest-side", "farthest-corner", "sides":
					p.ray = arg.Folded
				default:
					p.direction, _ = cssvalue.Radians(arg.Text)
				}
			}
			return
		}
		if p.local {
			v, ok = shape.MotionPath(t.Args)
			if !ok {
				return
			}
		}
		p.shape, ok = c.shape(v, root)
		if !ok || p.shape == nil {
			return
		}
		p.explicit = strings.Contains(t.Text, " at ")
		if !t.Function {
			p.Box = t.Folded
		}
		cmds := p.shape.Commands
		p.closed = p.shape.Kind != "shape" || len(cmds) > 0 && cmds[len(cmds)-1].Verb == "close"
	}
}

// ApplyMotion inserts motion after individual transforms and before the transform list.
func (c *Computed) ApplyMotion(m affine.Matrix, w, h float64) affine.Matrix {
	return c.Transform.ApplyMotion(c.list, m, w, h)
}

// WithCorners follows the reference box perimeter for a bare coordinate box.
func (p *MotionPath) WithCorners(c *Computed) *MotionPath {
	if c.Corners == nil || p.shape == nil || p.shape.Kind != "" {
		return p
	}
	q, s := *p, *p.shape
	s.Corners, s.cornerShapes = c.Corners, c.cornerShapes
	q.shape = &s
	return &q
}

// SVGMatrix measures anchors from the fill or view box in SVG user space.
func (p MotionPath) SVGMatrix(w, h float64, r [4]float64, x, y float64) affine.Matrix {
	m := p.Matrix(0, 0, w, h, r[2], r[3], x, y, 1)
	if p.anchor[0].Set {
		m = m.Mul(affine.Translate(-r[0], -r[1]))
	}
	return m
}

// Matrix places the anchor on the path and rotates around that anchor.
// x and y locate the element in the path's reference box.
func (p *MotionPath) Matrix(x, y, w, h, bw, bh, ox, oy, zoom float64) affine.Matrix {
	x, y, w, h = x/zoom, y/zoom, w/zoom, h/zoom
	ax, ay := ox/zoom, oy/zoom
	if p.anchor[0].Set {
		ax, ay = p.anchor.Exact(0, bw/zoom), p.anchor.Exact(1, bh/zoom)
	}
	sx, sy := p.position.Exact(0, w), p.position.Exact(1, h)
	if p.auto {
		sx, sy = x, y
	}
	var tx, ty, turn float64
	if p.ray != "" {
		if p.explicit {
			sx, sy = p.start.Exact(0, w), p.start.Exact(1, h)
		}
		turn = p.direction - math.Pi/2
		dy, dx := math.Sincos(turn)
		a, b := math.Abs(sx), math.Abs(w-sx)
		c, d := math.Abs(sy), math.Abs(h-sy)
		extent := min(a, b, c, d)
		switch p.ray {
		case "farthest-side":
			extent = max(a, b, c, d)
		case "closest-corner":
			extent = math.Hypot(min(a, b), min(c, d))
		case "farthest-corner":
			extent = math.Hypot(max(a, b), max(c, d))
		case "sides":
			extent = 0
			if sx >= 0 && sx <= w && sy >= 0 && sy <= h {
				extent = math.Inf(1)
				if dx > 0 {
					extent = b / dx
				} else if dx < 0 {
					extent = -a / dx
				}
				if dy > 0 {
					extent = min(extent, d/dy)
				} else if dy < 0 {
					extent = min(extent, -c/dy)
				}
			}
		}
		if p.contain {
			extent = max(0, extent-max(bw, bh)/(2*zoom))
		}
		dist := p.distance.Of(extent)
		tx, ty = sx+dx*dist, sy+dy*dist
	} else {
		shape := *p.shape
		if shape.Kind == "ellipse" && !p.explicit {
			shape.Centre[0].Share, shape.Centre[1].Share = 0, 0
			shape.Centre[0].Pixels, shape.Centre[1].Pixels = sx, sy
		}
		if shape.circularBox(w, h) {
			r := w / 2
			turn = p.distance.Of(2*math.Pi*r) / r
			tx, ty = r+r*math.Sin(turn), r-r*math.Cos(turn)
		} else if shape.Kind == "ellipse" {
			cx, cy, rx, ry := shape.Ellipse(w, h)
			switch {
			case rx <= 0 || ry <= 0:
				tx, ty = cx, cy
			case rx == ry:
				theta := p.distance.Of(2*math.Pi*rx) / rx
				tx, ty, turn = cx+rx*math.Cos(theta), cy+ry*math.Sin(theta), theta+math.Pi/2
			default:
				tx, ty, _ = p.point(shape.Outline(w, h).Lines)
				// Use the tangent of the ellipse, independent of the outline's segment size.
				turn = math.Atan2(ry*(tx-cx)/rx, -rx*(ty-cy)/ry)
			}
		} else {
			lines := shape.Outline(w, h).Lines
			if len(lines) == 0 && len(shape.Commands) > 0 {
				from := shape.Commands[0].To
				tx, ty = from[0].Of(w), from[1].Of(h)
			} else if len(lines) == 0 {
				return affine.Translate(0, 0)
			}
			if shape.Kind != "shape" && shape.Kind != "url" && len(lines) > 0 && len(lines[0]) > 0 {
				if shape.Corners != nil {
					// A rounded rectangle starts at the top edge after the first corner.
					line := lines[0]
					i := 0
					for i+1 < len(line) && line[i+1][1] < line[i][1] {
						i++
					}
					lines[0] = append(line[i:], line[:i]...)
				}
				lines[0] = append(lines[0], lines[0][0])
			}
			if len(lines) > 0 {
				tx, ty, turn = p.point(lines)
			}
		}
	}
	if p.local {
		tx += x
		ty += y
	}
	if p.fixed {
		turn = 0
	}
	return affine.Translate((tx-x)*zoom-ox, (ty-y)*zoom-oy).Mul(transform.Rotation(turn + p.turn)).Mul(affine.Translate(ox-ax*zoom, oy-ay*zoom))
}

// A circle traced from the top of a border box has an exact tangent.
func (s *Shape) circularBox(w, h float64) bool {
	if s.Kind != "" || s.cornerShapes != [4]cornerShape{} || s.Corners == nil || w <= 0 || w != h {
		return false
	}
	for _, r := range s.Corners {
		if r[0].Evaluate(w) != w/2 || r[1].Evaluate(h) != h/2 {
			return false
		}
	}
	return true
}

func (p *MotionPath) point(lines [][][2]float64) (x, y, turn float64) {
	length := 0.
	for _, line := range lines {
		for i := 1; i < len(line); i++ {
			length += math.Hypot(line[i][0]-line[i-1][0], line[i][1]-line[i-1][1])
		}
	}
	dist := p.distance.Of(length)
	if p.closed && length > 0 {
		dist = math.Mod(dist, length)
		if dist < 0 {
			dist += length
		}
	} else {
		dist = max(0, min(dist, length))
	}
	for _, line := range lines {
		for i := 1; i < len(line); i++ {
			a, b := line[i-1], line[i]
			dx, dy := b[0]-a[0], b[1]-a[1]
			size := math.Hypot(dx, dy)
			if size == 0 {
				x, y = b[0], b[1]
				continue
			}
			x, y, turn = b[0], b[1], math.Atan2(dy, dx)
			if dist <= size {
				return a[0] + dx*dist/size, a[1] + dy*dist/size, turn
			}
			dist -= size
		}
	}
	return
}
