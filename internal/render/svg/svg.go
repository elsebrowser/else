// Package svg rasterises a small static subset of external SVG images.
// It never executes scripts or loads external references. A picture inside an
// SVG is drawn only if its address holds it.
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
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/image/vector"
)

type transform struct{ x, y, scale, scaleY, xy, yx float64 }

func (p transform) point(x, y float64) (float64, float64) {
	return p.x + p.scale*x + p.xy*y, p.y + p.yx*x + p.scaleY*y
}
func (p transform) det() float64 { return p.scale*p.scaleY - p.xy*p.yx }
func (p transform) magnitude() float64 {
	return max(math.Hypot(p.scale, p.yx), math.Hypot(p.xy, p.scaleY))
}
func (p transform) compose(q transform) transform {
	x, y := p.point(q.x, q.y)
	return transform{x: x, y: y, scale: p.scale*q.scale + p.xy*q.yx, xy: p.scale*q.xy + p.xy*q.scaleY, yx: p.yx*q.scale + p.scaleY*q.yx, scaleY: p.yx*q.xy + p.scaleY*q.scaleY}
}
func (p transform) inverse(x, y float64) (float64, float64) {
	x -= p.x
	y -= p.y
	d := p.det()
	return (x*p.scaleY - y*p.xy) / d, (y*p.scale - x*p.yx) / d
}

type pen struct {
	stroke, cap, join          string
	dashes, dashOffset         string
	strokeWidth, miter         float64
	fillOpacity, strokeOpacity float64
	evenOdd                    bool
	gradient                   *gradientDef
	pattern                    string
	view                       vec     // the size that percentages are of
	unit                       float64 // pixels to one of the page's, or 0 if it isn't known
	transform
	fill, current color.RGBA
	currentFill   bool
}

type attrs map[string]string

func (a attrs) value(key string, def float64) float64 {
	v, ok := a[key]
	if !ok {
		return def
	}
	x, unit, ok := value.Dimension(v)
	if !ok || unit != "" && unit != "px" || !(math.Abs(x) <= 1e6) {
		return math.NaN()
	}
	return x
}

// length reads a length, which can be a percentage of base.
func length(raw string, base float64) float64 {
	raw = strings.TrimSpace(raw)
	if x, unit, ok := value.Dimension(raw); ok {
		switch unit {
		case "", "px":
			return x
		case "%":
			return x * base / 100
		}
	}
	if l, ok := value.ParseLength(raw, 16, 16, 0); ok {
		return l.Evaluate(base)
	}
	return math.NaN()
}

func (v vec) diagonal() float64 { return math.Hypot(v[0], v[1]) / math.Sqrt2 }

// resolve replaces the lengths of a shape that have units.
func (a attrs) resolve(view vec) {
	for i, keys := range [][]string{{"x", "x1", "x2", "cx", "rx", "width"}, {"y", "y1", "y2", "cy", "ry", "height"}, {"r"}} {
		base := view.diagonal()
		if i < 2 {
			base = view[i]
		}
		for _, key := range keys {
			if raw := a[key]; raw != "" && strings.ContainsAny(raw, "%(ehimnt") {
				a[key] = strconv.FormatFloat(length(raw, base), 'g', -1, 64)
			}
		}
	}
}

// Scalable retains an SVG raster. A positive Ratio indicates a viewBox
// without intrinsic dimensions, so the raster size does not govern layout.
type Scalable struct {
	*image.RGBA
	Ratio     float64
	Fluid     [2]bool // no width or height of its own, nor a ratio
	Natural   Natural
	Preview   bool // initial raster is smaller than the intrinsic dimensions
	source    []byte
	selected  attrs     // viewport overrides from a named view
	shared    sync.Once // reads the masks and clip paths that it defines
	sharedIDs state.ByID
	redraw    func(*Scalable) *image.RGBA // of an inline SVG
	filled    atomic.Pointer[Scalable]
	room      runtime.Cleanup // gives back that of one drawn for a box
	region    image.Rectangle // portion of the drawing relative to the SVG viewport
	box       image.Point     // the size to show it at, if not its own
	as        Drawing         // how to draw that, if not the same
	inline    bool
	zoom      float64 // CSS zoom on the inline SVG viewport
	viewed    bool    // has a viewBox
	flat      bool    // shows its shapes only, without what needs layout
}

// Drawing is a way to draw a picture.
type Drawing struct {
	Dark   bool        // color scheme of the embedding element
	Pixels image.Point // of the raster
	// Exact is the size of its box before that is rounded, if it isn't whole,
	// and Scale the pixels to each unit of it.
	Exact [2]float64
	Scale float64
	// By moves it, less than a pixel to the right and down. If it moves, the
	// raster has a pixel more each way.
	By [2]float64
}

// Natural is the size and ratio that a drawing gives itself, or zeros.
type Natural struct {
	Width, Height, Ratio float64
	Empty                [2]bool // a width or height that it says is zero
}

// Fill returns the drawing for a box of a size that was not known before.
func (v *Scalable) Fill(size image.Point) *Scalable {
	if size.X <= 0 || size.Y <= 0 || size.X > 4096 || size.Y > 4096 || size.X*size.Y > maxFill || v.redraw == nil && len(v.source) == 0 {
		return v
	}
	b := v.Bounds().Size()
	if size == b || v.Fluid == [2]bool{} && v.Natural.Empty == [2]bool{} && (v.viewed || v.redraw == nil) && math.Abs(float64(size.X*b.Y-size.Y*b.X)) <= float64(max(size.X, size.Y, b.X, b.Y)) {
		return v // the same but for scale
	}
	return v.fill(size, image.Rectangle{})
}

// FillRegion rasterizes an SVG beyond its box without changing
// the coordinate system used for percentages and viewBox scaling.
func (v *Scalable) FillRegion(box image.Point, region image.Rectangle) *Scalable {
	if v.redraw == nil && len(v.source) == 0 || box.X <= 0 || box.Y <= 0 || region.Empty() || region.Dx() > 4096 || region.Dy() > 4096 || region.Dx()*region.Dy() > maxFill {
		return nil
	}
	if img := v.fill(box, region); img != v {
		return img
	}
	return nil
}

func (v *Scalable) fill(box image.Point, region image.Rectangle) *Scalable {
	size := box
	if !region.Empty() {
		size = region.Size()
	}
	img := v.filled.Load()
	if img == nil || img.box != box || img.region != region {
		// Without room, the drawing it has is scaled to the box.
		pixels := int64(size.X * size.Y)
		if filled.Add(pixels) > maxFilled {
			filled.Add(-pixels)
			return v
		}
		img = &Scalable{source: v.source, selected: v.selected, flat: v.flat, redraw: v.redraw, box: box, region: region}
		if !region.Empty() {
			img.redraw, img.source = nil, nil
		}
		if img.RGBA = v.draw(img, maxFill); img.RGBA == nil {
			filled.Add(-pixels)
			return v
		}
		// The page may still paint the last one, so its room is given back
		// when nothing holds it.
		img.room = runtime.AddCleanup(img, func(pixels int64) { filled.Add(-pixels) }, pixels)
		v.filled.Store(img)
	}
	return img
}

// Release gives back the room of what was drawn for a box, once the page has
// another drawing. Without it, one that moves runs out before it is collected.
func (v *Scalable) Release() {
	if img := v.filled.Swap(nil); img != nil {
		img.room.Stop()
		filled.Add(-int64(img.Rect.Dx() * img.Rect.Dy()))
	}
}

// Absolute root dimensions use 96 CSS pixels per inch.
func (a attrs) dimension(key string, fallback, em float64) float64 {
	raw, ok := a[key]
	if !ok {
		return fallback
	}
	for _, u := range []struct {
		suffix string
		scale  float64
	}{{"em", em}, {"mm", 96 / 25.4}, {"cm", 96 / 2.54}, {"in", 96}, {"pt", 96 / 72.}} {
		if v, ok := strings.CutSuffix(raw, u.suffix); ok {
			n, err := value.Number(v)
			if err != nil {
				return math.NaN()
			}
			return n * u.scale
		}
	}
	return a.value(key, fallback)
}

// Dimensions reads the size of an external drawing for script layout
// without allocating pixels or following any references.
func Dimensions(data []byte) (image.Point, float64, bool) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.Token()
		if err != nil {
			return image.Point{}, 0, false
		}
		root, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if root.Name.Local != "svg" || dec.Skip() != nil {
			return image.Point{}, 0, false
		}
		a := attributes(root)
		view, ok := value.ViewBoxNumbers(a["viewBox"])
		if !ok || len(view) != 0 && (len(view) != 4 || view[2] < .001 || view[3] < .001) {
			return image.Point{}, 0, false
		}
		for _, key := range []string{"width", "height"} {
			if strings.HasSuffix(a[key], "%") {
				delete(a, key)
			}
		}
		var v Scalable
		w, h := v.natural(a, view, 16)
		if !(w > 0 && h > 0 && w <= math.MaxInt32 && h <= math.MaxInt32) {
			return image.Point{}, 0, false
		}
		return image.Pt(int(math.Round(w)), int(math.Round(h))), v.Ratio, v.Ratio > 0 || v.Fluid != [2]bool{}
	}
}

func (a attrs) canvas(remaining *int, limit, target int, scalable *Scalable, em float64) (*image.RGBA, pen) {
	view, ok := value.ViewBoxNumbers(a["viewBox"])
	if !ok || len(view) != 0 && (len(view) != 4 || !(view[2] >= 0.001 && view[3] >= 0.001)) {
		return nil, pen{}
	}
	fixed := scalable == nil
	if fixed {
		scalable = &Scalable{}
	} else {
		for _, key := range []string{"width", "height"} {
			if strings.HasSuffix(a[key], "%") {
				delete(a, key) // of a size that isn't known
			}
		}
	}
	w, h := scalable.natural(a, view, em)
	if z := scalable.zoom; z > 0 {
		w, h = w*z, h*z
		scalable.Natural.Width *= z
		scalable.Natural.Height *= z
	}
	if fixed && scalable.Natural.Empty != [2]bool{} {
		return nil, pen{}
	}
	placed, as := a["preserveAspectRatio"], scalable.as
	box := vec{float64(scalable.box.X), float64(scalable.box.Y)}
	if as.Exact != [2]float64{} {
		box = as.Exact
	}
	if len(view) == 0 {
		if own := scalable.Natural; scalable.inline || own.Width <= 0 || own.Height <= 0 {
			// A larger box shows more. An image with a size of its own is
			// stretched instead.
			if box != (vec{}) {
				w, h = box[0], box[1]
			}
		}
		view, placed = []float64{0, 0, w, h}, "none"
		if z := scalable.zoom; z > 0 {
			view[2] /= z
			view[3] /= z
		}
	} else if fixed && a["width"] == "" && a["height"] == "" {
		w, h = view[2], view[3]
	}
	if box != (vec{}) {
		w, h = box[0], box[1]
	}
	// Keep the intrinsic size of an oversized external image for layout.
	// Start with a bounded preview, as for a viewBox-only image. Fill
	// can rasterize it again at its displayed size.
	if !fixed && !scalable.inline && scalable.box == (image.Point{}) && (w > 4096 || h > 4096) && scalable.Natural.Width > 0 && scalable.Natural.Height > 0 {
		scalable.Preview = true
		scale := min(300/w, 150/h)
		w, h = max(1, w*scale), max(1, h*scale)
	}
	// A single intrinsic dimension and an extreme viewBox can give
	// the preview a subpixel side. Keep the natural ratio for sizing.
	if !fixed && box == (vec{}) && scalable.viewed && w > 0 && h > 0 {
		w, h = max(1, w), max(1, h)
	}
	// For a region only its raster must fit the pixel limits.
	cropped := !scalable.region.Empty()
	if !(view[2] >= 0.001 && view[3] >= 0.001 && w >= 1 && h >= 1 && (cropped || w <= 4096 && h <= 4096)) {
		return nil, pen{}
	}
	t := fit(view, placed, w, h)
	across, down := 1., 1.
	if as.Exact != [2]float64{} {
		across, down = as.Scale, as.Scale
	} else if as.Pixels != (image.Point{}) {
		across, down = float64(as.Pixels.X)/w, float64(as.Pixels.Y)/h
	} else if target > 0 {
		across = float64(target) / w
		down = across
	}
	w, h = w*across, h*down
	if !cropped && (w > 4096 || h > 4096) {
		return nil, pen{}
	}
	// The product can be a little more than the size that was asked for.
	width, height := int(math.Ceil(w-1e-6)), int(math.Ceil(h-1e-6))
	if as.Exact != [2]float64{} {
		width, height = as.Pixels.X, as.Pixels.Y
	}
	if as.By != [2]float64{} {
		width, height = width+1, height+1
	}
	if r := scalable.region; !r.Empty() {
		width, height = r.Dx(), r.Dy()
		t.x -= float64(r.Min.X)
		t.y -= float64(r.Min.Y)
	}
	if width*height > min(*remaining, limit) {
		return nil, pen{}
	}
	*remaining -= width * height
	t.x, t.scale, t.y, t.scaleY = t.x*across, t.scale*across, t.y*down, t.scaleY*down
	t.x, t.y = t.x+as.By[0], t.y+as.By[1]
	return image.NewRGBA(image.Rect(0, 0, width, height)), pen{transform: t, fill: color.RGBA{A: 255}, view: vec{view[2], view[3]}, unit: across * max(1e-6, cmp.Or(scalable.zoom, 1))}
}

// natural notes the size and ratio that a drawing gives itself, and returns
// the size of its picture.
func (v *Scalable) natural(a attrs, view []float64, em float64) (w, h float64) {
	own := Natural{Width: a.dimension("width", 0, em), Height: a.dimension("height", 0, em)}
	if own.Width > 0 && own.Height > 0 {
		own.Ratio = own.Width / own.Height
	} else if len(view) == 4 {
		own.Ratio = view[2] / view[3]
	}
	if !v.inline {
		own.Empty = [2]bool{a["width"] != "" && own.Width == 0, a["height"] != "" && own.Height == 0}
	}
	v.Natural, v.viewed = own, len(view) == 4
	w, h = own.Width, own.Height
	switch {
	case own.Empty != [2]bool{}:
		// It is drawn at some size, in case the page gives it a box.
		if w, h = 300, 150; own.Ratio > 0 {
			w, h = max(1, min(300, 150*own.Ratio)), max(1, min(150, 300/own.Ratio))
		}
	case len(view) == 0:
		v.Fluid = [2]bool{a["width"] == "", a["height"] == ""}
		if a["width"] == "" {
			w = 300
		}
		if a["height"] == "" {
			h = 150
		}
	case a["width"] == "" && a["height"] == "":
		// Fit a reusable raster into the default 300 by 150 object size.
		// The viewBox may be tiny or very large in author coordinates.
		v.Ratio = own.Ratio
		w = max(1, min(300, 150*own.Ratio))
		h = max(1, min(150, 300/own.Ratio))
	case a["width"] == "":
		w = h * own.Ratio
	case a["height"] == "":
		h = w / own.Ratio
	}
	return w, h
}

// apply adds a transform attribute, unless that can't be drawn.
func (p *transform) apply(a attrs) bool {
	if a["transform"] == "" {
		return true
	}
	m, ok := Matrix(a["transform"])
	return ok && p.add(m)
}

// add puts a transform inside of this one, unless that can't be drawn.
func (p *transform) add(m affine.Matrix) bool {
	*p = p.compose(transform{scale: m[0], xy: m[1], x: m[2], yx: m[3], scaleY: m[4], y: m[5]})
	return math.Abs(p.det()) >= 1e-16 && p.magnitude() <= 1e8
}

func (a attrs) clipRect(p *pen, b image.Rectangle) {
	for i, keys := range [][2]string{{"x", "width"}, {"y", "height"}} {
		start, _ := value.Number(a[keys[0]])
		size, _ := value.Number(a[keys[1]])
		origin, scale, end := p.x, p.scale, b.Max.X
		if i == 1 {
			origin, scale, end = p.y, p.scaleY, b.Max.Y
		}
		lo := max(0, origin+scale*start)
		hi := min(float64(end), origin+scale*(start+size))
		a[keys[0]] = strconv.FormatFloat(lo, 'g', -1, 64)
		a[keys[1]] = strconv.FormatFloat(max(0, hi-lo), 'g', -1, 64)
	}
	p.transform = transform{scale: 1, scaleY: 1}
}

func (a attrs) shape(tag string) string {
	switch tag {
	case "path":
		return a["d"]
	case "line":
		return fmt.Sprintf("M%g %gL%g %g", a.value("x1", 0), a.value("y1", 0), a.value("x2", 0), a.value("y2", 0))
	case "polygon":
		return "M" + a["points"] + "Z"
	case "polyline":
		return "M" + a["points"]
	case "rect":
		w, h := a.value("width", 0), a.value("height", 0)
		if w <= 0 || h <= 0 {
			return ""
		}
		x, y := a.value("x", 0), a.value("y", 0)
		rx := a.value("rx", a.value("ry", 0))
		ry := a.value("ry", rx)
		if rx, ry = min(rx, w/2), min(ry, h/2); !(rx > 0 && ry > 0) {
			return fmt.Sprintf("M%g %gh%gv%gh%gz", x, y, w, h, -w)
		}
		arc := fmt.Sprintf("A%g %g 0 0 1 ", rx, ry)
		return fmt.Sprintf("M%g %gH%g%s%g %gV%g%s%g %gH%g%s%g %gV%g%s%g %gZ", x+rx, y, x+w-rx, arc, x+w, y+ry, y+h-ry, arc, x+w-rx, y+h, x+rx, arc, x, y+h-ry, y+ry, arc, x+rx, y)
	case "circle", "ellipse":
		x, y := a.value("cx", 0), a.value("cy", 0)
		rx, ry := a.value("rx", a.value("r", 0)), a.value("ry", a.value("r", 0))
		return ellipsePath(x, y, rx, ry)
	}
	return ""
}

func Decode(data []byte, remaining *int, limit int) image.Image {
	return DecodeWidth(data, remaining, limit, 0)
}

// DecodeImage preserves dimensionless SVG sizing for external images.
func DecodeImage(data []byte, remaining *int, limit int) image.Image {
	return DecodeView(data, remaining, limit, "", false)
}

// DecodeView uses the viewport of a named SVG view for a fragment URL. One that
// is flat, as for a picture inside another, shows its shapes without its text,
// and doesn't show at all if it has HTML in it.
func DecodeView(data []byte, remaining *int, limit int, fragment string, flat bool) image.Image {
	scalable := Scalable{flat: flat}
	if fragment != "" && len(data) <= content.MaxSVGBytes {
		d := xml.NewDecoder(bytes.NewReader(data))
		for {
			token, err := d.Token()
			if err != nil {
				break
			}
			el, ok := token.(xml.StartElement)
			if !ok || el.Name.Local != "view" {
				continue
			}
			view := attrs{}
			for _, attr := range el.Attr {
				switch attr.Name.Local {
				case "id", "viewBox", "preserveAspectRatio":
					view[attr.Name.Local] = attr.Value
				}
			}
			if view["id"] == fragment {
				delete(view, "id")
				scalable.selected = view
				break
			}
		}
	}
	img := decode(data, remaining, limit, 0, &scalable, nil, nil)
	if img == nil {
		return nil
	}
	// The page draws it again at the size that it shows.
	scalable.source = bytes.Clone(data)
	scalable.RGBA = img
	return &scalable
}

// AtSize draws what the picture shows with a number of pixels.
func (v *Scalable) AtSize(size image.Point) *image.RGBA { return v.Draw(Drawing{Pixels: size}) }

// Draw draws what the picture shows in another way.
func (v *Scalable) Draw(as Drawing) *image.RGBA {
	size := as.Pixels
	if v.redraw == nil && len(v.source) == 0 || size.X <= 0 || size.Y <= 0 || size.X > 4096 || size.Y > 4096 {
		return nil
	}
	return v.draw(&Scalable{box: v.box, as: as}, (size.X+1)*(size.Y+1))
}

// draw draws the picture as another says to, with at most a number of pixels.
func (v *Scalable) draw(as *Scalable, budget int) *image.RGBA {
	if v.redraw != nil {
		return v.redraw(as)
	}
	as.selected, as.flat = v.selected, v.flat
	return decode(v.source, &budget, budget, 0, as, nil, nil)
}

func DecodeWidth(data []byte, remaining *int, limit, target int) image.Image {
	img := decode(data, remaining, limit, target, nil, nil, nil)
	if img == nil {
		return nil
	}
	return img
}

// DecodeInline uses the computed CSS colour for currentColor and samples
// at the displayed width when a definite size is available.
func DecodeInline(data []byte, remaining *int, limit int, c style.Computed) image.Image {
	return DecodeStyled(data, remaining, limit, c, nil)
}

// ElementPaint carries host CSS overrides for one inline SVG element.
type ElementPaint struct {
	Shadow        *paint.Shadow
	BackdropBlur  float64
	Fade          float64
	Blend         string
	Isolate       bool
	PaintMask     MaskPainter
	Clip          *style.Shape
	Width, Height string
	Mask          *style.Mask
	Fill, Stroke  string
	Colour        *color.RGBA       // what currentColor is, if not as around it
	Line          map[string]string // other properties, such as stroke-width
	Hidden        bool
	Picture       image.Image // of an image element, once it has loaded
	Placing
	Unboxed bool // display: contents
}

// DecodeStyled applies host CSS in document order.
func DecodeStyled(data []byte, remaining *int, limit int, c style.Computed, elements []ElementPaint) image.Image {
	target := 0
	if c.Width.Set && !c.Width.Percent && !c.Width.Auto {
		target = min(4096, c.Width.Pixels(0))
	}
	zoom := c.Zoom
	scalable := &Scalable{zoom: zoom}
	img := decode(data, remaining, limit, target, scalable, &c.Inherited, elements)
	if img == nil {
		// It takes up its space even so.
		w, h := 300., 150.
		if r := scalable.Ratio; r > 0 {
			w, h = min(w, h*r), min(h, w/r)
		}
		return content.NewBlank(image.Pt(max(1, int(w)), max(1, int(h))))
	}
	inherited := c.Inherited
	scalable.RGBA = img
	scalable.redraw = func(as *Scalable) *image.RGBA {
		budget := maxFill
		as.inline, as.zoom = true, zoom
		return decode(data, &budget, budget, 0, as, &inherited, elements)
	}
	return scalable
}

// maxFill is the most pixels to draw for a box of its own size.
const maxFill = 4_000_000

// filled counts the pixels of every drawing held that was drawn again for
// its box. A page's budget for pictures is spent when a drawing is first
// read, at its own size, and a page can then stretch any number of small
// ones. maxFilled is half of that budget.
var filled atomic.Int64

const maxFilled = 24_000_000

func decode(data []byte, remaining *int, limit, target int, scalable *Scalable, inline *style.Inherited, elements []ElementPaint) (out *image.RGBA) {
	// An SVG in a page shows what can be drawn. Other SVGs are all or nothing.
	lenient := inline != nil
	var root *image.RGBA
	defer func() {
		if lenient && out == nil {
			out = root
		}
	}()
	current, em := color.RGBA{A: 255}, 16.0
	if inline != nil {
		current, em = inline.Colour, inline.Size
	}
	var defsDepth int
	var filter string
	primitives := map[string]primitive{}
	var prim primitive
	var chain shadowChain
	shadows := map[string]attrs{}
	if len(data) > content.MaxSVGBytes {
		return nil
	}
	// One with text or HTML in it is laid out as a page.
	whole := Page != nil && !lenient && scalable != nil && !scalable.flat && written(data)
	var local definitions
	if !whole && (bytes.Contains(data, []byte("<style")) || bytes.Contains(data, []byte("<use")) || bytes.Contains(data, []byte("<linearGradient")) || bytes.Contains(data, []byte("<radialGradient")) || bytes.Contains(data, []byte("<pattern"))) {
		var ok bool
		local, ok = readDefinitions(data, inline, scalable != nil && scalable.as.Dark)
		if !ok && !lenient {
			return nil
		}
	}
	defs := map[string]*maskDef{}
	if bytes.Contains(data, []byte("<mask")) || bytes.Contains(data, []byte("<clipPath")) {
		defs = local.maskDefinitions(data, elements)
	}
	var layers [32]layer
	layerPixels := 0
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var parentDecoder *xml.Decoder
	replayBytes := content.MaxSVGBytes
	pending, replayed := elements, []ElementPaint(nil)
	var dst *image.RGBA
	var doctype bool
	var stack []pen
	var raster vector.Rasterizer
	var line outline
	budget, work := 150000, 32000000
	used := false // The next element is the one that a use element shows.
	var usedSize vec
	tiles := map[string]*patternImage{}
	for tokens := 0; tokens < 10000; tokens++ {
		token, err := decoder.Token()
		if err == io.EOF && parentDecoder != nil {
			decoder, parentDecoder = parentDecoder, nil
			continue
		}
		if err == io.EOF && dst != nil && len(stack) == 0 {
			return dst
		}
		if err != nil {
			return nil
		}
		switch t := token.(type) {
		case xml.Directive:
			// Ignore an SVG document type before the root. Never process an
			// internal subset or load the external identifier.
			fields := bytes.Fields(t)
			if doctype || dst != nil || len(fields) < 2 || string(fields[0]) != "DOCTYPE" || string(fields[1]) != "svg" || bytes.ContainsAny(t, "[]<>") {
				return nil
			}
			doctype = true
		case xml.EndElement:
			if len(stack) == defsDepth {
				defsDepth = 0
			}
			if t.Name.Local == "filter" {
				if filter != "" && prim.valid() {
					primitives["url(#"+filter+")"] = prim
				}
				if filter != "" && chain.complete() {
					shadows["url(#"+filter+")"] = chain.paint
				}
				filter = ""
			}
			idx := len(stack) - 1
			if l := layers[idx]; l.parent != nil {
				shown := l.placeMask(defs, &budget, &work)
				if budget < 0 || work < 0 {
					return nil
				}
				if shown && !l.composite(dst, l.pen, &raster, &budget, &work) {
					return nil
				}
				layerPixels -= dst.Bounds().Dx() * dst.Bounds().Dy()
				dst = l.parent
				layers[idx] = layer{}
			}
			stack = stack[:idx]
		case xml.StartElement:
			if len(stack) >= 32 {
				return nil
			}
			a := attributes(t)
			tag := t.Name.Local
			var p pen
			if len(stack) == 0 {
				if tag != "svg" || dst != nil {
					return nil
				}
				// Without a viewBox, expanding an inline SVG viewport does
				// not scale the user coordinate system.
				if inline != nil && a["viewBox"] == "" {
					target = 0
				}
				if scalable != nil {
					for key, val := range scalable.selected {
						a[key] = val
					}
				}
				dst, p = a.canvas(remaining, limit, target, scalable, em)
				root = dst
				p.current = current
				p.strokeWidth, p.miter, p.fillOpacity, p.strokeOpacity = 1, 4, 1, 1
				if dst == nil {
					return nil
				}
			} else {
				p = stack[len(stack)-1]
			}
			opacity := a["opacity"]
			local.applyPaint(a, len(stack) == 0 && inline == nil)
			if len(stack) == 0 && inline != nil {
				a["opacity"] = opacity // its box fades by what CSS says
			}
			if len(stack) == 0 && inline == nil {
				for _, d := range parser.Declarations(a["style"]) {
					if col, ok := colour.Parse(d.Value); ok && (d.Name == "background" || d.Name == "background-color") {
						draw.Draw(dst, dst.Bounds(), image.NewUniform(col), image.Point{}, draw.Src)
					}
				}
			}
			if whole {
				view, _ := value.ViewBoxNumbers(a["viewBox"])
				if len(view) != 4 {
					view = []float64{0, 0, p.view[0], p.view[1]}
				}
				x, y := p.x+view[0]*p.scale, p.y+view[1]*p.scaleY
				if Page(dst, data, view, [4]float64{x, y, view[2] * p.scale, view[3] * p.scaleY}, scalable.as.Dark) {
					return dst
				}
				scalable.flat = true
				*remaining += dst.Rect.Dx() * dst.Rect.Dy()
				return decode(data, remaining, limit, target, scalable, inline, elements)
			}
			var blend string
			var backdrop float64
			var cssShadow *paint.Shadow
			var isolate bool
			var placing Placing
			var mask *style.Mask
			var painter MaskPainter
			var clip *style.Shape
			var shown image.Image
			queue := &pending
			if parentDecoder != nil {
				queue = &replayed
			}
			if len(*queue) > 0 {
				e := (*queue)[0]
				*queue = (*queue)[1:]
				if len(stack) > 0 && !e.Unboxed {
					blend, isolate = e.Blend, e.Isolate
					cssShadow = e.Shadow
					backdrop = e.BackdropBlur
					if e.Fade > 0 {
						a["opacity"] = strconv.FormatFloat(1-e.Fade, 'g', -1, 64)
					}
				}
				if e.Fill != "" {
					a["fill"] = e.Fill
				}
				if e.Colour != nil && len(stack) > 0 {
					p.current = *e.Colour
				}
				if e.Stroke != "" {
					a["stroke"] = e.Stroke
				}
				for key, v := range e.Line {
					a[key] = v
				}
				if e.Width != "" {
					a["width"] = e.Width
				}
				if e.Height != "" {
					a["height"] = e.Height
				}
				if !e.Unboxed && len(stack) > 0 && e.Mask != nil {
					mask = e.Mask
					painter = e.PaintMask
					delete(a, "mask")
					if len(mask.Images) == 1 && strings.HasPrefix(mask.Images[0].Src, "#") {
						a["mask"] = "url(" + mask.Images[0].Src + ")"
					}
				}
				if clip = e.Clip; clip != nil {
					delete(a, "clip-path")
					if clip.Kind == "url" {
						a["clip-path"], clip = "url(#"+clip.Ref+")", nil
					}
				}
				if e.Unboxed {
					clip = nil
					for _, key := range []string{"opacity", "mask", "clip-path", "filter", "transform", "x", "y"} {
						delete(a, key)
					}
				}
				if e.Hidden {
					a["opacity"] = "0"
				}
				placing, shown = e.Placing, e.Picture
			}
			if inline != nil {
				for _, key := range paintProperties {
					if raw, ok := a[key]; ok && strings.Contains(raw, "var(") {
						a[key] = inline.ExpandVariables(raw)
					}
				}
			}
			switch tag {
			case "animate", "animateTransform", "animateMotion", "set":
				// What is animated stays as it starts. The fill of these is not a colour.
				stack = append(stack, p)
				continue
			}
			if v, ok := a["stroke"]; ok {
				p.stroke = v
			}
			for key, v := range map[string]*string{"stroke-linecap": &p.cap, "stroke-linejoin": &p.join, "stroke-dasharray": &p.dashes, "stroke-dashoffset": &p.dashOffset} {
				if raw, ok := a[key]; ok {
					*v = raw
				}
			}
			for key, v := range map[string]*float64{"stroke-width": &p.strokeWidth, "stroke-miterlimit": &p.miter, "fill-opacity": &p.fillOpacity, "stroke-opacity": &p.strokeOpacity} {
				base := 1.
				if key == "stroke-width" {
					base = p.view.diagonal()
				}
				if raw, ok := a[key]; ok {
					if x := length(raw, base); !lenient || !math.IsNaN(x) {
						*v = x
					}
				}
			}
			switch a["fill-rule"] {
			case "evenodd":
				p.evenOdd = true
			case "nonzero":
				p.evenOdd = false
			}
			if col, ok := colour.Parse(a["color"]); ok {
				p.current = col
			}
			if fill, ok := a["fill"]; ok {
				gradient, plain := local.gradient(fill), color.RGBA{}
				if gradient != nil && len(gradient.stops) == 0 {
					gradient, fill = nil, "none" // as one without stops paints
				}
				current, pattern := strings.EqualFold(fill, "currentColor"), strings.HasPrefix(fill, "url(") && gradient == nil
				valid := true
				if gradient == nil && fill != "none" && !current && (!pattern || !lenient) {
					if plain, valid = colour.Parse(fill); pattern {
						valid = local.fragments[strings.Trim(fill[4:], `)"' `)].data != nil
					}
				}
				if !valid && !lenient {
					return nil
				}
				if valid {
					p.gradient, p.fill, p.currentFill, p.pattern = gradient, plain, current, ""
					if pattern {
						p.pattern = fill
					}
				}
			}
			if p.currentFill {
				p.fill = p.current
			}
			if tag == "text" {
				// The page paints the text of an inline drawing, in its own
				// fonts, and a picture with text is laid out as a page. One that
				// can't be is shown without it.
				stack = append(stack, p)
				if defsDepth == 0 {
					defsDepth = len(stack)
				}
				continue
			}
			if len(stack) == 0 && inline != nil {
				placing = Placing{} // the page places the whole drawing
			}
			placed := p.transform.add(placing.matrix(a, tag, p, &budget, &work))
			if !placed && !lenient {
				return nil
			}
			stack = append(stack, p)
			if !placed && defsDepth == 0 {
				defsDepth = len(stack)
			}
			if (tag == "view" || tag == "defs" || tag == "mask" || tag == "clipPath" || tag == "linearGradient" || tag == "radialGradient" || tag == "filter" || tag == "pattern" || tag == "symbol" && !used) && defsDepth == 0 {
				defsDepth = len(stack)
			}
			if defsDepth != 0 {
				if tag == "filter" {
					filter = a["id"]
					chain = shadowChain{}
					prim = primitive{relative: a["primitiveUnits"] == "objectBoundingBox"}
				} else if filter != "" {
					chain.add(tag, a)
					prim.add(tag, a)
				}
				if tag == "feDropShadow" && filter != "" {
					shadows["url(#"+filter+")"] = a
				}
				continue
			}
			shadow := shadows[a["filter"]]
			primitive, filtered := primitives[a["filter"]]
			if cssShadow != nil {
				shadow = attrs{
					"flood-color": colour.LegacyText(color.NRGBAModel.Convert(cssShadow.Colour).(color.NRGBA)),
					"dx":          strconv.Itoa(cssShadow.Offset.X), "dy": strconv.Itoa(cssShadow.Offset.Y),
					"stdDeviation": strconv.FormatFloat(cssShadow.Blur, 'g', -1, 64),
				}
			}
			a.resolve(p.view)
			if blend != "" || isolate || mask != nil || clip != nil || a["opacity"] != "" || a["mask"] != "" || a["clip-path"] != "" || shadow != nil || filtered || backdrop > 0 {
				if lenient {
					for _, key := range []string{"mask", "clip-path"} {
						if key == "clip-path" && !strings.HasPrefix(a[key], "url(") {
							continue
						}
						if _, known := defs[a[key]]; !known && defs != nil {
							delete(a, key)
						}
					}
				}
				effect, ok := a.layer(defs)
				if !ok && !lenient {
					return nil
				}
				if !ok {
					defsDepth = len(stack)
					continue
				}
				if effect.opacity == 0 && lenient {
					// Nothing in it shows, and some pages hide many large groups.
					defsDepth = len(stack)
					continue
				}
				effect.prepare(mask, painter, clip, p)
				if backdrop > 0 {
					effect.boxed = true
					effect.backdrop = backdrop * p.magnitude()
				}
				if filtered {
					effect.boxed = true
					effect.primitive = primitive
				}
				effect.shadow, effect.scale = shadow, p.magnitude()
				effect.blend = blend
				if blend != "" || isolate || effect.opacity != 255 || effect.mask != nil || effect.boxed || effect.clip != nil || shadow != nil {
					pixels := dst.Bounds().Dx() * dst.Bounds().Dy()
					layerPixels += pixels
					work -= pixels
					if layerPixels > 8_000_000 || work < 0 {
						return nil
					}
					effect.parent = dst
					layers[len(stack)-1] = effect
					dst = image.NewRGBA(dst.Bounds())
				}
			}
			first := used
			used = false
			switch tag {
			case "use":
				// Replay one local element under the current pen. The
				// outer token, raster and path budgets cover all instances.
				// One from elsewhere has its whole address as its id.
				body, ok := local.fragments[a["href"]]
				if !ok {
					body = local.fragments["#"+a["href"]]
				}
				replayBytes -= len(body.data)
				x, y := a.value("x", 0), a.value("y", 0)
				if parentDecoder != nil || replayBytes < 0 || len(body.data) == 0 || math.IsNaN(x+y) {
					if !lenient {
						return nil
					}
					defsDepth = len(stack)
					continue
				}
				top := &stack[len(stack)-1]
				top.transform = p.compose(transform{x: x, y: y, scale: 1, scaleY: 1})
				used, usedSize = true, vec{a.value("width", p.view[0]), a.value("height", p.view[1])}
				parentDecoder, decoder = decoder, xml.NewDecoder(bytes.NewReader(body.data))
				replayed = elements[min(body.index, len(elements)):]
				continue
			case "symbol", "svg":
				if len(stack) == 1 {
					continue
				}
				size := vec{a.value("width", p.view[0]), a.value("height", p.view[1])}
				if first {
					size = usedSize
				}
				if !stack[len(stack)-1].viewport(a, size) {
					if !lenient {
						return nil
					}
					defsDepth = len(stack)
				}
				continue
			case "g", "a", "title", "desc", "style", "metadata", "script":
				continue
			case "image":
				p.measure(layers[:len(stack)], a.shape("rect"), &budget, &work)
				if p.picture(dst, a, shown, &work); work < 0 {
					return nil
				}
				continue
			case "line":
				p.fill = color.RGBA{}
				p.gradient, p.pattern = nil, ""
			case "path", "rect", "circle", "ellipse", "polygon", "polyline":
			default:
				// An element of another language, such as an editor's
				// notes, draws nothing.
				if foreign := t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg"; !lenient && !foreign {
					return nil
				}
				defsDepth = len(stack)
				continue
			}
			// A rectangle specified in percentages of a large viewport can
			// exceed the path coordinate range. Clip solid, axis-aligned
			// fills in device space before converting their edges to a path.
			if tag == "rect" && max(p.view[0], p.view[1]) > 1e6 && p.xy == 0 && p.yx == 0 && p.scale > 0 && p.scaleY > 0 && a["rx"] == "" && a["ry"] == "" && (p.stroke == "" || p.stroke == "none") && p.gradient == nil && p.pattern == "" {
				a.clipRect(&p, dst.Bounds())
			}
			p.measure(layers[:len(stack)], a.shape(tag), &budget, &work)
			tile := tiles[p.pattern]
			if p.pattern != "" && tile == nil {
				var boxed bool
				if tile, boxed = local.pattern(p.pattern, p, a.shape(tag), inline, elements, &budget, &work); !boxed {
					tiles[p.pattern] = tile
				}
				if tile == nil {
					if !lenient {
						return nil
					}
					p.pattern = ""
				}
			}
			if p.gradient != nil || p.pattern != "" || p.fill.A != 0 {
				w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
				opacity := p.fillOpacity
				if math.IsNaN(opacity) {
					return nil
				}
				var src image.Image
				if p.gradient != nil {
					g := p.gradient.place(p, a.shape(tag), &budget, &work)
					if work < 0 {
						return nil
					}
					if g == nil {
						g = &paintGradient{transform: transform{scale: 1, scaleY: 1}, stops: []stop{{}}}
					}
					src = gradientImage{g, p, dst.Bounds(), opacity}
				} else if p.pattern != "" {
					tile := *tile
					tile.pen, tile.bounds, tile.opacity = p.transform, dst.Bounds(), opacity
					src = tile
				} else {
					src = image.NewUniform(Fade(p.fill, opacity))
				}
				if p.evenOdd {
					path := parityPath{rows: make([][]float32, h*samples), work: &work}
					if !p.path(&path, a.shape(tag), &budget) && !lenient || work < 0 {
						return nil
					}
					area := path.area(image.Pt(w, h))
					if work -= h + area.Dx()*area.Dy()*(1+samples); work < 0 {
						return nil
					}
					draw.DrawMask(dst, area, src, area.Min, path.mask(area), area.Min, draw.Over)
				} else {
					line.reset()
					if !p.path(&line, a.shape(tag), &budget) {
						if !lenient {
							return nil
						}
						line.ClosePath()
					}
					area := line.area(image.Pt(w, h))
					if work -= area.Dx() * area.Dy(); work < 0 {
						return nil
					}
					line.draw(&raster, dst, src, area)
				}
			}
			// Stroke is painted over the fill, including on open paths with
			// a default fill. Charge both passes to the same work budget.
			if p.stroke == "" || p.stroke == "none" || !(p.strokeWidth > 0 && p.strokeWidth*p.lineScale(a) <= 4096) {
				continue
			}
			col, ok := colour.Parse(p.stroke)
			if strings.EqualFold(p.stroke, "currentcolor") {
				col, ok = p.current, true
			}
			var src image.Image = image.NewUniform(Fade(col, p.strokeOpacity))
			if def := local.gradient(p.stroke); def != nil {
				if g := def.place(p, a.shape(tag), &budget, &work); g != nil {
					src, ok = gradientImage{g, p, dst.Bounds(), p.strokeOpacity}, true
				}
			}
			if !ok || math.IsNaN(p.strokeOpacity) {
				continue
			}
			path := strokePath{work: &work}
			if !p.path(&path, a.shape(tag), &budget) && !lenient || work < 0 {
				return nil
			}
			p.dash(&path, p.lineScale(a), a.value("pathLength", 0))
			line.reset()
			around := stroke{outline: &line, radius: p.strokeWidth * p.lineScale(a) / 2, cap: p.cap, join: p.join, miter: p.miter, work: &work}
			for _, c := range path.contours {
				around.contour(c)
			}
			area := line.area(dst.Bounds().Size())
			if work -= area.Dx() * area.Dy(); work < 0 {
				return nil
			}
			line.draw(&raster, dst, src, area)
		}
	}
	return nil
}

// lineScale is how many pixels a unit of the width of a line takes.
func (p pen) lineScale(a attrs) float64 {
	if a["vector-effect"] == "non-scaling-stroke" && p.unit > 0 {
		return p.unit
	}
	return p.magnitude()
}

// dash applies the dashes of a line. A path can say how long to take it to be.
func (p pen) dash(path *strokePath, scale, stated float64) {
	if p.dashes == "" || p.dashes == "none" {
		return
	}
	base := p.view.diagonal()
	if stated > 0 {
		sum := 0.
		for _, c := range path.contours {
			if c.closed {
				c.points = append(c.points[:len(c.points):len(c.points)], c.points[0])
			}
			sum += c.length()
		}
		scale = sum / stated
	}
	var lengths []float64
	for _, part := range syntax.SplitValues(p.dashes, true) {
		for _, raw := range syntax.SplitValues(part, false) {
			lengths = append(lengths, length(raw, base)*scale)
		}
	}
	offset := 0.
	if p.dashOffset != "" {
		if offset = length(p.dashOffset, base); math.IsNaN(offset) {
			offset = 0
		}
	}
	path.dash(lengths, offset*scale)
}

// viewport moves to the coordinates of a symbol, or of an SVG inside another.
func (p *pen) viewport(a attrs, size vec) bool {
	x, y := a.value("x", 0), a.value("y", 0)
	view, ok := value.ViewBoxNumbers(a["viewBox"])
	if !ok || len(view) != 0 && len(view) != 4 || math.IsNaN(x+y) || !(size[0] > 0 && size[1] > 0) {
		return false
	}
	t := transform{x: x, y: y, scale: 1, scaleY: 1}
	if len(view) == 4 {
		if !(view[2] >= 0.001 && view[3] >= 0.001) {
			return false
		}
		t = fit(view, a["preserveAspectRatio"], size[0], size[1])
		t.x, t.y = t.x+x, t.y+y
		size = vec{view[2], view[3]}
	}
	p.transform, p.view = p.compose(t), size
	return true
}

func ellipsePath(x, y, rx, ry float64) string {
	if rx <= 0 || ry <= 0 {
		return ""
	}
	dx, dy := rx*0.55228475, ry*0.55228475
	return fmt.Sprintf("M%g %g C%g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %g %gZ", x+rx, y, x+rx, y+dy, x+dx, y+ry, x, y+ry, x-dx, y+ry, x-rx, y+dy, x-rx, y, x-rx, y-dy, x-dx, y-ry, x, y-ry, x+dx, y-ry, x+rx, y-dy, x+rx, y)
}
