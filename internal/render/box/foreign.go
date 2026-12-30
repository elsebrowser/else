package box

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/svg/pathdata"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// foreign makes the boxes of what isn't SVG inside an inline SVG: the contents
// of its foreignObject elements. They go over the shapes, whatever the order
// they are in, as its text does.
func (g *generator) foreign(b *Box, in *html.Node) {
	for n := range in.ChildNodes() {
		if n.Type != html.ElementNode || n.Namespace != "svg" || g.Styles[n].Display == styles.None {
			continue
		}
		switch n.Data {
		case "g", "a", "svg", "switch":
			g.foreign(b, n)
		case "foreignObject":
			c := g.Styles[n]
			if ref, ok := syntax.Address(attribute(n, "mask")); c.Mask == nil && ok && strings.HasPrefix(ref, "#") {
				c.Mask = &styles.Mask{Backgrounds: styles.Backgrounds{Images: []styles.LayerImage{{ImageSource: styles.ImageSource{Src: ref}}}}}
			}
			if raw := attribute(n, "clip-path"); c.ClipPath == nil {
				// One in the units of the drawing narrows the area that it is in.
				if s := styles.ClipAttribute(raw); s != nil && (s.Ref == "" || g.shares(n, s.Ref)) {
					c.ClipPath = s
				}
			}
			g.clipped(n, &c)
			c.Display, c.Contents, c.Position, c.Float = styles.Block, false, "absolute", "none"
			c.Margin, c.Padding, c.Borders = styles.Edges{}, styles.Edges{}, styles.Borders{}
			c.Transform = &styles.Transform{} // it holds what is fixed in it
			g.made++
			k := &Box{Node: n, Style: &c, seq: g.made}
			for child := range n.ChildNodes() {
				k.Children = g.appendBoxes(k.Children, child, k)
			}
			g.arrange(k)
			b.Foreign = append(b.Foreign, k)
		}
	}
}

// layoutForeign lays out the foreignObject elements of a drawing of some size.
func (e *engine) layoutForeign(f *Fragment, size point) {
	b := f.Box
	view, ok := b.svgView(float64(size.X.Round()), float64(size.Y.Round()))
	if !ok || size.X <= 0 || size.Y <= 0 {
		return
	}
	d := drawing{p: &painter{page: e.page, e: e}, root: b.Node, view: [2]float64{pixels(size.X) / view[0], pixels(size.Y) / view[4]}}
	origin := pt(f.Border[3]+f.Pad[3], f.Border[0]+f.Pad[0])
	for _, k := range b.Foreign {
		m, area, ok := d.foreign(k.Node, view, image.Rect(0, 0, size.X.Round(), size.Y.Round()))
		if !ok {
			continue
		}
		side := func(l styles.Length, key string, whole float64) unit {
			if set(l) && !l.Auto {
				return max(0, resolve(l, units(whole)))
			}
			v, _ := attributeLength(k.Node, key, whole)
			return max(0, units(v))
		}
		x, _ := attributeLength(k.Node, "x", d.view[0])
		y, _ := attributeLength(k.Node, "y", d.view[1])
		w, h := side(k.Style.Width, "width", d.view[0]), side(k.Style.Height, "height", d.view[1])
		m = m.Mul(affine.Translate(x, y))
		in := space(w)
		in.height, in.forceW, in.forceH = h, w, h
		placed := e.layout(k, in)
		placed.Pos, placed.Margin = origin, [4]unit{}
		whole := func(v float64) int { return int(math.Round(max(-1<<28, min(1<<28, v)))) }
		view := image.Rect(whole(-x), whole(-y), whole(d.view[0]-x), whole(d.view[1]-y))
		placed.Placed = &placing{m, area, view}
		f.Children = append(f.Children, placed)
	}
}

// placing is how a drawing places HTML in it, from the start of the drawing.
type placing struct {
	m    affine.Matrix
	area image.Rectangle // of the drawing, less what clips it
	view image.Rectangle // of the drawing, in its own units and from the HTML
}

// foreign returns how an element of a drawing is placed from its start, and the
// part of its area that the clip paths of the element and those around it leave.
func (d *drawing) foreign(n *html.Node, view affine.Matrix, area image.Rectangle) (affine.Matrix, image.Rectangle, bool) {
	m := view
	if n.Parent != nil && n.Parent != d.root {
		var ok bool
		if m, area, ok = d.foreign(n.Parent, view, area); !ok {
			return m, area, false
		}
	}
	own, ok := d.placement(n)
	if m = m.Mul(own); ok {
		if clip, clipped := d.clip(n, m); clipped {
			area = area.Intersect(clip)
		}
	}
	return m, area, ok
}

// clip returns the bounds of the clip path that an element refers to, once
// moved by m. HTML is clipped to them, and not to the shapes themselves.
func (d *drawing) clip(n *html.Node, m affine.Matrix) (image.Rectangle, bool) {
	ref, ok := syntax.Address(strings.TrimSpace(attribute(n, "clip-path")))
	path := d.byID(n, strings.TrimPrefix(ref, "#"))
	if !ok || path == nil || attribute(path, "clipPathUnits") == "objectBoundingBox" {
		return image.Rectangle{}, false
	}
	lines, _, ok := d.clipLines(path, m)
	var out image.Rectangle
	for _, line := range lines {
		low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
		for _, p := range line {
			for i, v := range p {
				v = max(-1<<28, min(1<<28, v))
				low[i], high[i] = min(low[i], v), max(high[i], v)
			}
		}
		out = out.Union(image.Rect(int(math.Floor(low[0])), int(math.Floor(low[1])), int(math.Ceil(high[0])), int(math.Ceil(high[1]))))
	}
	return out, ok
}

// clipLines returns the lines around the shapes in a clipPath element, moved
// by m, and whether only what an odd number of them go round is inside. It
// fails for one with anything that can't be drawn as lines.
func (d *drawing) clipLines(path *html.Node, m affine.Matrix) (out [][][2]float64, evenOdd, ok bool) {
	if path.Data != "clipPath" || attribute(path, "clip-path") != "" {
		return nil, false, false
	}
	own, ok := d.placement(path)
	if !ok {
		return nil, false, false
	}
	out, evenOdd, inner, ok := d.clipShapes(path, m.Mul(own))
	return out, evenOdd, ok && inner == nil
}

// clipShapes does so without the transform of the clipPath itself. If a clip-path
// is on the only shape, it returns the element that has it.
func (d *drawing) clipShapes(path *html.Node, m affine.Matrix) (out [][][2]float64, evenOdd bool, clipped *html.Node, ok bool) {
	shapes := 0
	for k := range path.ChildNodes() {
		style := d.p.page.Styles[k]
		if k.Type != html.ElementNode || style.Display == styles.None || style.Invisible {
			continue
		}
		if k.Data == "title" || k.Data == "desc" {
			continue
		}
		own, ok := d.placement(k)
		if own = m.Mul(own); !ok {
			return nil, false, nil, false
		}
		if clipped != nil {
			return nil, false, nil, false
		}
		if attribute(k, "clip-path") != "" || style.ClipPath != nil {
			if clipped = k; shapes > 0 {
				return nil, false, nil, false
			}
		}
		shape, rule := k, attribute(k, "clip-rule")
		if k.Data == "use" {
			ref, ok := strings.CutPrefix(strings.TrimSpace(attribute(k, "href")), "#")
			if shape = d.byID(k, ref); !ok || shape == nil {
				continue
			}
			to, ok := d.placement(shape)
			if own = own.Mul(to); !ok || attribute(shape, "clip-path") != "" {
				return nil, false, nil, false
			}
			rule = cmp.Or(attribute(shape, "clip-rule"), rule)
		}
		if shape.Data == "text" && d.lettered != nil {
			d.lettered.Text = append(d.lettered.Text, styles.ShapeText{Node: shape, Matrix: own})
			d.lettered.Letters = append(d.lettered.Letters, d.around(shape, own)...)
			shapes++
			continue
		}
		lines, ok := d.clipShape(shape)
		if !ok {
			return nil, false, nil, false // text, or another drawing
		}
		shapes++
		evenOdd = shapes == 1 && cmp.Or(rule, attribute(path, "clip-rule")) == "evenodd"
		around := 0. // twice the area, which is negative the other way round
		var kept [][][2]float64
		for _, line := range lines {
			if len(line) < 3 {
				continue // it has no inside
			}
			for i, p := range line {
				x, y := move(own, p)
				line[i] = [2]float64{x, y}
			}
			for i, p := range line {
				q := line[(i+1)%len(line)]
				around += p[0]*q[1] - q[0]*p[1]
			}
			kept = append(kept, line)
		}
		// Shapes drawn opposite ways would make a hole where they overlap.
		if around < 0 {
			for _, line := range kept {
				slices.Reverse(line)
			}
		}
		out = append(out, kept...)
	}
	return out, evenOdd, clipped, true
}

// around returns lines around the ink of each letter in a text element.
func (d *drawing) around(n *html.Node, m affine.Matrix) (out [][][2]float64) {
	in := *d
	in.placed = func(l letters, _, _ float64, on affine.Matrix) {
		style := d.p.page.Styles[l.node]
		if on == (affine.Matrix{}) || style.Invisible {
			return
		}
		on = m.Mul(on).Mul(affine.Translate(0, d.baseline(l.node, style.Style)))
		for _, r := range l.text {
			b, _, ok := d.p.e.faces.Face(style.Style).GlyphBounds(r)
			if !ok || b.Empty() {
				continue
			}
			box := nowhere()
			box.add(float64(b.Min.X)/64, float64(b.Min.Y)/64)
			box.add(float64(b.Max.X)/64, float64(b.Max.Y)/64)
			line := box.corners()
			for i, p := range line {
				x, y := move(on, p)
				line[i] = [2]float64{x, y}
			}
			out = append(out, line)
		}
	}
	in.text(n, affine.Translate(0, 0))
	return out
}

// clipShape returns the lines around a shape.
func (d *drawing) clipShape(k *html.Node) ([][][2]float64, bool) {
	size := func(name string) float64 {
		whole := d.view[0]
		if strings.HasSuffix(name, "y") || name == "height" {
			whole = d.view[1]
		}
		v, _ := attributeLength(k, name, whole)
		return v
	}
	trace := pathdata.Trace
	if d.view == [2]float64{1, 1} { // the units are shares of a box
		trace = func(path string) [][][2]float64 { return pathdata.TraceFine(path, 1000) }
	}
	switch k.Data {
	case "path":
		return trace(attribute(k, "d")), true
	case "polygon", "polyline":
		return trace("M" + attribute(k, "points")), true
	case "rect":
		return trace(fmt.Sprintf("M%f %fh%fv%fh%f", size("x"), size("y"), size("width"), size("height"), -size("width"))), true
	case "circle", "ellipse":
		rx, ry := size("rx"), size("ry")
		if k.Data == "circle" {
			rx = size("r")
			ry = rx
		}
		if !(rx > 0 && ry > 0) {
			return nil, true
		}
		return trace(fmt.Sprintf("M%f %fa%f %f 0 0 1 %f 0a%f %f 0 0 1 %f 0", size("cx")-rx, size("cy"), rx, ry, 2*rx, rx, ry, -2*rx)), true
	}
	return nil, false
}

func (g *generator) finder() *drawing {
	if g.clips == nil {
		g.clips = &drawing{p: &painter{page: &g.Page}, root: g.Root, view: [2]float64{float64(g.Width), float64(g.Height)}}
	}
	return g.clips
}

// shares reports whether the clipPath with an id measures from a box.
func (g *generator) shares(n *html.Node, id string) bool {
	path := g.finder().byID(n, id)
	return path != nil && attribute(path, "clipPathUnits") == "objectBoundingBox"
}

// clipped gives a style the lines of the clipPath element that it refers to.
func (g *generator) clipped(n *html.Node, c *styles.Computed) *styles.Computed {
	ref := c.Route.Reference(g.URL)
	if ref != "" {
		c.Route = svg.ResolveMotion(c.Route, g.finder().byID(n, ref), g.finder().view)
	}
	if c.ClipPath != nil && c.ClipPath.Ref != "" {
		c.ClipPath = g.finder().resolve(n, c.ClipPath, 0)
	}
	return c
}

// resolve returns the shape of a clip-path that refers to a clipPath element,
// or the same one if there is none that can be drawn as lines.
func (d *drawing) resolve(n *html.Node, s *styles.Shape, depth int) *styles.Shape {
	const most = 8 // deep, which also ends any that lead back to themselves
	if s.Ref == "" || depth >= most {
		return s
	}
	in := *d
	var path *html.Node
	if s.File.Src == "" {
		path = d.byID(n, s.Ref)
	} else if path = svg.RemoteClip(d.p.page.Shapes[s.File], s.File.Src); path != nil {
		in.root, in.top, in.ids = path, nil, nil
	}
	if path == nil || path.Data != "clipPath" {
		return s
	}
	own, ok := in.placement(path)
	if !ok {
		return s
	}
	out := *s
	if out.Share = attribute(path, "clipPathUnits") == "objectBoundingBox"; out.Share {
		in.view = [2]float64{1, 1}
	}
	if !out.Share {
		in.lettered = &out
		if in.p.e == nil {
			p := *in.p
			p.e = &engine{faces: typography.Faces{}}
			defer p.e.faces.Close()
			in.p = &p
		}
	}
	var clipped *html.Node
	if out.Lines, out.EvenOdd, clipped, ok = in.clipShapes(path, affine.Translate(0, 0)); !ok {
		return s
	}
	out.Ref = ""
	if own != affine.Translate(0, 0) {
		out.Moved = &own
	}
	last := &out
	in.view, in.lettered = d.view, nil
	for _, k := range []*html.Node{path, clipped} {
		if k == nil {
			continue
		}
		by := in.p.page.Styles[k].ClipPath
		if by == nil {
			by = styles.ClipAttribute(attribute(k, "clip-path"))
		}
		if by == nil {
			continue
		}
		next := *by
		next.Zoom = s.Zoom
		for by = in.resolve(k, &next, depth+1); by != nil; by = by.Within {
			next := *by
			if next.Ref == "" {
				m := own
				if next.Moved != nil {
					m = m.Mul(*next.Moved)
				}
				next.Moved = &m
			}
			next.Within = nil
			last.Within = &next
			last = &next
		}
	}
	return &out
}

// place moves a fragment to its place in a drawing.
func (p spot) place(by *placing) spot {
	p.narrow(by.area.Add(snap(rect{Min: p.at, Max: p.at}).Min))
	m := by.m
	if m == affine.Translate(m[2], m[5]) && m[2] == float64(int(m[2])) && m[5] == float64(int(m[5])) {
		p.at = p.at.Add(pt(units(m[2]), units(m[5])))
		return p
	}
	m = m.Around(pixels(p.at.X), pixels(p.at.Y))
	if p.m != nil {
		m = p.m.Mul(m)
	}
	p.m = &m
	return p
}
