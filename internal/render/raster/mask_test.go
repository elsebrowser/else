package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

func TestSolidMaskRows(t *testing.T) {
	area := image.Rect(-5, 3, 53, 22)
	for _, box := range []image.Rectangle{area, image.Rect(0, 4, 43, 15), image.Rect(-8, 2, 3, 8), image.Rect(55, 4, 60, 10)} {
		want := image.NewAlpha(area)
		draw.Draw(want, box, image.Opaque, image.Point{}, draw.Src)
		got := new(alphaBuffer).mask(corners{}, box, area)
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("wrong coverage for %v in %v", box, area)
		}
	}
}

func TestRoundedFillMatchesMask(t *testing.T) {
	box := image.Rect(-2, 4, 91, 65)
	for _, area := range []image.Rectangle{box, image.Rect(8, 28, 70, 40), image.Rect(-2, 6, 35, 9), image.Rect(23, 51, 91, 63)} {
		for _, alpha := range []uint8{255, 127} {
			col := color.RGBA{50, 25, 100, alpha}
			r := corners{{21, 18}, {6, 12}, {3, 4}, {14, 16}}
			want, got := image.NewRGBA(area), image.NewRGBA(area)
			draw.DrawMask(want, area, image.NewUniform(col), image.Point{}, new(alphaBuffer).mask(r, box, area), area.Min, draw.Over)
			c := Canvas{Image: got}
			boxPainter{&c, &maskBuffers{}}.fillRounded(box, area, r, col)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatal(area, alpha)
			}
		}
	}
}

func TestMaskReuseClearsPixelsAndLimitsRetention(t *testing.T) {
	var a alphaBuffer
	area := image.Rect(-10, -20, 130, 72)
	full := a.mask(corners{}, area, area)
	start := &full.Pix[0]
	smaller := image.Rect(5, 7, 110, 65)
	box := image.Rect(17, 19, 52, 38)
	got := a.mask(corners{}, box, smaller)
	want := image.NewAlpha(smaller)
	draw.Draw(want, box, image.Opaque, image.Point{}, draw.Src)
	if start != &got.Pix[0] || !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("mask storage not reused or contained stale coverage")
	}
	big := a.resize(image.Rect(0, 0, 1025, 1024))
	if len(big.Pix) <= maxMaskStorage || cap(a.Pix) > maxMaskStorage || &a.Pix[0] != start {
		t.Fatal("retained oversized scratch")
	}
}

// A mask hides parts of everything in its group. Its layers combine as their
// operators say, and tiles agree with the whole.
func TestGroupMasks(t *testing.T) {
	bounds := image.Rect(0, 0, 40, 10)
	solid := &paint.Gradient{X: 1, Stops: []paint.ColourStop{{Colour: color.RGBA{A: 255}}, {Colour: color.RGBA{A: 255}, Position: 1}}}
	at := func(from, to int, op string) paint.MaskLayer {
		return paint.MaskLayer{Content: paint.Command{Bounds: image.Rect(from, 0, to, 10), Gradient: solid}, Composite: op}
	}
	for name, test := range map[string]struct {
		masks []paint.MaskLayer
		want  string // where the group shows, for each ten pixels
	}{
		"one":             {[]paint.MaskLayer{at(0, 20, "add")}, "xx.."},
		"add":             {[]paint.MaskLayer{at(0, 10, "add"), at(20, 30, "add")}, "x.x."},
		"subtract":        {[]paint.MaskLayer{at(0, 20, "add"), at(10, 40, "subtract")}, "..xx"},
		"intersect":       {[]paint.MaskLayer{at(0, 20, "add"), at(10, 40, "intersect")}, ".x.."},
		"exclude":         {[]paint.MaskLayer{at(0, 20, "add"), at(10, 40, "exclude")}, "x.xx"},
		"luminance black": {[]paint.MaskLayer{{Luminance: true, Content: at(0, 40, "add").Content}}, "...."},
		"missing":         {[]paint.MaskLayer{{Composite: "add"}}, "...."},
	} {
		g := &paint.Group{Alpha: 1}
		inner := &paint.Group{Alpha: 1, Parent: g}
		red := color.RGBA{255, 0, 0, 255}
		list := &paint.List{Bounds: bounds, Commands: []paint.Command{
			filled(nil, bounds, color.RGBA{255, 255, 255, 255}),
			{Group: g, Bounds: bounds, Mask: test.masks},
			filled(g, image.Rect(0, 0, 20, 10), red),
			filled(inner, image.Rect(20, 0, 40, 10), red),
		}}
		whole, err := Paint(list, bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for x := 5; x < 40; x += 10 {
			got += map[uint8]string{0: "x", 255: "."}[whole.Image.RGBAAt(x, 5).G]
		}
		if got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
		tile := image.Rect(15, 3, 33, 8)
		part, err := Paint(list, tile, 1)
		if err != nil {
			t.Fatal(err)
		}
		CheckTile(t, whole, part, tile, 1, name)
	}
}

// Only what a group paints needs its mask, and only from layers that hide something.
func TestMaskOfFrame(t *testing.T) {
	bounds := image.Rect(0, 0, 200, 150)
	layer := func(first, last uint8) paint.MaskLayer {
		return paint.MaskLayer{Composite: "intersect", Content: paint.Command{Bounds: bounds, Gradient: &paint.Gradient{X: 1, Y: 1,
			Stops: []paint.ColourStop{{Colour: color.RGBA{A: first}}, {Colour: color.RGBA{A: last}, Position: 1}}}}}
	}
	fade, solid := layer(255, 0), layer(255, 255)
	edges := []image.Rectangle{image.Rect(0, 0, 200, 1), image.Rect(0, 1, 1, 150), image.Rect(199, 1, 200, 150), image.Rect(80, 70, 90, 75)}
	page := func(together bool, masks ...paint.MaskLayer) *Canvas {
		list := &paint.List{Bounds: bounds, Commands: []paint.Command{filled(nil, bounds, color.RGBA{255, 255, 255, 255})}}
		var g *paint.Group
		for _, edge := range edges {
			if g == nil || !together {
				g = &paint.Group{Alpha: .8}
				list.Commands = append(list.Commands, paint.Command{Group: g, Bounds: bounds, Mask: masks})
			}
			list.Commands = append(list.Commands, filled(g, edge, color.RGBA{0, 90, 0, 255}))
		}
		c, err := Paint(list, bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	want := page(false, fade)
	if near, far := want.Image.RGBAAt(0, 0).R, want.Image.RGBAAt(199, 149).R; near > 60 || far < 250 {
		t.Fatal("the mask doesn't fade", near, far)
	}
	for name, masks := range map[string][]paint.MaskLayer{"one": {fade}, "first": {solid, fade}, "last": {fade, solid, solid}} {
		if !bytes.Equal(page(true, masks...).Image.Pix, want.Image.Pix) {
			t.Error(name, "differs")
		}
	}
	if !bytes.Equal(page(true, solid, solid).Image.Pix, page(false, solid).Image.Pix) {
		t.Error("solid differs")
	}
}
