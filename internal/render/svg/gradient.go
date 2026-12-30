package svg

import (
	"image"
	"image/color"
	"image/draw"
	"maps"
	"math"
	"sort"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/image/vector"
)

type stop struct {
	offset float64
	colour color.RGBA
}

// Paint gradients in their own coordinate space, independent of any
// rotations or reflections applied to the referencing element.
type paintGradient struct {
	transform
	x, y, dx, dy, radius float64
	// A radial gradient starts from a circle around its focus, usually a point at its centre.
	fx, fy, fr float64
	focal      bool
	spread     string
	stops      []stop
}

// gradientDef is a gradient as written. Where it goes depends on the shape that it fills.
type gradientDef struct {
	attrs
	radial bool
	stops  []stop
}

// gradient finds the gradient of a fill or stroke, with what it takes from those it links to.
func (d definitions) gradient(paint string) *gradientDef {
	id, ok := strings.CutPrefix(strings.TrimSpace(paint), "url(")
	if !ok || d.gradients == nil {
		return nil
	}
	id, _, _ = strings.Cut(id, ")")
	found := d.gradients[strings.Trim(id, `"' `)]
	if found == nil {
		return nil
	}
	g := gradientDef{maps.Clone(found.attrs), found.radial, found.stops}
	for range 8 {
		if found = d.gradients[found.attrs["href"]]; found == nil {
			break
		}
		for k, v := range found.attrs {
			if _, own := g.attrs[k]; !own {
				g.attrs[k] = v
			}
		}
		if len(g.stops) == 0 {
			g.stops = found.stops
		}
	}
	return &g
}

// place works out where the gradient goes for a shape drawn with a pen, whose path is d.
// It is nil if there is nothing to paint.
func (def *gradientDef) place(p pen, d string, budget, work *int) *paintGradient {
	a := def.attrs
	g := &paintGradient{transform: transform{scale: 1, scaleY: 1}, spread: a["spreadMethod"], stops: def.stops}
	if len(g.stops) == 0 {
		return nil
	}
	view := vec{1, 1}
	if a["gradientUnits"] == "userSpaceOnUse" {
		view = p.view
	} else {
		var ok bool
		if g.transform, ok = p.box(d, budget, work); !ok {
			return nil
		}
	}
	if tr := a["gradientTransform"]; tr != "" {
		if body, ok := strings.CutPrefix(tr, "scale("); ok && strings.HasSuffix(body, ")") {
			v, ok := numbers(body[:len(body)-1], 2)
			if !ok || len(v) == 0 {
				return nil
			}
			g.transform = g.compose(transform{scale: v[0], scaleY: v[len(v)-1]})
		} else if !g.apply(attrs{"transform": tr}) {
			return nil
		}
	}
	if !(math.Abs(g.det()) >= 1e-12) {
		return nil
	}
	at := func(key, def string, base float64) float64 {
		if raw, ok := a[key]; ok {
			def = raw
		}
		return length(def, base)
	}
	if def.radial {
		g.x, g.y, g.radius = at("cx", "50%", view[0]), at("cy", "50%", view[1]), at("r", "50%", view.diagonal())
		g.fx, g.fy, g.fr = g.x, g.y, at("fr", "0", view.diagonal())
		if a["fx"] != "" {
			g.fx = at("fx", "", view[0])
		}
		if a["fy"] != "" {
			g.fy = at("fy", "", view[1])
		}
		if !(g.radius >= 0 && g.fr >= 0) || math.IsNaN(g.x+g.y+g.fx+g.fy) {
			return nil
		}
		g.focal = g.fx != g.x || g.fy != g.y || g.fr != 0
		if g.radius == 0 {
			g.stops = g.stops[len(g.stops)-1:]
		}
		return g
	}
	g.x, g.y = at("x1", "0", view[0]), at("y1", "0", view[1])
	dx, dy := at("x2", "100%", view[0])-g.x, at("y2", "0", view[1])-g.y
	size := dx*dx + dy*dy
	switch {
	case math.IsNaN(size):
		return nil
	case size == 0:
		g.stops = g.stops[len(g.stops)-1:]
	default:
		g.dx, g.dy = dx/size, dy/size
	}
	return g
}

// box maps a square of side 1 to the box around a path, before its transform.
func (p pen) box(d string, budget, work *int) (transform, bool) {
	path := strokePath{work: work}
	p.path(&path, d, budget)
	low, high := vec{math.Inf(1), math.Inf(1)}, vec{math.Inf(-1), math.Inf(-1)}
	for _, c := range path.contours {
		for _, q := range c.points {
			x, y := p.inverse(q[0], q[1])
			low, high = vec{min(low[0], x), min(low[1], y)}, vec{max(high[0], x), max(high[1], y)}
		}
	}
	w, h := high[0]-low[0], high[1]-low[1]
	return transform{x: low[0], y: low[1], scale: w, scaleY: h}, w > 1e-5 && h > 1e-5
}

// along is how far a point is through the gradient, from 0 to 1 between its ends.
func (g *paintGradient) along(x, y float64) float64 {
	t := (x-g.x)*g.dx + (y-g.y)*g.dy
	switch {
	case g.focal:
		// The largest circle between the two that goes through the point.
		cx, cy, cr := g.x-g.fx, g.y-g.fy, g.radius-g.fr
		px, py := x-g.fx, y-g.fy
		a, b, c := cx*cx+cy*cy-cr*cr, px*cx+py*cy+g.fr*cr, px*px+py*py-g.fr*g.fr
		if math.Abs(a) < 1e-9 {
			t = c / (2 * b)
		} else {
			root := math.Sqrt(max(0, b*b-a*c))
			t = max((b+root)/a, (b-root)/a)
		}
	case g.radius > 0:
		t = math.Hypot(x-g.x, y-g.y) / g.radius
	}
	switch g.spread {
	case "repeat":
		t -= math.Floor(t)
	case "reflect":
		t = math.Abs(t - 2*math.Round(t/2))
	}
	return t
}

func (g *gradientDef) add(a attrs, inline *style.Inherited) bool {
	for _, d := range parser.Declarations(a["style"]) {
		if d.Name == "stop-color" || d.Name == "stop-opacity" {
			a[d.Name] = d.Value
		}
	}
	if inline != nil {
		for _, key := range []string{"stop-color", "stop-opacity"} {
			if raw, ok := a[key]; ok {
				a[key] = inline.ExpandVariables(raw)
			}
		}
	}
	offset := 0.
	if raw := a["offset"]; raw != "" {
		v, ok := value.Ratio(raw)
		if !ok {
			return false
		}
		offset = min(1, max(0, v))
	}
	if n := len(g.stops); n > 0 {
		offset = max(offset, g.stops[n-1].offset)
	}
	col := color.RGBA{A: 255}
	if s := a["stop-color"]; s != "" {
		var ok bool
		col, ok = colour.Parse(s)
		if !ok {
			return false
		}
	}
	opacity := a.value("stop-opacity", 1)
	if math.IsNaN(opacity) {
		return false
	}
	g.stops = append(g.stops, stop{offset, Fade(col, opacity)})
	return true
}

// Fade makes a colour, which is premultiplied, more transparent.
func Fade(c color.RGBA, opacity float64) color.RGBA {
	if opacity >= 1 {
		return c
	}
	scale := func(v uint8) uint8 { return uint8(float64(v)*max(0, opacity) + .5) }
	return color.RGBA{scale(c.R), scale(c.G), scale(c.B), scale(c.A)}
}

type gradientImage struct {
	*paintGradient
	pen     pen
	bounds  image.Rectangle
	opacity float64
}

func (g gradientImage) Bounds() image.Rectangle { return g.bounds }
func (g gradientImage) ColorModel() color.Model { return color.RGBAModel }
func (g gradientImage) At(x, y int) color.Color {
	return g.rgba(x, y)
}
func (g *gradientImage) rgba(x, y int) color.RGBA {
	u, v := g.pen.inverse(float64(x)+.5, float64(y)+.5)
	u, v = g.inverse(u, v)
	t := g.along(u, v)
	i := sort.Search(len(g.stops), func(i int) bool { return g.stops[i].offset > t })
	if i == 0 {
		return Fade(g.stops[0].colour, g.opacity)
	}
	if i == len(g.stops) {
		return Fade(g.stops[i-1].colour, g.opacity)
	}
	a, b := g.stops[i-1], g.stops[i]
	f := (t - a.offset) / (b.offset - a.offset)
	mix := func(x, y uint8) uint8 { return uint8((1-f)*float64(x) + f*float64(y) + .5) }
	l, r := a.colour, b.colour
	return Fade(color.RGBA{mix(l.R, r.R), mix(l.G, r.G), mix(l.B, r.B), mix(l.A, r.A)}, g.opacity)
}

// Let vector emit 16-bit coverage directly into Set. This keeps antialiased
// edges exact without boxing two colours per pixel or storing a second mask.
type gradientTarget struct {
	*image.RGBA
	gradient gradientImage
}

func (dst *gradientTarget) Set(x, y int, coverage color.Color) {
	_, _, _, m := coverage.RGBA()
	if m == 0 {
		return
	}
	sr, sg, sb, sa := dst.gradient.rgba(x-dst.Rect.Min.X, y-dst.Rect.Min.Y).RGBA()
	dr, dg, db, da := dst.RGBAAt(x, y).RGBA()
	inv := 0xffff - sa*m/0xffff
	over := func(s, d uint32) uint8 { return uint8(((d*inv + s*m) / 0xffff) >> 8) }
	dst.SetRGBA(x, y, color.RGBA{over(sr, dr), over(sg, dg), over(sb, db), over(sa, da)})
}

// drawPath fills what is rasterized into an area, which is relative to dst.
func drawPath(r *vector.Rasterizer, dst *image.RGBA, src image.Image, area image.Rectangle) {
	at := area.Add(dst.Rect.Min)
	if g, ok := src.(gradientImage); ok {
		op := r.DrawOp
		r.DrawOp = draw.Src
		r.Draw(&gradientTarget{dst, g}, at, image.Opaque, image.Point{})
		r.DrawOp = op
		return
	}
	r.Draw(dst, at, src, area.Min)
}
