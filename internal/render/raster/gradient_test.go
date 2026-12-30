package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/render/paint"
)

func TestGradientInterpolationSpace(t *testing.T) {
	g := &paint.Gradient{X: 1, Space: "srgb-linear", Stops: []paint.ColourStop{
		{Colour: color.RGBA{A: 255}},
		{Position: 1, Colour: color.RGBA{255, 255, 255, 255}},
	}}
	middle := gradientSource(image.Rect(0, 0, 101, 1), g).sample(50, 0)
	if middle.R < 187 || middle.R > 189 || middle.G != middle.R || middle.B != middle.R || middle.A != 255 {
		t.Fatalf("linear-light midpoint = %v", middle)
	}
}

// A box can be a tiny part of a gradient that is centred far away.
func TestGradientVast(t *testing.T) {
	const far = 1e8
	lime, red := color.RGBA{G: 255, A: 255}, color.RGBA{R: 255, A: 255}
	g := (&paint.Gradient{Kind: paint.Radial, Circle: true, Reach: "farthest-corner", Centre: [2]paint.Extent{{}, {Pixels: far}},
		Stops: []paint.ColourStop{{Pixels: far - 50, Colour: lime}, {Pixels: far - 50, Colour: red}}}).Resolve(100, 100)
	src := gradientSource(image.Rect(0, 0, 100, 100), g)
	if top, bottom := src.sample(50, 10), src.sample(50, 90); top != red || bottom != lime {
		t.Fatalf("got %v over %v", top, bottom)
	}
}

// Exercise a clipped gradient with translucent stops over a coloured background.
func TestGradientComposition(t *testing.T) {
	bounds := image.Rect(-17, -9, 73, 47)
	g := &paint.Gradient{X: 0.6, Y: -0.8, Stops: []paint.ColourStop{
		{Colour: color.RGBA{R: 255, A: 255}},
		{Position: 0.4, Colour: color.RGBA{G: 63, B: 117, A: 128}},
		{Position: 1},
	}}
	got, want := New(61, 39), New(61, 39)
	for _, c := range []*Canvas{got, want} {
		c.Fill(c.Image.Bounds(), color.RGBA{17, 65, 83, 157})
	}
	got.gradient(bounds, g)
	// Hide RGBA64At to compare against the original image.At path.
	src := struct{ image.Image }{gradientSource(bounds, g)}
	draw.Draw(want.Image, bounds, src, bounds.Min, draw.Over)
	if !bytes.Equal(got.Image.Pix, want.Image.Pix) {
		t.Fatal("gradient composition changed")
	}
}

func BenchmarkGradient(b *testing.B) {
	c := New(960, 613)
	g := &paint.Gradient{Y: 1, Stops: []paint.ColourStop{
		{Colour: color.RGBA{255, 255, 255, 255}},
		{Position: 1, Colour: color.RGBA{204, 221, 238, 255}},
	}}
	b.ReportAllocs()
	for b.Loop() {
		c.gradient(c.Image.Bounds(), g)
	}
}

func TestGradientShapes(t *testing.T) {
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	half := []paint.ColourStop{{Colour: red}, {Position: .5, Colour: red}, {Position: .5, Colour: blue}, {Position: 1, Colour: blue}}
	middle := [2]paint.Extent{{Share: .5}, {Share: .5}}
	for name, test := range map[string]struct {
		g         paint.Gradient
		red, blue []image.Point
	}{
		"radial": {paint.Gradient{Kind: paint.Radial, Centre: middle, Radii: [2]paint.Extent{{Share: .5}, {Share: .5}}, Stops: half},
			[]image.Point{{20, 10}, {28, 10}, {20, 14}}, []image.Point{{32, 10}, {20, 16}, {0, 0}}},
		"conic": {paint.Gradient{Kind: paint.Conic, Centre: middle, From: .25, Stops: half},
			[]image.Point{{30, 12}, {5, 12}}, []image.Point{{30, 7}, {5, 7}}},
		"repeating": {paint.Gradient{X: 1, Repeat: true, Stops: []paint.ColourStop{{Colour: red}, {Position: .1, Colour: red}, {Position: .1, Colour: blue}, {Position: .2, Colour: blue}}},
			[]image.Point{{1, 0}, {9, 0}, {33, 5}}, []image.Point{{5, 0}, {13, 0}, {38, 5}}},
	} {
		c := New(40, 20)
		c.gradient(c.Image.Bounds(), &test.g)
		for want, points := range map[color.RGBA][]image.Point{red: test.red, blue: test.blue} {
			for _, p := range points {
				if got := c.Image.RGBAAt(p.X, p.Y); got != want {
					t.Error(name, p, "got", got, "want", want)
				}
			}
		}
	}
}

// Stops are mixed as they were written, not after they are fitted to sRGB.
func TestGradientWrittenStops(t *testing.T) {
	lch := func(at, hue float64, missing bool) paint.ColourStop {
		c := colour.Colour{Space: "lch", C: [3]float64{50, 150, hue}, Alpha: 1}
		c.Missing[2] = missing
		return paint.ColourStop{Position: at, Colour: color.RGBAModel.Convert(c.NRGBA()).(color.RGBA), Written: c}
	}
	ink := func(hue float64) color.RGBA { return lch(0, hue, false).Colour }
	sample := func(g *paint.Gradient, x float64) color.RGBA {
		src := gradientSource(image.Rect(0, 0, 101, 1), g)
		return src.ramp[int(x*float64(len(src.ramp)-1)+.5)]
	}
	near := func(name string, got, want color.RGBA) {
		t.Helper()
		for _, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B)} {
			if d < -4 || d > 4 {
				t.Errorf("%s: %v, want %v", name, got, want)
				return
			}
		}
	}
	g := &paint.Gradient{X: 1, Space: "lch", Hue: "decreasing", Stops: []paint.ColourStop{lch(0, 0, false), lch(1, 80, false)}}
	near("the long way down", sample(g, .5), ink(220))

	g = &paint.Gradient{X: 1, Space: "lch", Hue: "shorter", Stops: []paint.ColourStop{lch(0, 40, false), lch(.5, 0, true), lch(1, 120, false)}}
	near("a missing hue, before", sample(g, .49), ink(40))
	near("a missing hue, after", sample(g, .51), ink(120))

	g = &paint.Gradient{X: 1, Space: "lch", Hue: "longer", Stops: []paint.ColourStop{lch(0, 0, false), {Hint: true, Position: .25}, lch(1, 80, false)}}
	g.ResolveStops(1)
	near("a hint", sample(g, .25), ink(220))
}
