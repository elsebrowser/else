package raster

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/math/fixed"
)

func TestRegionPaint(t *testing.T) {
	b := image.Rect(0, 0, 180, 90)
	src := New(2, 2)
	src.Fill(image.Rect(0, 0, 1, 1), color.RGBA{R: 255, A: 255})
	list := paint.List{Bounds: b, Commands: []paint.Command{
		{Bounds: b, Colour: color.RGBA{250, 250, 250, 255}},
		{Bounds: image.Rect(10, 10, 95, 90), Image: src.Image},
		{Bounds: image.Rect(10, 15, 150, 55), Dot: fixed.P(10, 45), Text: "Café, naïve", Style: &typography.Style{Size: 24, Italic: true}, Colour: color.RGBA{A: 255}},
	}}
	region := image.Rect(28, 29, 117, 72)
	for _, scale := range []int{1, 2} {
		full, err := Paint(&list, b, scale)
		if err != nil {
			t.Fatal(err)
		}
		part, err := Paint(&list, region, scale)
		if err != nil {
			t.Fatal(err)
		}
		CheckTile(t, full, part, region, scale, "region")
	}
	list.Bounds = image.Rect(0, 0, 10000, 10000)
	if _, err := Paint(&list, list.Bounds, 1); err == nil {
		t.Fatal("unbounded allocation")
	}
}

func TestBackgroundClip(t *testing.T) {
	src := New(10, 10)
	red := color.RGBA{R: 255, A: 255}
	src.Fill(image.Rect(0, 0, 5, 10), red)
	list := paint.List{Bounds: image.Rect(0, 0, 30, 30), Commands: []paint.Command{
		{Bounds: image.Rect(2, 2, 10, 10), Image: src.Image, ImageSize: image.Pt(20, 20)},
	}}
	for _, scale := range []int{1, 2} {
		c, err := Paint(&list, list.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		if c.Image.RGBAAt(9*scale, 9*scale) != red || c.Image.RGBAAt(10*scale, 9*scale).A != 0 {
			t.Fatal("expected clipping without rescaling", scale)
		}
	}
}

func TestGradientOverlay(t *testing.T) {
	b := image.Rect(0, 0, 101, 10)
	list := paint.List{Bounds: b, Commands: []paint.Command{
		{Bounds: b, Colour: color.RGBA{255, 255, 255, 255}},
		{Bounds: b, Gradient: &paint.Gradient{X: 1, Stops: []paint.ColourStop{{Position: .1, Colour: color.RGBA{A: 255}}, {Position: .9}}}},
	}}
	for _, area := range []image.Rectangle{b, image.Rect(4, 2, 97, 9)} {
		out, err := Paint(&list, area, 1)
		if err != nil {
			t.Fatal(err)
		}
		for x, want := range map[int]uint8{5: 0, 50: 128, 95: 255} {
			got := out.Image.RGBAAt(x-area.Min.X, 1)
			if got.A != 255 || got.R != got.B || got.G != got.B || max(got.R, want)-min(got.R, want) > 1 {
				t.Errorf("at %d got %v", x, got)
			}
		}
	}
}

func TestThreeStopRamp(t *testing.T) {
	c := New(101, 1)
	c.gradient(c.Image.Bounds(), &paint.Gradient{X: 1, Stops: []paint.ColourStop{
		{Colour: color.RGBA{R: 255, A: 255}}, {Position: .5, Colour: color.RGBA{G: 255, A: 255}}, {Position: 1, Colour: color.RGBA{B: 255, A: 255}},
	}})
	if c.Image.RGBAAt(0, 0).R < 250 || c.Image.RGBAAt(50, 0).G < 250 || c.Image.RGBAAt(100, 0).B < 250 {
		t.Fatal("incorrect stop interpolation")
	}
}

func TestBlendChannels(t *testing.T) {
	for mode, want := range map[string]float64{"multiply": .125, "screen": .625, "difference": .25, "darken": .25, "lighten": .5, "overlay": .25, "hard-light": .25, "soft-light": .25, "exclusion": .5, "color-burn": 0, "color-dodge": .5, "luminosity": .5, "hue": .25, "saturation": .25, "color": .25} {
		got := colour.BlendRGB(colour.BlendColor{.25, .25, .25}, colour.BlendColor{.5, .5, .5}, mode)
		if got[0] < want-.00001 || got[0] > want+.00001 {
			t.Error(mode, got)
		}
	}
}

func brighter(by float64) paint.Filter {
	return paint.Filter{Colours: &[4][5]float64{{by}, {0, by}, {0, 0, by}, {0, 0, 0, 1}}}
}

func TestBackdropFilterTiles(t *testing.T) {
	b := image.Rect(0, 0, 144, 136)
	filter := &paint.Backdrop{Filters: []paint.Filter{{Blur: 4}, brighter(.5)}}
	list := paint.List{Bounds: b, Commands: []paint.Command{
		{Bounds: b, Colour: color.RGBA{A: 255}},
		{Bounds: image.Rect(0, 0, 72, 136), Colour: color.RGBA{R: 240, A: 255}},
		{Bounds: image.Rect(4, 4, 140, 132), Backdrop: filter},
		{Bounds: image.Rect(66, 114, 80, 120), Colour: color.RGBA{G: 255, A: 255}},
	}}
	for _, scale := range []int{1, 2} {
		full, err := Paint(&list, b, scale)
		if err != nil {
			t.Fatal(err)
		}
		at := func(x, y int) color.RGBA { return full.Image.RGBAAt(x*scale, y*scale) }
		if at(4, 4).R != 120 || at(0, 0).R != 240 || at(72, 60).R < 40 || at(72, 60).R > 70 || at(70, 115).G != 255 {
			t.Fatal(at(4, 4), at(0, 0), at(72, 60), at(70, 115))
		}
		var painter Painter
		for _, r := range []image.Rectangle{image.Rect(43, 32, 90, 96), image.Rect(43, 56, 90, 120)} {
			part, err := painter.Frame(&list, r, scale)
			if err != nil {
				t.Fatal(err)
			}
			CheckTile(t, full, part, r, scale, "backdrop")
		}
		painter.Close()
	}
}

func TestBackdropGradientMask(t *testing.T) {
	b := image.Rect(0, 0, 101, 8)
	g := &paint.Gradient{X: 1, Stops: []paint.ColourStop{{}, {Position: 1, Colour: color.RGBA{A: 255}}}}
	group := &paint.Group{Alpha: 1, Through: true}
	list := paint.List{Bounds: b, Commands: []paint.Command{
		{Bounds: b, Colour: color.RGBA{R: 200, A: 255}},
		{Bounds: b, Group: group, Mask: []paint.MaskLayer{{Content: paint.Command{Bounds: b, Gradient: g}}}},
		{Bounds: b, Group: group, Backdrop: &paint.Backdrop{Filters: []paint.Filter{brighter(.5)}}},
	}}
	c, err := Paint(&list, b, 1)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range map[int]int{0: 200, 50: 150, 100: 100} {
		if d := int(c.Image.RGBAAt(x, 0).R) - want; d < -1 || d > 1 {
			t.Fatal(x, d)
		}
	}
}

func TestPixelBudgets(t *testing.T) {
	for _, tc := range []struct {
		x, y, limit int
		want        bool
	}{
		{500, 2000, 1000000, true}, {501, 2000, 1000000, false},
		{0, 1, 10, false}, {1, 0, 10, false}, {-1, 1, 10, false}, {1, 1, -1, false},
		{math.MaxInt, 1, math.MaxInt, true}, {math.MaxInt, 2, math.MaxInt, false},
	} {
		if got := fitsPixels(image.Pt(tc.x, tc.y), tc.limit); got != tc.want {
			t.Errorf("%dx%d with %d pixels left: got %t, want %t", tc.x, tc.y, tc.limit, got, tc.want)
		}
	}
}

func TestScratchBufferSizes(t *testing.T) {
	var rgba rgbaBuffer
	var alpha alphaBuffer
	if got := rgba.surface(image.Rect(0, 0, math.MaxInt/4+1, 1)); !got.Rect.Empty() || len(got.Pix) != 0 {
		t.Fatal("unrepresentable RGBA byte count accepted")
	}
	if got := alpha.mask(corners{}, image.Rect(0, 0, 1, 1), image.Rect(0, 0, math.MaxInt, 2)); !got.Rect.Empty() || len(got.Pix) != 0 {
		t.Fatal("unrepresentable alpha byte count accepted")
	}
	b := image.Rect(-2, 3, 2, 6)
	if got := rgba.surface(b); got.Rect != b || len(got.Pix) != 48 || got.Stride != 16 {
		t.Fatal("incorrect RGBA layout")
	}
	if got := alpha.resize(b); got.Rect != b || len(got.Pix) != 12 || got.Stride != 4 {
		t.Fatal("incorrect alpha layout")
	}
}
