package svg

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/elsebrowser/else/internal/css/colour"
)

// A single primitive with no intermediate images.
type primitive struct {
	relative bool
	tag      string
	a        attrs
	nodes    int
}

func (f *primitive) add(tag string, a attrs) {
	if f.tag == "" {
		f.tag, f.a = tag, a
		return
	}
	if f.tag == "feMerge" && tag == "feMergeNode" && (f.nodes == 0 && a["in"] == "SourceGraphic" || f.nodes == 1 && a["in"] == "FillPaint") {
		f.nodes++
		return
	}
	f.tag = "unsupported"
}

func (f primitive) valid() bool {
	switch f.tag {
	case "feFlood":
		return true
	case "feBlend":
		return (f.a["in"] == "" || f.a["in"] == "SourceGraphic") && f.a["in2"] == "SourceGraphic" && f.a["mode"] == "multiply"
	case "feMerge":
		return f.nodes == 2
	}
	return false
}

func (l layer) filterPrimitive(src *image.RGBA) {
	f, p, b := l.primitive, l.pen, l.box
	a := f.a
	// Resolve in local coordinates so transformed instances share a definition.
	axis := func(pos, size string, start, span, view float64) (float64, float64) {
		x, w := start, span
		if f.relative {
			view = 1
		}
		if a[pos] != "" {
			x = length(a[pos], view)
			if f.relative {
				x = start + x*span
			}
		}
		if a[size] != "" {
			w = length(a[size], view)
			if f.relative {
				w *= span
			}
		}
		return x, x + w
	}
	x0, x1 := axis("x", "width", b.x, b.scale, p.view[0])
	y0, y1 := axis("y", "height", b.y, b.scaleY, p.view[1])
	switch f.tag {
	case "feFlood":
		ink := color.RGBA{A: 255}
		if a["flood-color"] != "" {
			ink, _ = colour.Parse(a["flood-color"])
		}
		draw.Draw(src, src.Bounds(), image.NewUniform(Fade(ink, a.value("flood-opacity", 1))), image.Point{}, draw.Src)
	case "feBlend":
		colour.BlendPixels(src.Pix, src.Pix, a["mode"])
	case "feMerge":
		draw.Draw(src, src.Bounds(), image.NewUniform(Fade(p.fill, p.fillOpacity)), image.Point{}, draw.Over)
	}
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			u, v := p.inverse(float64(x)+.5, float64(y)+.5)
			if !(u >= x0 && u < x1 && v >= y0 && v < y1) {
				src.SetRGBA(x, y, color.RGBA{})
			}
		}
	}
}
