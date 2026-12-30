package style

import (
	"cmp"
	"math"
	"regexp"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/style/shape"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Shape is a clip-path, measured from a box of its element.
type Shape struct {
	Kind         string // inset, ellipse, polygon, path or shape, or empty for the box with its corners
	source       string // the value it was read from
	Box          string // border-box if empty
	View         bool   // measured from the view of a drawing, for a shape in one
	Insets       [4]paint.Extent
	Corners      *Corners // of an inset, as shares of the box
	cornerShapes [4]cornerShape
	Centre       [2]paint.Extent
	Radii        [2]paint.Extent
	Reach        [2]string // closest-side or farthest-side, for a radius that isn't given
	Circle       bool
	Points       [][2]paint.Extent
	Round        float64 // the radius of the corners of a polygon
	EvenOdd      bool
	Path         string
	// Ref is the id of a clipPath element, whose own shapes layout puts in Lines.
	Ref   string
	Lines [][][2]float64
	Share bool // the lines are shares of the box
	// Text is what the clipPath element has of that, and Letters are lines
	// around each letter in it.
	Text    []ShapeText
	Letters [][][2]float64
	// File is the drawing that has the clipPath element, if it isn't the page.
	File ImageSource
	// Moved is the transform of a clipPath element, whose lengths Zoom enlarges.
	Moved *affine.Matrix
	// Within is another clip on what is left, from the same box.
	Within *Shape
	// Commands draw a shape().
	Commands []ShapeCommand
	root     float64 // the size of a rem in them
	Zoom     float64 // how much larger Path is drawn, or 0 for no more than it says
}

// ShapeText is a text element in a clipPath, moved by a matrix.
type ShapeText struct {
	Node   *html.Node
	Matrix affine.Matrix
}

// Rectangle reports whether a shape has only straight, upright sides, so that
// what it clips needs no picture of its own.
func (s *Shape) Rectangle() bool { return s.Kind == "inset" && s.Corners == nil && s.Box == "" }

// Cut reports whether an element and its contents are cut to a shape as one
// picture. An upright rectangle needs only a clip, unless it turns.
func (c *Computed) Cut() bool {
	return c.ClipPath != nil && (!c.ClipPath.Rectangle() || c.Transform != nil)
}

// shape reads the value of clip-path. It returns nil for none.
func (c *Computed) shape(v string, root float64) (*Shape, bool) {
	return c.shapeIn(v, root, "")
}
func (c *Computed) shapeIn(v string, root float64, defaultBox string) (*Shape, bool) {
	switch syntax.ASCIILower(v) {
	case "none", "initial", "unset":
		return nil, true
	}
	var s *Shape
	box := ""
	for _, field := range syntax.SplitValues(v, false) {
		if len(field) > 4 && strings.EqualFold(field[:4], "url(") {
			ref, ok := syntax.Address(field)
			if !ok || s != nil {
				return nil, false
			}
			// One in another document keeps the #, which no id that is looked
			// for in the page starts with.
			id, local := strings.CutPrefix(ref, "#")
			s = &Shape{Kind: "url", Ref: id}
			if !local {
				s.Ref, s.File.Src = "#"+ref, ref
			}
			continue
		}
		if low := syntax.ASCIILower(field); !strings.HasPrefix(low, "path(") {
			field = low
		} else {
			field = low[:5] + field[5:]
		}
		switch field {
		case "border-box", "half-border-box", "margin-box", "padding-box", "content-box", "fill-box", "stroke-box", "view-box":
			if box != "" {
				return nil, false
			}
			box = field
			continue
		}
		name, body, ok := strings.Cut(field, "(")
		body, closed := strings.CutSuffix(body, ")")
		if !ok || !closed || s != nil {
			return nil, false
		}
		if s, ok = c.basicShape(name, strings.TrimSpace(body), root); !ok {
			return nil, false
		}
	}
	if s == nil {
		if box == "" {
			return nil, false
		}
		s = &Shape{}
	}
	if box == "" {
		box = defaultBox
	}
	s.source = v
	s.View = box == "view-box"
	switch box {
	case "border-box", "stroke-box", "view-box":
	case "fill-box":
		s.Box = "content-box"
	default:
		s.Box = box
	}
	return s, true
}

func (c *Computed) basicShape(name, body string, root float64) (*Shape, bool) {
	s := &Shape{Kind: name}
	switch name {
	case "inset", "rect", "xywh":
		return s, c.insetShape(s, body, root)
	case "circle", "ellipse":
		s.Kind, s.Circle = "ellipse", name == "circle"
		fields := syntax.SplitValues(body, false)
		radii, ok := c.centre(&s.Centre, fields, root)
		want := 2
		if s.Circle {
			want = 1
		}
		if !ok || len(radii) != 0 && len(radii) != want {
			return nil, false
		}
		s.Reach = [2]string{"closest-side", "closest-side"}
		for i, field := range radii {
			switch field {
			case "closest-side", "farthest-side", "closest-corner", "farthest-corner":
				s.Reach[i] = field
				continue
			}
			if s.Radii[i], ok = c.extent(field, root); !ok {
				return nil, false
			}
			if e := &s.Radii[i]; e.Share <= 0 && e.Pixels <= 0 {
				*e = paint.Extent{} // a sum that came to less
			}
			s.Reach[i] = ""
		}
		return s, true
	case "polygon":
		points := syntax.SplitValues(body, true)
		if len(points) > 0 {
			fields, first := syntax.SplitValues(points[0], false), 0
			if len(fields) > 0 && (fields[0] == "evenodd" || fields[0] == "nonzero") {
				s.EvenOdd, first = fields[0] == "evenodd", 1
			}
			if len(fields) == first+2 && fields[first] == "round" {
				r, ok := c.extent(fields[first+1], root)
				if !ok || r.Share != 0 || r.Pixels < 0 {
					return nil, false
				}
				s.Round, first = r.Pixels, first+2
			}
			if first > 0 {
				if first != len(fields) {
					return nil, false
				}
				points = points[1:]
			}
		}
		if len(points) == 0 || len(points) > 4096 {
			return nil, false
		}
		for _, point := range points {
			fields := syntax.SplitValues(point, false)
			if len(fields) != 2 {
				return nil, false
			}
			var p [2]paint.Extent
			for i, field := range fields {
				var ok bool
				if p[i], ok = c.extent(field, root); !ok {
					return nil, false
				}
			}
			s.Points = append(s.Points, p)
		}
		return s, true
	case "shape":
		return s, c.shapeCommands(s, body, root)
	case "path":
		rule, rest, ok := strings.Cut(body, ",")
		if rule = syntax.ASCIILower(strings.TrimSpace(rule)); ok && (rule == "evenodd" || rule == "nonzero") {
			s.EvenOdd, body = rule == "evenodd", strings.TrimSpace(rest)
		}
		if len(body) < 3 || body[0] != '"' && body[0] != '\'' || body[len(body)-1] != body[0] {
			return nil, false
		}
		s.Path = body[1 : len(body)-1]
		return s, true
	}
	return nil, false
}

// insetShape reads inset(), rect() or xywh(), all as insets.
func (c *Computed) insetShape(s *Shape, body string, root float64) bool {
	fields := syntax.SplitValues(body, false)
	for i, field := range fields {
		if field != "round" {
			continue
		}
		var rounded Computed
		rounded.Size, rounded.viewport = c.Size, c.viewport
		rounded.radius("border-radius", strings.Join(fields[i+1:], " "), root)
		if rounded.Corners == nil {
			return false
		}
		for _, d := range rounded.Corners {
			if d[0].Evaluate(1000) > 0 && d[1].Evaluate(1000) > 0 {
				s.Corners = rounded.Corners
			}
		}
		fields = fields[:i]
		break
	}
	var edges [4]paint.Extent
	if len(fields) < 1 || len(fields) > 4 || s.Kind != "inset" && len(fields) != 4 {
		return false
	}
	for i, field := range fields {
		var ok bool
		if field == "auto" && s.Kind == "rect" {
			if i == 1 || i == 2 {
				edges[i].Share = 1
			}
			continue
		}
		if edges[i], ok = c.extent(field, root); !ok {
			return false
		}
		if s.Kind == "xywh" && i > 1 && strings.HasPrefix(field, "-") {
			return false
		}
	}
	rest := func(e ...paint.Extent) paint.Extent {
		left := paint.Extent{Share: 1}
		for _, e := range e {
			left.Share -= e.Share
			left.Pixels -= e.Pixels
		}
		return left
	}
	switch s.Kind {
	case "inset":
		for i, k := range box.EdgeOrder[len(fields)-1] {
			s.Insets[i] = edges[k]
		}
	case "rect":
		s.Insets = [4]paint.Extent{edges[0], rest(edges[1]), rest(edges[2]), edges[3]}
	case "xywh":
		s.Insets = [4]paint.Extent{edges[1], rest(edges[0], edges[2]), rest(edges[1], edges[3]), edges[0]}
	}
	s.Kind = "inset"
	return true
}

// Outline places the shape in its box, which has a size in CSS pixels. The
// path in it is not traced yet.
func (s *Shape) Outline(w, h float64) *paint.Outline {
	out := &paint.Outline{EvenOdd: s.EvenOdd}
	var line [][2]float64
	arc := func(x, y, rx, ry, from, to float64) {
		steps := int(math.Ceil(math.Abs(to-from) * math.Sqrt(max(rx, ry, 1)) * 1.5))
		for i := range steps + 1 {
			sin, cos := math.Sincos(from + (to-from)*float64(i)/float64(steps))
			line = append(line, [2]float64{x + rx*cos, y + ry*sin})
		}
	}
	switch s.Kind {
	case "url":
		across, down := cmp.Or(s.Zoom, 1), cmp.Or(s.Zoom, 1)
		if s.Share {
			across, down = w, h
		}
		for _, from := range s.Lines {
			for _, p := range from {
				line = append(line, [2]float64{p[0] * across, p[1] * down})
			}
			out.Lines, line = append(out.Lines, line), nil
		}
		return out
	case "", "inset":
		x0, y0, x1, y1 := s.Rect(w, h)
		var r [4][2]float64
		if s.Corners != nil {
			for i, d := range s.Corners {
				r[i] = [2]float64{d[0].Evaluate(w), d[1].Evaluate(h)}
			}
			fit := 1.0
			for _, side := range [4][2]float64{{r[0][0] + r[1][0], x1 - x0}, {r[2][0] + r[3][0], x1 - x0}, {r[0][1] + r[3][1], y1 - y0}, {r[1][1] + r[2][1], y1 - y0}} {
				if side[0] > side[1] {
					fit = min(fit, side[1]/side[0])
				}
			}
			for i := range r {
				r[i][0] *= fit
				r[i][1] *= fit
			}
		}
		for i, at := range [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} {
			rx, ry := r[i][0], r[i][1]
			if rx <= 0 || ry <= 0 || s.cornerShapes[i] == squareCorner {
				line = append(line, at)
				continue
			}
			x, y := at[0]+rx, at[1]+ry
			if i == 1 || i == 2 {
				x = at[0] - rx
			}
			if i > 1 {
				y = at[1] - ry
			}
			from := math.Pi * (1 + float64(i)/2)
			switch s.cornerShapes[i] {
			case bevelCorner:
				a, b := [2]float64{at[0], y}, [2]float64{x, at[1]}
				if i%2 == 1 {
					a, b = b, a
				}
				line = append(line, a, b)
			case scoopCorner:
				arc(at[0], at[1], rx, ry, from-math.Pi/2, from-math.Pi)
			default:
				arc(x, y, rx, ry, from, from+math.Pi/2)
			}
		}
	case "ellipse":
		x, y, rx, ry := s.Ellipse(w, h)
		if rx > 0 && ry > 0 {
			arc(x, y, rx, ry, 0, 2*math.Pi)
		}
	case "shape":
		out.Lines = shape.Trace(s.Commands, w, h)
		return out
	case "polygon":
		for _, p := range s.Points {
			line = append(line, [2]float64{p[0].Of(w), p[1].Of(h)})
		}
		if s.Round > 0 {
			line = rounded(line, s.Round)
		}
	}
	if line != nil {
		out.Lines = [][][2]float64{line}
	}
	return out
}

// rounded replaces the corners of a polygon with arcs of a circle, each no
// longer than reaches the middle of the shorter side beside it.
func rounded(line [][2]float64, r float64) [][2]float64 {
	var out [][2]float64
	for i, at := range line {
		before, after := line[(i+len(line)-1)%len(line)], line[(i+1)%len(line)]
		ax, ay, bx, by := before[0]-at[0], before[1]-at[1], after[0]-at[0], after[1]-at[1]
		a, b := math.Hypot(ax, ay), math.Hypot(bx, by)
		half := math.Tan(math.Abs(math.Atan2(ax*by-ay*bx, ax*bx+ay*by)) / 2)
		if a == 0 || b == 0 || half < 1e-6 || half > 1e6 {
			out = append(out, at)
			continue
		}
		reach := min(r/half, a/2, b/2)
		start := [2]float64{at[0] + ax/a*reach, at[1] + ay/a*reach}
		end := [2]float64{at[0] + bx/b*reach, at[1] + by/b*reach}
		out = append(append(out, start), shape.ArcPoints(start, end, reach*half, reach*half, 0, false, ax*by-ay*bx < 0)...)
	}
	return out
}

// Rect returns the sides of an inset in a box. Insets that meet leave nothing.
func (s *Shape) Rect(w, h float64) (x0, y0, x1, y1 float64) {
	side := func(before, after paint.Extent, size float64) (float64, float64) {
		a, b := before.Of(size), after.Of(size)
		if a+b >= size {
			at := size
			if a+b > 0 {
				at = size * a / (a + b)
			}
			return at, at
		}
		return a, size - b
	}
	x0, x1 = side(s.Insets[3], s.Insets[1], w)
	y0, y1 = side(s.Insets[0], s.Insets[2], h)
	return
}

// Ellipse resolves a circle or ellipse against its reference box.
func (s *Shape) Ellipse(w, h float64) (float64, float64, float64, float64) {
	x, y := s.Centre[0].Of(w), s.Centre[1].Of(h)
	near := func(reach string, sides ...float64) float64 {
		d := math.Abs(sides[0])
		for _, side := range sides[1:] {
			if strings.HasPrefix(reach, "farthest-") {
				d = max(d, math.Abs(side))
			} else {
				d = min(d, math.Abs(side))
			}
		}
		return d
	}
	rx, ry := s.Radii[0].Of(w), s.Radii[1].Of(h)
	if s.Circle {
		if rx = s.Radii[0].Of(math.Hypot(w, h) / math.Sqrt2); s.Reach[0] != "" {
			if reach := s.Reach[0]; strings.HasSuffix(reach, "-corner") {
				rx = math.Hypot(near(reach, x, w-x), near(reach, y, h-y))
			} else {
				rx = near(reach, x, w-x, y, h-y)
			}
		}
		ry = rx
	} else {
		if s.Reach[0] != "" {
			rx = near(s.Reach[0], x, w-x)
			if strings.HasSuffix(s.Reach[0], "-corner") {
				rx = math.Hypot(rx, near(s.Reach[0], y, h-y))
			}
		}
		if s.Reach[1] != "" {
			ry = near(s.Reach[1], y, h-y)
			if strings.HasSuffix(s.Reach[1], "-corner") {
				ry = math.Hypot(ry, near(s.Reach[1], x, w-x))
			}
		}
	}

	return x, y, rx, ry
}

var plainNumber = regexp.MustCompile(`(^|[\s,(])([-+]?[0-9.]+)($|[\s,)])`)

// ClipAttribute reads an SVG clip-path presentation attribute, whose lengths
// can have no unit.
func ClipAttribute(raw string) *Shape {
	if !strings.Contains(syntax.ASCIILower(raw), "path(") {
		for range 2 { // numbers side by side share the space between them
			raw = plainNumber.ReplaceAllString(raw, "${1}${2}px${3}")
		}
	}
	c := Computed{Inherited: Initial()}
	shape, _ := c.shape(raw, 16)
	return shape
}

func computedOutside(c *Computed, s string) string {
	if c.ShapeImage != nil {
		return computedImage(c, s)
	}
	return computedShape(c, c.ShapeOutside, s, true)
}
func computedClipPath(c *Computed, s string) string { return computedShape(c, c.ClipPath, s, false) }

// shapeCommands reads the arguments of a shape() for layout.
func (c *Computed) shapeCommands(s *Shape, body string, root float64) bool {
	args, ok := syntax.Tokens(body)
	if !ok {
		return false
	}
	text, ok := readShape(args)
	if !ok {
		return false
	}
	s.root = root
	s.Commands, s.EvenOdd, ok = text.Resolve(func(field string) (paint.Extent, bool) { return c.extent(field, root) })
	return ok
}

type ShapeCommand = shape.Command
type ShapeControl = shape.Control

var readShape shape.Reader = func(args []syntax.Token) (*shape.Text, bool) {
	return shape.Read(args, func(v string) (string, bool) {
		text, ok, _ := standardValue("object-position", v)
		return text, ok
	})
}

func computedShape(c *Computed, box *Shape, s string, lines bool) string {
	root := Initial().Size
	if box != nil && box.root > 0 {
		root = box.root
	}
	change := func(s string) string {
		if strings.HasSuffix(s, "%") {
			return s
		}
		if l, ok := length(s, c.Size, root, c.viewport); ok {
			return l.CSS()
		}
		return s
	}
	return readShape.Computed(s, lines, change)
}
