package svg

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/image/vector"
)

type maskShape struct {
	transform
	tag  string
	a    attrs
	fill color.RGBA
	clipping
}
type maskDef struct {
	clip, alpha, relative bool
	own                   transform // of a clipPath, around the units of what is in it
	shapes                []maskShape
	clipping
}

// clipping is a clip-path on something in a definition, or on a clipPath itself.
type clipping struct {
	outline *style.Shape
	ref     string
	by      *maskDef
}

func readClipping(a attrs, css ElementPaint) (c clipping) {
	if c.outline = css.Clip; c.outline == nil {
		c.outline = style.ClipAttribute(a["clip-path"])
	}
	if c.outline != nil && c.outline.Kind == "url" {
		c.ref, c.outline = "url(#"+c.outline.Ref+")", nil
	}
	return c
}

// Collect local shapes before painting so forward references work.
// No external resources are resolved.
func (local definitions) maskDefinitions(data []byte, elements []ElementPaint) map[string]*maskDef {
	defs := map[string]*maskDef{}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var def *maskDef
	var inherited string
	var stack []transform
	still := transform{scale: 1, scaleY: 1}
	view := vec{}
	all := elements
	budget, work := 150000, 32000000
	place := func(tr *transform, a attrs, tag string, placing Placing) bool {
		return tr.add(placing.matrix(maps.Clone(a), tag, pen{transform: still, view: view}, &budget, &work))
	}
	for i := 0; i < 10000; i++ {
		tok, err := dec.Token()
		if err == io.EOF {
			for _, def := range defs {
				if def == nil {
					continue
				}
				def.by = defs[def.ref].clipper()
				for i := range def.shapes {
					def.shapes[i].by = defs[def.shapes[i].ref].clipper()
				}
			}
			return defs
		}
		if err != nil {
			return nil
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if t.Name.Local == "mask" || t.Name.Local == "clipPath" {
				def = nil
			}
		case xml.StartElement:
			tag := t.Name.Local
			var css ElementPaint
			if len(elements) > 0 {
				css, elements = elements[0], elements[1:]
			}
			if i == 0 || tag == "svg" && view == (vec{}) {
				a := attributes(t)
				if v, ok := numbers(a["viewBox"], 4); ok && len(v) == 4 {
					view = vec{v[2], v[3]}
				} else {
					view = vec{length(a["width"], 0), length(a["height"], 0)}
				}
			}
			if def == nil && tag != "mask" && tag != "clipPath" {
				continue
			}
			a := attributes(t)
			local.apply(a)
			if len(stack) >= 32 {
				return nil
			}
			if tag == "mask" || tag == "clipPath" {
				stack = append(stack, still)
				if a["id"] == "" {
					continue
				}
				inherited = a["fill"]
				def = newMaskDef(tag, a, css.Line)
				if def.clip {
					def.clipping = readClipping(a, css)
					if !place(&def.own, a, tag, css.Placing) {
						def.shapes = nil // nothing is inside it
					}
				}
				if key := "url(#" + a["id"] + ")"; defs[key] == nil {
					defs[key] = def
				}
				continue
			}
			tr := still
			if len(stack) > 0 {
				tr = stack[len(stack)-1]
			}
			placed := place(&tr, a, tag, css.Placing)
			stack = append(stack, tr)
			if tag == "g" || !placed {
				continue
			}
			if def.clip && css.Hidden {
				continue
			}
			if a["fill"] == "" {
				a["fill"] = inherited
			}
			clip := readClipping(a, css)
			// Only a direct reference to a local shape is supported. Never
			// follow a chain of use elements or load another document.
			if tag == "use" {
				body := local.fragments[a["href"]]
				x, y := length(cmp.Or(a["x"], "0"), view[0]), length(cmp.Or(a["y"], "0"), view[1])
				if len(body.data) == 0 || math.IsNaN(x+y) {
					return nil
				}
				first, err := xml.NewDecoder(bytes.NewReader(body.data)).Token()
				from, ok := first.(xml.StartElement)
				if err != nil || !ok {
					continue
				}
				shape := attributes(from)
				local.apply(shape)
				if shape["fill"] == "" {
					shape["fill"] = a["fill"]
				}
				if shape["clip-rule"] == "" {
					shape["clip-rule"] = a["clip-rule"]
				}
				css = ElementPaint{}
				if body.index < len(all) {
					css = all[body.index]
				}
				tr = tr.compose(transform{x: x, y: y, scale: 1, scaleY: 1})
				if tag, a = from.Name.Local, shape; !place(&tr, a, tag, css.Placing) {
					continue
				}
			}
			if a["clip-rule"] == "" {
				a["clip-rule"] = css.Line["clip-rule"]
			}
			if !def.add(tag, a, tr) {
				return nil
			}
			def.shapes[len(def.shapes)-1].clipping = clip
		}
	}
	return nil
}

// clipper is a definition that can be used by clip-path.
func (d *maskDef) clipper() *maskDef {
	if d == nil || !d.clip {
		return nil
	}
	return d
}

// MaskPainter composites CSS images with local SVG sources in a box around a
// shape and its stroke, which is some way outside its fill.
type MaskPainter func(size image.Point, stroke int, local func(string) (*image.RGBA, bool)) *image.RGBA

type layer struct {
	backdrop   float64
	primitive  primitive
	blend      string
	combined   *image.RGBA
	at         vec // where that is
	parent     *image.RGBA
	box        transform
	gradient   *gradientImage
	luminance  bool
	opacity    uint8
	mask, clip *maskDef
	outline    *style.Shape // of a clip-path that gives a shape itself
	shadow     attrs        // of a drop shadow filter, with what it scales lengths by
	scale      float64

	pen          pen // that what it holds starts with
	css          *style.Mask
	painter      MaskPainter
	boxed        bool   // it needs the boxes
	fill, stroke extent // around all that it holds
}

// extent is the least and the most of some shapes along each axis.
type extent struct {
	low, high vec
	some      bool
}

func (e *extent) add(x, y float64) {
	if !e.some {
		*e = extent{vec{x, y}, vec{x, y}, true}
	}
	e.low, e.high = vec{min(e.low[0], x), min(e.low[1], y)}, vec{max(e.high[0], x), max(e.high[1], y)}
}

func (e extent) box() transform {
	return transform{x: e.low[0], y: e.low[1], scale: e.high[0] - e.low[0], scaleY: e.high[1] - e.low[1]}
}

func (t transform) hollow() bool { return !(t.scale > 1e-5 && t.scaleY > 1e-5) }

// measure adds a shape that a pen draws to the boxes of the layers it is in.
func (p pen) measure(layers []layer, path string, budget, work *int) {
	if !slices.ContainsFunc(layers, func(l layer) bool { return l.boxed }) {
		return
	}
	in, _ := p.box(path, budget, work)
	if !(in.scale >= 0 && in.scaleY >= 0) {
		return
	}
	by := 0.
	if p.stroke != "" && p.stroke != "none" && p.strokeWidth > 0 {
		by = p.strokeWidth / 2
	}
	for i := range layers {
		l := &layers[i]
		if !l.boxed {
			continue
		}
		for k := range 4 {
			x, y, far := in.x, in.y, vec{-by, -by}
			if k&1 != 0 {
				x, far[0] = x+in.scale, by
			}
			if k&2 != 0 {
				y, far[1] = y+in.scaleY, by
			}
			l.fill.add(l.pen.inverse(p.point(x, y)))
			l.stroke.add(l.pen.inverse(p.point(x+far[0], y+far[1])))
		}
	}
}

func (a attrs) layer(defs map[string]*maskDef) (layer, bool) {
	opacity := a.value("opacity", 1)
	if math.IsNaN(opacity) {
		return layer{}, false
	}
	l := layer{opacity: uint8(max(0, min(1, opacity))*255 + .5)}
	for _, key := range []string{"mask", "clip-path"} {
		ref := a[key]
		if ref == "" || ref == "none" {
			continue
		}
		if key == "clip-path" && !strings.HasPrefix(ref, "url(") {
			l.outline = style.ClipAttribute(ref)
			continue
		}
		d := defs[ref]
		if d == nil || d.clip != (key == "clip-path") {
			return layer{}, false
		}
		if d.clip {
			l.clip = d
		} else {
			l.mask = d
		}
	}
	return l, true
}

// prepare says what is to clip and mask a layer once all that it holds is drawn.
func (l *layer) prepare(mask *style.Mask, painter MaskPainter, clip *style.Shape, p pen) {
	l.pen, l.css, l.painter = p, mask, painter
	if clip != nil {
		l.outline = clip
	}
	if mask != nil && l.mask != nil && len(mask.Modes) > 0 && mask.Modes[0] != "match-source" {
		def := *l.mask
		def.alpha = !mask.Luminance(0)
		l.mask = &def
	}
	l.boxed = painter != nil || l.shade() != nil || l.outline != nil || l.mask != nil && l.mask.relative
	for c, n := l.clip, 0; c != nil && n < maxClips; c, n = c.by, n+1 {
		l.boxed = l.boxed || c.relative || c.outline != nil
	}
}

// shade is the gradient that is the only mask, if any.
func (l *layer) shade() *paint.Gradient {
	if l.css == nil || len(l.css.Images) != 1 {
		return nil
	}
	return l.css.Images[0].Gradient
}

// Resolve the mask against the target's local boxes before applying
// the target transform. A shared definition may serve different sized shapes.
func (l *layer) placeMask(defs map[string]*maskDef, budget, work *int) bool {
	if !l.boxed {
		return true
	}
	p, mask, painter, gradient := l.pen, l.css, l.painter, l.shade()
	box := l.fill.box()
	l.box = box
	if l.outline != nil {
		if l.outline.View {
			l.clipped(outlineDef(l.outline, transform{scale: p.view[0], scaleY: p.view[1]}))
		} else {
			if !l.fill.some {
				return false
			}
			area := l.stroke.box()
			if l.outline.Box == "content-box" || l.outline.Box == "padding-box" {
				area = box
			}
			l.clipped(outlineDef(l.outline, area))
		}
	}
	if painter == nil && gradient == nil && (l.mask == nil || !l.mask.relative) && (l.clip == nil || !l.clip.relative) {
		return true
	}
	if painter != nil {
		at, pad := l.stroke.box(), 0
		if mask.OnView() {
			at = transform{scale: p.view[0], scaleY: p.view[1]}
		} else if by := box.x - at.x; by > 0 {
			pad = int(math.Round(by))
		}
		l.at = vec{at.x, at.y}
		size := image.Pt(int(math.Ceil(at.scale)), int(math.Ceil(at.scaleY)))
		if at.hollow() || size.X <= 0 || size.Y <= 0 || size.X > maxFill/size.Y || len(mask.Images) > *work/(size.X*size.Y) {
			return false
		}
		*work -= size.X * size.Y * len(mask.Images)
		q := pen{transform: transform{x: -at.x, y: -at.y, scale: 1, scaleY: 1}, view: p.view}
		l.combined = painter(size, pad, func(ref string) (*image.RGBA, bool) {
			d := defs["url("+ref+")"]
			if d == nil || d.clip {
				return nil, false
			}
			return d.draw(image.Rectangle{Max: size}, q, box, new(vector.Rasterizer), budget, work), d.alpha
		})
		return l.combined != nil
	}
	if box.hollow() {
		return false
	}
	if gradient == nil {
		return true
	}
	w, h := box.scale, box.scaleY
	g := gradient.Resolve(w, h)
	v := &paintGradient{transform: transform{x: box.x, y: box.y, scale: 1, scaleY: 1}}
	switch g.Kind {
	case paint.Linear:
		length := math.Abs(g.X)*w + math.Abs(g.Y)*h
		if length == 0 {
			return false
		}
		v.x, v.y = (w-length*g.X)/2, (h-length*g.Y)/2
		v.dx, v.dy = g.X/length, g.Y/length
	case paint.Radial:
		v.transform.x += g.Centre[0].Of(w)
		v.transform.y += g.Centre[1].Of(h)
		v.scale, v.scaleY = g.Radii[0].Of(w), g.Radii[1].Of(h)
		v.radius = 1
	default:
		return true
	}
	for _, s := range g.Stops {
		v.stops = append(v.stops, stop{s.Position, s.Colour})
	}
	if len(v.stops) == 0 {
		return false
	}
	l.gradient = &gradientImage{paintGradient: v, pen: p, opacity: 1}
	l.luminance = mask.Luminance(0)
	return true
}

func coverage(c color.RGBA, luminance bool) int {
	if luminance {
		return (2126*int(c.R) + 7152*int(c.G) + 722*int(c.B) + 5000) / 10000
	}
	return int(c.A)
}

func attenuate(pixel []byte, alpha int) {
	for k := range 4 {
		pixel[k] = uint8((int(pixel[k])*alpha + 127) / 255)
	}
}

// Composite after painting all siblings, so overlapping shapes share opacity.
func (l layer) composite(src *image.RGBA, p pen, raster *vector.Rasterizer, budget, work *int) bool {
	b := src.Bounds()
	if l.primitive.tag != "" {
		if *work -= b.Dx() * b.Dy(); *work < 0 {
			return false
		}
		l.filterPrimitive(src)
	}
	if l.shadow != nil {
		if *work -= b.Dx() * b.Dy(); *work < 0 {
			return false
		}
		src = dropShadow(src, l.shadow, l.scale)
	}
	if l.gradient != nil || l.combined != nil {
		if *work -= b.Dx() * b.Dy(); *work < 0 {
			return false
		}
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				i := src.PixOffset(x, y)
				if src.Pix[i+3] != 0 {
					if l.combined != nil {
						u, v := p.inverse(float64(x)+.5, float64(y)+.5)
						c := l.combined.RGBAAt(int(math.Floor(u-l.at[0])), int(math.Floor(v-l.at[1])))
						attenuate(src.Pix[i:], int(c.A))
					} else {
						attenuate(src.Pix[i:], coverage(l.gradient.rgba(x, y), l.luminance))
					}
				}
			}
		}
	}
	for _, d := range []*maskDef{l.mask, l.clip} {
		if d == nil {
			continue
		}
		*work -= b.Dx() * b.Dy()
		if *work < 0 {
			return false
		}
		m := d.draw(b, p, l.box, raster, budget, work)
		if m == nil {
			return false
		}
		for j := 0; j < len(m.Pix); j += 4 {
			c := color.RGBA{m.Pix[j], m.Pix[j+1], m.Pix[j+2], m.Pix[j+3]}
			attenuate(src.Pix[j:], coverage(c, !d.clip && !d.alpha))
		}
	}
	if l.backdrop > 0 {
		l.blurBehind(work)
	}
	if l.blend != "" {
		if l.opacity != 255 {
			for i := 0; i < len(src.Pix); i += 4 {
				attenuate(src.Pix[i:], int(l.opacity))
			}
		}
		colour.BlendPixels(l.parent.Pix, src.Pix, l.blend)
		return true
	}
	draw.DrawMask(l.parent, b, src, image.Point{}, image.NewUniform(color.Alpha{A: l.opacity}), image.Point{}, draw.Over)
	return true
}

// clipped adds another clip to that of a layer.
func (l *layer) clipped(by *maskDef) {
	if l.clip != nil {
		by.by = l.clip
	}
	l.clip = by
}

// maxClips is how many clip paths deep one can be, which also ends any that
// lead back to themselves.
const maxClips = 8

func (d *maskDef) draw(b image.Rectangle, p pen, box transform, raster *vector.Rasterizer, budget, work *int) *image.RGBA {
	return d.drawIn(b, p, box, raster, budget, work, 0)
}

func (d *maskDef) drawIn(b image.Rectangle, p pen, box transform, raster *vector.Rasterizer, budget, work *int, depth int) *image.RGBA {
	m := image.NewRGBA(b)
	p.transform = p.compose(d.own)
	for _, s := range d.shapes {
		*work -= b.Dx() * b.Dy()
		if *work < 0 {
			return nil
		}
		// Map definition-local coordinates through the referencing element.
		q := p
		if d.relative {
			q.transform, q.view = p.compose(box), vec{1, 1}
		}
		q.transform = q.compose(s.transform)
		a := maps.Clone(s.a)
		a.resolve(q.view)
		path := a.shape(s.tag)
		if path == "" {
			continue
		}
		on, clip := m, s.clipping
		if clip.outline == nil && clip.by == nil || depth >= maxClips {
			clip = clipping{}
		} else if *work -= b.Dx() * b.Dy(); *work < 0 {
			return nil
		} else {
			on = image.NewRGBA(b)
		}
		if a["clip-rule"] == "evenodd" {
			parity := parityPath{rows: make([][]float32, b.Dy()*samples), work: work}
			if !q.path(&parity, path, budget) || *work < 0 {
				return nil
			}
			draw.DrawMask(on, b, image.NewUniform(s.fill), image.Point{}, parity.mask(b), image.Point{}, draw.Over)
		} else {
			raster.Reset(b.Dx(), b.Dy())
			if !q.path(raster, path, budget) {
				return nil
			}
			raster.Draw(on, b, image.NewUniform(s.fill), image.Point{})
		}
		if on == m {
			continue
		}
		fill, _ := q.box(path, budget, work)
		if !clip.cut(on, q, fill, raster, budget, work, depth) {
			return nil
		}
		draw.Draw(m, b, on, b.Min, draw.Over)
	}
	if depth < maxClips && !d.cut(m, p, box, raster, budget, work, depth) {
		return nil
	}
	return m
}

// cut leaves of a picture what is inside a clip-path.
func (c clipping) cut(on *image.RGBA, p pen, box transform, raster *vector.Rasterizer, budget, work *int, depth int) bool {
	by := []*maskDef{c.by}
	if c.outline != nil {
		area := box
		if c.outline.View {
			area = transform{scale: p.view[0], scaleY: p.view[1]}
		}
		by = append(by, outlineDef(c.outline, area))
	}
	for _, d := range by {
		if d == nil {
			continue
		}
		m := d.drawIn(on.Rect, p, box, raster, budget, work, depth+1)
		if m == nil {
			return false
		}
		for i := 0; i < len(m.Pix); i += 4 {
			if a := m.Pix[i+3]; a != 255 {
				attenuate(on.Pix[i:], int(a))
			}
		}
	}
	return true
}

// outlineDef makes a clip of a shape in a box.
func outlineDef(s *style.Shape, box transform) *maskDef {
	def := &maskDef{clip: true, own: transform{scale: 1, scaleY: 1}}
	d := s.Path
	out := s.Outline(box.scale, box.scaleY)
	if d == "" {
		var b strings.Builder
		for _, line := range out.Lines {
			for i, p := range line {
				command := "L"
				if i == 0 {
					command = "M"
				}
				fmt.Fprintf(&b, "%s%f %f", command, p[0], p[1])
			}
			b.WriteString("Z")
		}
		d = b.String()
	}
	if d != "" {
		rule := "nonzero"
		if out.EvenOdd {
			rule = "evenodd"
		}
		def.shapes = []maskShape{{transform: transform{x: box.x, y: box.y, scale: 1, scaleY: 1}, tag: "path", a: attrs{"d": d, "clip-rule": rule}, fill: color.RGBA{A: 255}}}
	}
	return def
}

func newMaskDef(tag string, a attrs, line map[string]string) *maskDef {
	units := "maskContentUnits"
	if tag == "clipPath" {
		units = "clipPathUnits"
	}
	def := &maskDef{own: transform{scale: 1, scaleY: 1}, relative: a[units] == "objectBoundingBox", clip: tag == "clipPath", alpha: a["mask-type"] == "alpha" || strings.Contains(strings.ReplaceAll(a["style"], " ", ""), "mask-type:alpha")}
	if mode := line["mask-type"]; mode != "" {
		def.alpha = mode == "alpha"
	}

	return def
}
func (def *maskDef) add(tag string, a attrs, tr transform) bool {
	fill := color.RGBA{A: 255}
	if !def.clip && a["fill"] != "" {
		if a["fill"] == "none" {
			return true
		}
		var ok bool
		fill, ok = colour.Parse(a["fill"])
		if !ok {
			return false
		}
	}
	if !def.clip {
		fill = Fade(fill, a.value("opacity", 1)*a.value("fill-opacity", 1))
	}
	def.shapes = append(def.shapes, maskShape{transform: tr, tag: tag, a: a, fill: fill})
	return true
}
