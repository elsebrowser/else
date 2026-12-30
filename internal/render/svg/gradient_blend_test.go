package svg

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"golang.org/x/image/vector"
)

func TestGradientCoverage(t *testing.T) {
	bounds := image.Rect(2, 3, 101, 59)
	tr := transform{scale: 1, scaleY: 1}
	g := gradientImage{&paintGradient{transform: tr, dx: .012, stops: []stop{{0, color.RGBA{90, 30, 10, 110}}, {1, color.RGBA{25, 100, 180, 255}}}}, pen{transform: tr}, bounds, .73}
	render := func(fast bool) []byte {
		dst := image.NewRGBA(bounds)
		draw.Draw(dst, bounds, image.NewUniform(color.RGBA{55, 77, 20, 145}), image.Point{}, draw.Src)
		r := vector.NewRasterizer(bounds.Dx(), bounds.Dy())
		r.MoveTo(.15, 3.1)
		r.LineTo(95.5, 12.34)
		r.LineTo(23.6, 54.7)
		r.ClosePath()
		if fast {
			drawPath(r, dst, g, image.Rectangle{Max: bounds.Size()})
		} else {
			r.Draw(dst, bounds, g, image.Point{})
		}
		return dst.Pix
	}
	if !bytes.Equal(render(false), render(true)) {
		t.Fatal("gradient compositing changed pixels")
	}
}

// A gradient without stops, even one that links to another that is missing,
// paints nothing, and leaves the rest of the drawing.
func TestGradientWithoutStops(t *testing.T) {
	budget := 1 << 20
	img := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="10"><linearGradient id="g" href="#gone"/><rect width="10" height="10" fill="url(#g)"/><rect x="10" width="10" height="10" fill="red"/></svg>`), &budget, budget)
	if img == nil {
		t.Fatal("not drawn")
	}
	if _, _, _, a := img.At(5, 5).RGBA(); a != 0 {
		t.Error("the gradient painted something")
	}
	if r, _, _, a := img.At(15, 5).RGBA(); r != 0xffff || a != 0xffff {
		t.Error("the other shape is missing")
	}
}
