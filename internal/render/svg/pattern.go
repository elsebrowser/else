package svg

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
)

// patternImage repeats a tile, in the coordinates of what it fills.
type patternImage struct {
	pen, tile transform
	x, y      float64
	w, h      float64
	picture   *image.RGBA
	bounds    image.Rectangle
	opacity   float64
}

func (g patternImage) Bounds() image.Rectangle { return g.bounds }
func (g patternImage) ColorModel() color.Model { return color.RGBAModel }
func (g patternImage) At(x, y int) color.Color {
	u, v := g.pen.inverse(float64(x)+.5, float64(y)+.5)
	u, v = g.tile.inverse(u, v)
	u, v = (u-g.x)/g.w, (v-g.y)/g.h
	size := g.picture.Rect.Size()
	i, j := int((u-math.Floor(u))*float64(size.X)), int((v-math.Floor(v))*float64(size.Y))
	return Fade(g.picture.RGBAAt(min(i, size.X-1), min(j, size.Y-1)), g.opacity)
}

// pattern draws one tile of a pattern for a shape whose path is d, or returns
// nil if it can't. A pattern can't have another inside it. Boxed is whether the
// tile is only for that shape, as its size is of the shape's own box.
func (local definitions) pattern(ref string, p pen, d string, inline *style.Inherited, elements []ElementPaint, points, work *int) (g *patternImage, boxed bool) {
	id, _ := strings.CutPrefix(ref, "url(")
	id = strings.Trim(id, `)"' `)
	body := local.fragments[id]
	if !bytes.HasPrefix(body.data, []byte("<pattern")) {
		return nil, boxed
	}
	decoder := xml.NewDecoder(bytes.NewReader(body.data))
	token, err := decoder.Token()
	start, ok := token.(xml.StartElement)
	if err != nil || !ok {
		return nil, boxed
	}
	a := attributes(start)
	from, to := int(decoder.InputOffset()), bytes.LastIndex(body.data, []byte("</"))
	boxed = a["patternUnits"] != "userSpaceOnUse"
	inBox := a["patternContentUnits"] == "objectBoundingBox" && a["viewBox"] == ""
	if to < from || bytes.Contains(body.data[from:to], []byte("<pattern")) {
		return nil, boxed
	}
	view, area := p.view, transform{scale: 1, scaleY: 1}
	if boxed || inBox {
		if area, ok = p.box(d, points, work); !ok {
			return nil, boxed
		}
	}
	if boxed {
		view = vec{1, 1}
	}
	a.resolve(view)
	g = &patternImage{pen: p.transform, tile: transform{scale: 1, scaleY: 1}, x: a.value("x", 0), y: a.value("y", 0), w: a.value("width", 0), h: a.value("height", 0)}
	if boxed {
		g.x, g.y, g.w, g.h = area.x+g.x*area.scale, area.y+g.y*area.scaleY, g.w*area.scale, g.h*area.scaleY
	}
	if !(g.w > 0 && g.h > 0) || math.IsNaN(g.x+g.y) || !g.tile.apply(attrs{"transform": a["patternTransform"]}) {
		return nil, boxed
	}
	width := math.Ceil(g.w * p.magnitude() * g.tile.magnitude())
	if width > 4096 {
		return nil, boxed
	}
	shown, placed := a["viewBox"], a["preserveAspectRatio"]
	if inBox {
		boxed = true
		shown, placed = fmt.Sprintf("0 0 %g %g", g.w/area.scale, g.h/area.scaleY), "none"
	} else if shown == "" {
		shown = fmt.Sprintf("0 0 %g %g", g.w, g.h)
	}
	if inline != nil {
		own := *inline
		own.Colour, inline = p.current, &own
		if body.index < len(elements) && elements[body.index].Colour != nil {
			own.Colour = *elements[body.index].Colour
		}
	}
	data := fmt.Appendf(nil, `<svg width="%g" height="%g" viewBox="%s" preserveAspectRatio="%s">%s</svg>`, g.w, g.h, shown, placed, body.data[from:to])
	budget := max(0, *work)
	inside := append([]ElementPaint{{}}, elements[min(body.index+1, len(elements)):]...)
	if g.picture = decode(data, &budget, budget, int(width), nil, inline, inside); g.picture == nil {
		return nil, boxed
	}
	*work = budget
	return g, boxed
}
