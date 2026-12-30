package svg

import (
	"image"
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg/pathdata"

	"golang.org/x/net/html"
)

// View returns how a viewBox maps to the pixels of a picture of the drawing,
// which is placed in them by its preserveAspectRatio.
func View(box, placed string, w, h float64) (affine.Matrix, bool) {
	view, ok := numbers(box, 4)
	if !ok || len(view) == 0 {
		return affine.Translate(0, 0), ok
	}
	if len(view) != 4 || !(view[2] >= 0.001 && view[3] >= 0.001) {
		return affine.Matrix{}, false
	}
	t := fit(view, placed, w, h)
	return affine.Matrix{t.scale, 0, t.x, 0, t.scaleY, t.y}, true
}

// fit maps a view to an area by the value of preserveAspectRatio. The view is
// centred and shown whole unless that says otherwise.
func fit(view []float64, placed string, w, h float64) transform {
	t := transform{scale: w / view[2], scaleY: h / view[3]}
	align, how, _ := strings.Cut(strings.TrimSpace(placed), " ")
	if align != "none" {
		if t.scale = min(t.scale, t.scaleY); strings.TrimSpace(how) == "slice" {
			t.scale = max(w/view[2], h/view[3])
		}
		t.scaleY = t.scale
	}
	part := func(axis string) float64 {
		switch {
		case strings.Contains(align, axis+"Min"):
			return 0
		case strings.Contains(align, axis+"Max"):
			return 1
		}
		return .5
	}
	t.x = (w-view[2]*t.scale)*part("x") - view[0]*t.scale
	t.y = (h-view[3]*t.scaleY)*part("Y") - view[1]*t.scaleY
	return t
}

// Placing is how the styles of a shape move it.
type Placing struct {
	Route     *style.MotionPath
	Transform *style.Transform
	Origin    *[2]paint.Extent
	Box       string      // transform-box
	Area      *[4]float64 // where that is, in the coordinates of the element
	Whole     bool        // the transform attribute isn't used
}

// PlacingOf returns how the styles of a page move a shape.
func PlacingOf(c *style.Computed) Placing {
	return Placing{Route: c.Route, Transform: c.Transform, Origin: c.Origin, Box: c.TransformBox, Whole: c.Listed()}
}

// Matrix returns the transform of an element, from its styles and attributes.
// It is around the start of a view of the given size.
func (p Placing) Matrix(transform, origin string, view [2]float64) affine.Matrix {
	return p.within(transform, origin, func(string) [4]float64 { return [4]float64{2: view[0], 3: view[1]} })
}

// MatrixIn returns it for an element that has a way to measure its own boxes,
// as their left, top, width and height.
func (p Placing) MatrixIn(transform, origin string, view [2]float64, measure func(box string) ([4]float64, bool)) affine.Matrix {
	return p.within(transform, origin, func(box string) [4]float64 {
		if box != "" && box != "view-box" {
			if area, ok := measure(box); ok {
				return area
			}
		}
		return [4]float64{2: view[0], 3: view[1]}
	})
}

func (p Placing) matrix(a attrs, tag string, at pen, budget, work *int) affine.Matrix {
	if p.Box == "" {
		p.Box = a["transform-box"]
	}
	return p.within(a["transform"], a["transform-origin"], func(box string) [4]float64 {
		out := [4]float64{2: at.view[0], 3: at.view[1]}
		if box == "" || box == "view-box" {
			return out
		}
		if p.Area != nil {
			return *p.Area
		}
		a.resolve(at.view)
		t, _ := at.box(a.shape(tag), budget, work)
		if t.scale < 0 || t.scaleY < 0 {
			return out // nothing to measure, as of a group
		}
		if (box == "stroke-box" || box == "border-box") && at.stroke != "" && at.stroke != "none" && at.strokeWidth > 0 && a["vector-effect"] != "non-scaling-stroke" {
			t.x, t.y = t.x-at.strokeWidth/2, t.y-at.strokeWidth/2
			t.scale, t.scaleY = t.scale+at.strokeWidth, t.scaleY+at.strokeWidth
		}
		return [4]float64{t.x, t.y, t.scale, t.scaleY}
	})
}

func (p Placing) within(transform, origin string, area func(box string) [4]float64) affine.Matrix {
	m := affine.Translate(0, 0)
	if p.Whole {
		transform = ""
	}
	if p.Route == nil && p.Transform == nil && strings.TrimSpace(transform) == "" {
		return m
	}
	own := style.TransformAttributes("", origin)
	listed, ok := Matrix(transform)
	if !ok {
		// Styles have units, though the angles of a slant have none here.
		// What isn't valid as either does nothing.
		listed = affine.Translate(0, 0)
		if strings.Contains(transform, "skew") {
			transform = ""
		}
		own = style.TransformAttributes(transform, origin)
	}
	if p.Origin == nil {
		p.Origin = own.Origin
	}
	if p.Route == nil && p.Transform == nil && own.Transform == nil && p.Origin == nil {
		return listed
	}
	r := area(p.Box)
	for _, t := range []*style.Transform{p.Transform, own.Transform} {
		if t != nil {
			m = m.Mul(t.Matrix(r[2], r[3]))
		}
	}
	m = m.Mul(listed)
	x, y := r[0], r[1]
	if p.Origin != nil {
		x, y = x+p.Origin[0].Of(r[2]), y+p.Origin[1].Of(r[3])
	}
	if p.Route != nil {
		view := area("view-box")
		m = p.Route.SVGMatrix(view[2], view[3], r, x, y).Mul(m)
	}
	return m.Around(x, y)
}

// Matrix reads a transform attribute, which is a list of functions.
func Matrix(raw string) (affine.Matrix, bool) {
	out := affine.Translate(0, 0)
	for raw = strings.Trim(raw, " ,\n\r\t"); raw != ""; raw = strings.TrimLeft(raw, " ,\n\r\t") {
		name, rest, ok := strings.Cut(raw, "(")
		body, after, closed := strings.Cut(rest, ")")
		v, valid := numbers(body, 6)
		if !ok || !closed || !valid || len(v) == 0 || strings.HasSuffix(strings.TrimSpace(body), ",") {
			return out, false
		}
		n := len(v)
		get := func(i int, missing float64) float64 {
			if i < n {
				return v[i]
			}
			return missing
		}
		var m affine.Matrix
		switch name = strings.TrimSpace(name); {
		case name == "matrix" && n == 6:
			m = affine.Matrix{v[0], v[2], v[4], v[1], v[3], v[5]}
		case name == "translate" && n <= 2:
			m = affine.Translate(v[0], get(1, 0))
		case name == "scale" && n <= 2:
			m = affine.Matrix{v[0], 0, 0, 0, get(1, v[0]), 0}
		case name == "rotate" && (n == 1 || n == 3):
			sin, cos := math.Sincos(v[0] * math.Pi / 180)
			m = affine.Matrix{cos, -sin, 0, sin, cos, 0}.Around(get(1, 0), get(2, 0))
		case name == "skewX" && n == 1:
			m = affine.Matrix{1, math.Tan(v[0] * math.Pi / 180), 0, 0, 1, 0}
		case name == "skewY" && n == 1:
			m = affine.Matrix{1, 0, 0, math.Tan(v[0] * math.Pi / 180), 1, 0}
		default:
			return out, false
		}
		out, raw = out.Mul(m), after
	}
	return out, true
}

// Outline has the size of an inline SVG but none of its shapes.
func Outline(attribute func(string) string, em float64) *Scalable {
	a := attrs{}
	for _, key := range []string{"viewBox", "width", "height"} {
		if v := attribute(key); !strings.HasSuffix(v, "%") {
			a[key] = v
		}
	}
	view, ok := numbers(a["viewBox"], 4)
	if !ok || len(view) != 4 || !(view[2] >= 0.001 && view[3] >= 0.001) {
		view = nil
	}
	v := &Scalable{RGBA: &image.RGBA{}}
	w, h := v.natural(a, view, em)
	v.Rect.Max = image.Pt(int(math.Ceil(min(w, 1<<20))), int(math.Ceil(min(h, 1<<20))))
	return v
}

// ResolveMotion snapshots local SVG geometry for offset-path.
func ResolveMotion(route *style.MotionPath, n *html.Node, view [2]float64) *style.MotionPath {
	if n == nil || n.Namespace != "svg" {
		return route.Resolve(nil)
	}
	a := shapeAttributes(n, view)
	if n.Data == "circle" || n.Data == "ellipse" {
		rx, ry := a.value("rx", a.value("r", 0)), a.value("ry", a.value("r", 0))
		if rx <= 0 || ry <= 0 {
			return route.Resolve(nil)
		}
		return route.Resolve(&style.Shape{Kind: "ellipse", Centre: [2]paint.Extent{{Pixels: a.value("cx", 0)}, {Pixels: a.value("cy", 0)}}, Radii: [2]paint.Extent{{Pixels: rx}, {Pixels: ry}}})
	}
	data := strings.TrimSpace(a.shape(n.Data))
	if data == "" {
		return route.Resolve(nil)
	}
	lines := pathdata.Motion(data)
	return route.Resolve(&style.Shape{Kind: "url", Path: data, Lines: lines})
}

func shapeAttributes(n *html.Node, view [2]float64) attrs {
	a := attrs{}
	for _, v := range n.Attr {
		a[v.Key] = v.Val
	}
	a.resolve(vec(view))
	return a
}

// Geometry returns continuous contours, including explicit closing segments.
func Geometry(n *html.Node, view [2]float64) [][][2]float64 {
	return pathdata.Motion(shapeAttributes(n, view).shape(n.Data))
}
