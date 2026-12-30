package pixeldiff

import (
	"image"
	"image/color"
	"testing"
)

func TestViewportImage(t *testing.T) {
	bounds := image.Rect(0, 0, 1, 2)
	page := image.NewRGBA(bounds)
	red := color.RGBA{R: 255, A: 255}
	white := color.RGBA{255, 255, 255, 255}
	page.SetRGBA(0, 0, red)
	page.SetRGBA(0, 1, red)
	if Viewport(page, bounds) != page {
		t.Fatal("copied opaque viewport")
	}
	short := page.SubImage(image.Rect(0, 0, 1, 1)).(*image.RGBA)
	if got := Viewport(short, bounds); got.Bounds() != bounds || got.RGBAAt(0, 0) != red || got.RGBAAt(0, 1) != white {
		t.Fatal("missing white area below short page")
	}
	page.SetRGBA(0, 1, color.RGBA{R: 128, A: 128})
	if got := Viewport(page, bounds); got == page || got.RGBAAt(0, 1) != (color.RGBA{255, 127, 127, 255}) {
		t.Fatal("translucent page did not blend over white", got.Pix)
	}
}

func TestPercent(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 2, 1))
	b := image.NewRGBA(a.Bounds())
	b.SetRGBA(0, 0, color.RGBA{R: Tolerance, A: 255})
	b.SetRGBA(1, 0, color.RGBA{B: Tolerance + 1, A: 255})
	pct := Percent(a, b, nil)
	if pct != 50 {
		t.Fatal(pct)
	}
}

func TestPercentSubimages(t *testing.T) {
	bounds := image.Rect(2, 1, 4, 3)
	a := image.NewRGBA(image.Rect(0, 0, 6, 4)).SubImage(bounds).(*image.RGBA)
	b := image.NewRGBA(image.Rect(0, 0, 8, 4)).SubImage(bounds).(*image.RGBA)
	c := image.NewNRGBA(bounds)
	a.SetRGBA(2, 1, color.RGBA{255, 255, 255, 255})
	b.SetRGBA(2, 1, color.RGBA{255 - Tolerance, 255, 255, 255})
	c.Set(2, 1, b.At(2, 1))
	b.SetRGBA(3, 2, color.RGBA{0, Tolerance + 1, 0, Tolerance + 1})
	c.SetNRGBA(3, 2, color.NRGBA{0, 255, 0, Tolerance + 1})
	for _, ref := range []image.Image{b, c} {
		diff := image.NewRGBA(bounds)
		if Percent(a, ref, nil) != 25 || Percent(a, ref, diff) != 25 {
			t.Fatalf("wrong score for %T", ref)
		}
		if diff.RGBAAt(2, 1) != (color.RGBA{255, 255, 255, 255}) ||
			diff.RGBAAt(3, 2) != (color.RGBA{232, 55, 78, 255}) ||
			diff.RGBAAt(2, 2) != (color.RGBA{215, 215, 215, 255}) {
			t.Fatalf("wrong diff for %T: %v", ref, diff.Pix)
		}
	}
}
