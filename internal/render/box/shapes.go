package box

import (
	"fmt"
	"image"
	"iter"
	"math"
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/svg/pathdata"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// outline is the least and the most of a shape along each axis. It is empty
// while the least is past the most.
type outline struct{ low, high [2]float64 }

func nowhere() outline {
	far := math.Inf(1)
	return outline{[2]float64{far, far}, [2]float64{-far, -far}}
}

func (e outline) empty() bool { return e.low[0] > e.high[0] || e.low[1] > e.high[1] }

func (e *outline) add(x, y float64) {
	for i, v := range [2]float64{x, y} {
		e.low[i], e.high[i] = min(e.low[i], v), max(e.high[i], v)
	}
}

// join adds another that is moved by m.
func (e *outline) join(o outline, m affine.Matrix) {
	if o.empty() {
		return
	}
	for _, p := range o.corners() {
		e.add(move(m, p))
	}
}

func (e outline) corners() [][2]float64 {
	return [][2]float64{e.low, {e.high[0], e.low[1]}, e.high, {e.low[0], e.high[1]}}
}

// pixels is the area of whole pixels that it touches.
func (e outline) pixels() image.Rectangle {
	whole := func(v float64) int { return int(max(-1<<28, min(1<<28, v))) }
	return image.Rect(whole(math.Floor(e.low[0]+1e-6)), whole(math.Floor(e.low[1]+1e-6)), whole(math.Ceil(e.high[0]-1e-6)), whole(math.Ceil(e.high[1]-1e-6)))
}

func move(m affine.Matrix, p [2]float64) (x, y float64) {
	x, y, _ = m.Apply(p[0], p[1])
	return x, y
}

// shapes records where the elements of an inline SVG are, for scripts and for
// the pointer, from the area that its picture covers.
func (p *painter) shapes(b *Box, area image.Rectangle, at spot) {
	record := p.page.Record && !p.page.ContainersOnly
	if !record && !p.page.Hits || area.Empty() {
		return
	}
	view, ok := b.svgView(float64(area.Dx()), float64(area.Dy()))
	if !ok {
		return
	}
	d := drawing{p: p, at: at, root: b.Node, view: [2]float64{float64(area.Dx()) / view[0], float64(area.Dy()) / view[4]}}
	d.at.narrow(area)
	d.trace = func(n *html.Node, box outline, m affine.Matrix) {
		if record && !box.empty() {
			on := nowhere()
			on.join(box, m)
			p.place(paint.ElementBox{Node: n, Bounds: on.pixels(), Drawn: true}, d.at)
		}
	}
	d.within(b.Node, nil, affine.Translate(float64(area.Min.X), float64(area.Min.Y)).Mul(view))
}

// Extent returns the box around an element of an SVG in its own coordinates,
// as its left, top, width and height, without its lines.
func Extent(page Page, n *html.Node) ([4]float64, bool) {
	faces := typography.Faces{}
	defer faces.Close()
	d := measurement(page, n, faces)
	return d.boundsOf(n)
}

// Reference returns the box that transform-box names for an element of an SVG,
// in its own coordinates.
func Reference(page Page, n *html.Node, name string) ([4]float64, bool) {
	faces := typography.Faces{}
	defer faces.Close()
	d := measurement(page, n, faces)
	return d.reference(n, name)
}

// SVGGeometry measures the untransformed path used by SVG geometry APIs.
func SVGGeometry(page Page, n *html.Node) paint.Shape {
	d := measurement(page, n, nil)
	return paint.Shape{Lines: svg.Geometry(n, d.view), Fill: true, EvenOdd: d.painted(n, nil, "fill-rule") == "evenodd", Reach: d.stroked(n, nil) / 2}
}

// SVGRegion tests the transformed contour against a rectangle in user units.
func SVGRegion(page Page, n *html.Node, shape paint.Shape, r [4]float64, enclose bool) bool {
	if len(shape.Lines) == 0 || page.Styles[n].Invisible || page.Styles[n].PointerOn == "none" {
		return false
	}
	d := measurement(page, n, nil)
	shape.Fill = d.painted(n, nil, "fill") != "none"
	if !shape.Fill && shape.Reach == 0 {
		return false
	}
	m := affine.Translate(0, 0)
	for c := n; c != d.root; c = c.Parent {
		part, _ := d.moves(c)
		m = part.Mul(m)
	}
	dx, dy := shape.Reach*math.Hypot(m[0], m[1]), shape.Reach*math.Hypot(m[3], m[4])
	if enclose {
		dx, dy = -dx, -dy
	}
	left, top, right, bottom := r[0]-dx, r[1]-dy, r[0]+r[2]+dx, r[1]+r[3]+dy
	for _, line := range shape.Lines {
		for i, p := range line {
			x, y := move(m, p)
			inside := x >= left && x <= right && y >= top && y <= bottom
			if inside != enclose {
				return inside
			}
			if enclose || i+1 == len(line) && !shape.Fill {
				continue
			}
			// Clip the segment against each axis, including edge contact.
			u, v := move(m, line[(i+1)%len(line)])
			lo, hi := 0., 1.
			for _, axis := range [2][4]float64{{x, u - x, left, right}, {y, v - y, top, bottom}} {
				a, b, l, h := axis[0], axis[1], axis[2], axis[3]
				if b == 0 {
					if a < l || a > h {
						hi = -1
					}
					continue
				}
				a1, a2 := (l-a)/b, (h-a)/b
				lo, hi = max(lo, min(a1, a2)), min(hi, max(a1, a2))
			}
			if lo <= hi {
				return true
			}
		}
	}
	if enclose {
		return true
	}
	inverse, ok := m.Inverse()
	return ok && shape.Contains(move(inverse, [2]float64{r[0], r[1]}))
}

// SVGMatrix composes SVG transforms from local coordinates to the SVG viewport.
func SVGMatrix(page Page, n *html.Node, w, h float64) affine.Matrix {
	faces := typography.Faces{}
	defer faces.Close()
	d := measurement(page, n, faces)
	m := affine.Translate(0, 0)
	for c := n; c != d.root; c = c.Parent {
		part, _ := d.moves(c)
		m = part.Mul(m)
	}
	if view, ok := svg.View(attribute(d.root, "viewBox"), attribute(d.root, "preserveAspectRatio"), w, h); ok {
		m = view.Mul(m)
	}
	return m
}

func measurement(page Page, n *html.Node, faces typography.Faces) drawing {
	root := n
	for up := n.Parent; up != nil && up.Namespace == "svg"; up = up.Parent {
		root = up
	}
	d := drawing{p: &painter{page: &page, e: &engine{faces: faces}, list: &paint.List{}}, root: root, bare: true, measuring: n}
	if view := strings.Fields(strings.ReplaceAll(attribute(root, "viewBox"), ",", " ")); len(view) == 4 {
		d.view[0], _ = plainLength(view[2])
		d.view[1], _ = plainLength(view[3])
	} else {
		d.view[0], _ = attributeLength(root, "width", 0)
		d.view[1], _ = attributeLength(root, "height", 0)
	}
	return d
}

func (d *drawing) boundsOf(n *html.Node) ([4]float64, bool) {
	var box outline
	if still := affine.Translate(0, 0); n == d.root {
		box = d.within(n, nil, still)
	} else if n.Data == "tspan" || n.Data == "textPath" {
		// A span shares positioning, whitespace and text anchors with its
		// siblings. Lay out the entire text before selecting the span.
		text := n.Parent
		for text != nil && text != d.root && text.Data != "text" {
			text = text.Parent
		}
		if text == nil || text.Data != "text" {
			return [4]float64{}, false
		}
		box = d.words(text, n, nil, still)
	} else {
		box = d.shape(n, nil, still)
	}
	if box.empty() {
		return [4]float64{}, false
	}
	return [4]float64{box.low[0], box.low[1], box.high[0] - box.low[0], box.high[1] - box.low[1]}, true
}

// within goes over what is in an element, and returns the box around it. What
// a use element shows is part of that element, as.
func (d *drawing) within(n, as *html.Node, m affine.Matrix) outline {
	all := nowhere()
	for k := range n.ChildNodes() {
		if k.Type != html.ElementNode || k.Namespace != "svg" || d.p.page.Styles[k].Display == styles.None {
			continue
		}
		switch k.Data {
		case "g", "a", "switch", "svg", "use", "text", "image", "foreignObject", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		default:
			continue // what others refer to, which isn't anywhere itself
		}
		if own, ok := d.moves(k); ok {
			all.join(d.shape(k, as, m.Mul(own)), own)
		}
	}
	return all
}

// moves is how an element is placed in what holds it.
func (d *drawing) moves(n *html.Node) (affine.Matrix, bool) {
	style := d.p.page.Styles[n]
	if style.Contents {
		return affine.Translate(0, 0), true
	}
	if ref := style.Route.Reference(d.p.page.URL); ref != "" {
		style.Route = svg.ResolveMotion(style.Route, d.byID(n, ref), d.view)
	}
	own := d.matrix(n, &style)
	if n.Data == "use" {
		x, _ := attributeLength(n, "x", d.view[0])
		y, _ := attributeLength(n, "y", d.view[1])
		own = own.Mul(affine.Translate(x, y))
	}
	return own, own[0]*own[4] != own[1]*own[3]
}

// matrix is the transform of an element, which can be around its own box.
func (d *drawing) matrix(n *html.Node, style *styles.Computed) affine.Matrix {
	return svg.PlacingOf(style).MatrixIn(attribute(n, "transform"), attribute(n, "transform-origin"), d.view, func(box string) ([4]float64, bool) { return d.reference(n, box) })
}

func (d *drawing) reference(n *html.Node, name string) ([4]float64, bool) {
	area := d.extent(n)[0]
	if name == "stroke-box" || name == "border-box" {
		area = d.extent(n)[1]
	}
	if area.empty() {
		return [4]float64{}, false
	}
	return [4]float64{area.low[0], area.low[1], area.high[0] - area.low[0], area.high[1] - area.low[1]}, true
}

// extent returns the boxes around an element in its own coordinates, without
// and with its lines.
func (d *drawing) extent(n *html.Node) [2]outline {
	if both, ok := d.extents[n]; ok {
		return both
	}
	if d.extents == nil {
		d.extents = map[*html.Node][2]outline{}
	}
	d.extents[n] = [2]outline{nowhere(), nowhere()} // for one that is inside itself
	in, p := *d, *d.p
	p.list = &paint.List{}
	in.p, in.bare = &p, true
	stroke := nowhere()
	in.trace = func(_ *html.Node, box outline, m affine.Matrix) { stroke.join(box, m) }
	fill := in.unclipped(n, nil, affine.Translate(0, 0))
	d.extents[n] = [2]outline{fill, stroke}
	return d.extents[n]
}

// shape records an element that m takes to the page, and what is in it, less
// what its clip-path hides, and returns the box around it.
func (d *drawing) shape(n, as *html.Node, m affine.Matrix) outline {
	start := len(d.p.list.Hits)
	box := d.unclipped(n, as, m)
	hits := d.p.list.Hits[start:]
	if len(hits) == 0 {
		return box
	}
	at := &affine.Matrix{}
	if *at = m; d.at.m != nil {
		*at = d.at.m.Mul(m)
	}
	for _, lines := range d.clips(n, box) {
		by := &cut{Outline: lines, m: at}
		for i := range hits {
			hits[i].Cuts = append(slices.Clip(hits[i].Cuts), by.shapes(hits[i].Bounds.Min)...)
		}
	}
	return box
}

// clipOf returns the clip-path of an element, from its styles or attributes.
func (d *drawing) clipOf(n *html.Node) *styles.Shape {
	if s := d.p.page.Styles[n].ClipPath; s != nil {
		return s
	}
	return styles.ClipAttribute(attribute(n, "clip-path"))
}

// clips returns each clip on an element, with its lines in the element's own
// coordinates. The box around the element is measured if it isn't given.
func (d *drawing) clips(n *html.Node, box outline) iter.Seq2[*styles.Shape, *paint.Outline] {
	return func(yield func(*styles.Shape, *paint.Outline) bool) {
		s := d.clipOf(n)
		if s == nil {
			return
		}
		for s := d.resolve(n, s, 0); s != nil; s = s.Within {
			if s.Ref != "" {
				continue
			}
			area, placed := box, s.Kind != "url" || s.Share
			if s.View {
				area = outline{high: d.view}
			} else if s.Kind != "url" && s.Box != "content-box" && s.Box != "padding-box" {
				area = d.extent(n)[1]
			} else if placed && box.empty() {
				area = d.extent(n)[0]
			}
			if area.empty() {
				if placed {
					continue
				}
				area = outline{}
			}
			own := *s
			own.Zoom = 0 // the matrix enlarges it
			lines := decoration.ShapeOutline(&own, area.high[0]-area.low[0], area.high[1]-area.low[1])
			if placed {
				for _, line := range lines.Lines {
					for i := range line {
						line[i][0] += area.low[0]
						line[i][1] += area.low[1]
					}
				}
			}
			if !yield(&own, lines) {
				return
			}
		}
	}
}

// stroked is the width of the line around a shape.
func (d *drawing) stroked(n, as *html.Node) float64 {
	if stroke := d.painted(n, as, "stroke"); stroke == "" || stroke == "none" {
		return 0
	}
	if v, ok := plainLength(d.p.page.Styles[n].SVGLine["stroke-width"]); ok {
		return v
	}
	if v, ok := attributeLength(n, "stroke-width", d.view[0]); ok {
		return v
	}
	if v, ok := plainLength(d.painted(n, as, "stroke-width")); ok {
		return v
	}
	return 1
}

// fixedStroke is whether the lines of a shape keep their width as it is scaled.
func (d *drawing) fixedStroke(n *html.Node) bool {
	if effect, ok := d.p.page.Styles[n].SVGLine["vector-effect"]; ok {
		return effect == "non-scaling-stroke"
	}
	return attribute(n, "vector-effect") == "non-scaling-stroke"
}

func (d *drawing) unclipped(n, as *html.Node, m affine.Matrix) outline {
	node, style := n, d.p.page.Styles[n]
	if as != nil {
		node = as
	}
	size := func(name string) float64 {
		if n.Data == "rect" {
			for side, l := range map[string]styles.Length{"width": style.Width, "height": style.Height} {
				if side == name && set(l) && !l.Auto {
					i := 0
					if side == "height" {
						i = 1
					}
					return max(0, l.Evaluate(d.view[i])) / style.Magnified()
				}
			}
		}
		whole := d.view[0]
		switch name {
		case "y", "cy", "ry", "y1", "y2", "height":
			whole = d.view[1]
		case "r":
			whole = math.Hypot(d.view[0], d.view[1]) / math.Sqrt2
		}
		v, _ := attributeLength(n, name, whole)
		return v
	}
	box := nowhere()
	var lines string
	start := len(d.p.list.Hits)
	if n.Data == "text" && d.p.e == nil {
		return box // with no fonts to measure it by
	}
	switch n.Data {
	case "g", "a", "switch":
		box = d.within(n, as, m)
	case "svg", "symbol":
		box = d.viewport(n, as, m, size)
	case "use":
		box = d.used(n, node, m)
	case "text":
		return d.words(n, n, as, m)
	case "foreignObject", "image":
		if w, h := size("width"), size("height"); w > 0 && h > 0 {
			box.add(size("x"), size("y"))
			box.add(size("x")+w, size("y")+h)
		}
		if n.Data == "foreignObject" {
			return box // it has a box on the page
		}
		if on := style.PointerOn; on == "all" || on != "none" && !style.Invisible {
			d.touch(node, [][][2]float64{box.corners()}, box, m, true, false, 0)
		}
	case "path":
		lines = attribute(n, "d")
	case "polygon", "polyline":
		lines = "M" + attribute(n, "points")
		if n.Data == "polygon" {
			lines += "z"
		}
	case "line":
		lines = fmt.Sprintf("M%f %fL%f %f", size("x1"), size("y1"), size("x2"), size("y2"))
	case "rect":
		if w, h := size("width"), size("height"); w > 0 && h > 0 {
			lines = fmt.Sprintf("M%f %fh%fv%fh%fz", size("x"), size("y"), w, h, -w)
		}
	case "circle", "ellipse":
		rx, ry := size("rx"), size("ry")
		if n.Data == "circle" {
			rx = size("r")
			ry = rx
		}
		if rx > 0 && ry > 0 {
			// Its traced lines stop just short of its edges.
			box.add(size("cx")-rx, size("cy")-ry)
			box.add(size("cx")+rx, size("cy")+ry)
			lines = fmt.Sprintf("M%f %fa%f %f 0 1 1 %f 0a%f %f 0 1 1 %f 0z", size("cx")-rx, size("cy"), rx, ry, 2*rx, rx, ry, -2*rx)
		}
	}
	if lines == "" {
		if d.trace != nil && as == nil {
			d.trace(n, box, m)
		}
		if style.PointerOn == "bounding-box" && !box.empty() && as == nil {
			// It is under what is in it.
			d.touch(n, [][][2]float64{box.corners()}, box, m, true, false, 0)
			if hits := d.p.list.Hits; len(hits) > start {
				last := hits[len(hits)-1]
				copy(hits[start+1:], hits[start:len(hits)-1])
				hits[start] = last
			}
		}
		return box
	}
	traced := pathdata.Trace(lines)
	for _, line := range traced {
		for _, p := range line {
			if len(line) > 1 {
				box.add(p[0], p[1])
			}
		}
	}
	if box.empty() {
		return box
	}
	wide := d.stroked(n, as)
	if d.trace != nil && as == nil {
		around, wide := box, wide
		if d.bare && d.fixedStroke(n) {
			wide = 0 // which has no width in these coordinates
		}
		for i := range 2 {
			around.low[i] -= wide / 2
			around.high[i] += wide / 2
		}
		d.trace(n, around, m)
	}
	filled := d.painted(n, as, "fill") != "none"
	fill, stroke := filled, wide > 0
	hidden := style.Invisible
	switch style.PointerOn {
	case "visiblefill":
		fill, stroke = true, false
	case "visiblestroke":
		fill, stroke = false, true
	case "visible":
		fill, stroke = true, true
	case "painted":
		hidden = false
	case "fill":
		fill, stroke, hidden = true, false, false
	case "stroke":
		fill, stroke, hidden = false, true, false
	case "all":
		fill, stroke, hidden = true, true, false
	case "bounding-box":
		traced, fill, stroke = [][][2]float64{box.corners()}, true, false
	}
	if !stroke {
		wide = 0
	}
	if !hidden && (fill || stroke) {
		d.touch(node, traced, box, m, fill, d.painted(n, as, "fill-rule") == "evenodd", wide)
	}
	return box
}

// painted is an inherited property of a shape, which it has from the use
// element that shows it if nothing nearer says.
func (d *drawing) painted(n, as *html.Node, name string) string {
	if v := d.inherited(n, name); v != "" || as == nil {
		return v
	}
	return d.inherited(as, name)
}

// viewport goes over a drawing in another.
func (d *drawing) viewport(n, as *html.Node, m affine.Matrix, size func(string) float64) outline {
	w, h := d.view[0], d.view[1]
	from := n
	if n.Data == "symbol" {
		from = as
	}
	if v, ok := attributeLength(from, "width", w); ok {
		w = v
	}
	if v, ok := attributeLength(from, "height", h); ok {
		h = v
	}
	view := affine.Translate(0, 0)
	if attribute(n, "viewBox") != "" {
		var ok bool
		if view, ok = svg.View(attribute(n, "viewBox"), attribute(n, "preserveAspectRatio"), math.Round(w), math.Round(h)); !ok {
			return nowhere()
		}
	}
	if n.Data == "svg" {
		view = affine.Translate(size("x"), size("y")).Mul(view)
	}
	outer := d.view
	d.view = [2]float64{w / view[0], h / view[4]}
	in := d.within(n, as, m.Mul(view))
	d.view = outer
	box := nowhere()
	box.join(in, view)
	return box
}

// used goes over what a use element shows, all as part of that element.
func (d *drawing) used(n, as *html.Node, m affine.Matrix) outline {
	const most = 1000
	box := nowhere()
	ref, ok := strings.CutPrefix(strings.TrimSpace(attribute(n, "href")), "#")
	to := d.byID(n, ref)
	if d.uses++; !ok || to == nil || d.uses > most || d.p.page.Styles[to].Display == styles.None || slices.Contains(d.using, to) {
		return box
	}
	for k := n; k != nil; k = k.Parent {
		if k == to {
			return box // it is inside what it refers to
		}
	}
	d.using = append(d.using, to)
	if own, ok := d.moves(to); ok {
		box.join(d.shape(to, as, m.Mul(own)), own)
	}
	d.using = d.using[:len(d.using)-1]
	return box
}

// words records the elements of a text element, by its letters.
func (d *drawing) words(n, target, as *html.Node, m affine.Matrix) outline {
	boxes := map[*html.Node]outline{}
	d.placed = func(l letters, _, _ float64, on affine.Matrix) {
		if on == (affine.Matrix{}) {
			return
		}
		style := d.p.page.Styles[l.node]
		up, down := d.p.e.faces.Line(style.Style)
		one := outline{[2]float64{0, -float64(up)}, [2]float64{l.width, float64(down)}}
		for k := l.node; k != nil; k = k.Parent {
			box, ok := boxes[k]
			if !ok {
				box = nowhere()
			}
			box.join(one, on)
			if boxes[k] = box; k == n {
				break
			}
		}
		if !style.Untouchable && !style.Invisible {
			node := l.node
			if as != nil {
				node = as
			}
			d.touch(node, [][][2]float64{one.corners()}, one, m.Mul(on), true, false, 0)
		}
	}
	d.text(n, affine.Translate(0, 0))
	d.placed = nil
	if d.trace != nil && as == nil {
		for k := range n.Descendants() {
			if box, ok := boxes[k]; ok {
				d.trace(k, box, m)
			}
		}
		if box, ok := boxes[n]; ok {
			d.trace(n, box, m)
		}
	}
	if box, ok := boxes[target]; ok {
		return box
	}
	return nowhere()
}

// touch records where the pointer is on a shape.
func (d *drawing) touch(n *html.Node, lines [][][2]float64, box outline, m affine.Matrix, fill, evenOdd bool, wide float64) {
	if d.bare || d.at.hidden || !d.p.page.Hits || d.p.page.Styles[n].Untouchable || box.empty() {
		return
	}
	if d.at.m != nil {
		m = d.at.m.Mul(m)
	}
	wide *= math.Sqrt(math.Abs(m[0]*m[4]-m[1]*m[3])) / 2
	on := nowhere()
	on.join(box, m)
	for i := range 2 {
		on.low[i] -= wide
		on.high[i] += wide
	}
	area := on.pixels()
	if d.at.clip != nil {
		area = area.Intersect(*d.at.clip)
	}
	if area.Empty() {
		return
	}
	shape := &paint.Shape{Fill: fill, EvenOdd: evenOdd, Reach: wide, Lines: make([][][2]float64, 0, len(lines))}
	for _, line := range lines {
		if len(line) < 2 {
			continue
		}
		moved := make([][2]float64, len(line))
		for i, p := range line {
			x, y := move(m, p)
			moved[i] = [2]float64{x - float64(area.Min.X), y - float64(area.Min.Y)}
		}
		shape.Lines = append(shape.Lines, moved)
	}
	d.p.list.Hits = append(d.p.list.Hits, paint.Hit{Node: n, Bounds: area, Shape: shape, Cuts: d.at.cuts.shapes(area.Min)})
}
