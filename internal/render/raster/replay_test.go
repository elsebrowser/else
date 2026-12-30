package raster

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"
)

func BenchmarkOffscreenBoxes(b *testing.B) {
	list := &paint.List{Bounds: image.Rect(0, 0, 640, 80000)}
	move := affine.Translate(4, -6)
	box := &paint.Box{Shadows: []paint.Shadow{{Offset: image.Pt(0, 3), Blur: 4}}}
	for i := range 2000 {
		cmd := paint.Command{Bounds: image.Rect(4, 40*i, 200, 40*i+30), Box: box, Colour: color.RGBA{A: 255}}
		if i%4 == 0 {
			cmd.Transform = &move
		}
		list.Commands = append(list.Commands, cmd)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Paint(list, image.Rect(0, 0, 320, 200), 1); err != nil {
			b.Fatal(err)
		}
	}
}

func TestOffscreenBoxInk(t *testing.T) {
	move := affine.Translate(0, 50)
	ink := color.RGBA{R: 255, A: 255}
	shadow := paint.Shadow{Offset: image.Pt(0, 50), Colour: ink}
	list := &paint.List{Bounds: image.Rect(0, 0, 100, 100), Commands: []paint.Command{
		{Bounds: image.Rect(5, 5, 25, 25), Box: &paint.Box{Shadows: []paint.Shadow{shadow}}},
		{Bounds: image.Rect(30, 5, 50, 25), Box: &paint.Box{}, Transform: &move, Colour: ink},
	}}
	for _, scale := range []int{1, 2} {
		full, err := Paint(list, list.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		region := image.Rect(0, 50, 60, 80)
		tile, err := Paint(list, region, scale)
		if err != nil {
			t.Fatal(err)
		}
		CheckTile(t, full, tile, region, scale, "offscreen box")
		for _, x := range []int{15, 40} {
			if got := tile.Image.RGBAAt(x*scale, 15*scale); got != ink {
				t.Errorf("at %d: got %v, want %v", x, got, ink)
			}
		}
	}
}

func BenchmarkClippedBackgrounds(b *testing.B) {
	list := &paint.List{Bounds: image.Rect(0, 0, 640, 480)}
	size := image.Rect(0, 0, 64, 48)
	clip := &paint.ImageClip{Bounds: size, Corners: [4]image.Point{{8, 8}, {8, 8}, {8, 8}, {8, 8}}}
	gradient := &paint.Gradient{Y: 1, Stops: []paint.ColourStop{
		{Colour: color.RGBA{R: 100, A: 128}},
		{Position: 1, Colour: color.RGBA{B: 100, A: 128}},
	}}
	for i := range 100 {
		dst := size.Add(image.Pt(i%10*64, i/10*48))
		list.Commands = append(list.Commands, paint.Command{Bounds: dst, Clip: &list.Bounds, Gradient: gradient, ImageClip: clip})
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Paint(list, list.Bounds, 1); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTransformedBackgroundReuse(t *testing.T) {
	bounds := image.Rect(0, 0, 64, 48)
	move := affine.Translate(2, 3)
	clip := &paint.ImageClip{Bounds: bounds, Corners: [4]image.Point{{8, 8}, {8, 8}, {8, 8}, {8, 8}}}
	ink := color.RGBA{R: 100, A: 128}
	gradient := &paint.Gradient{Y: 1, Stops: []paint.ColourStop{{Colour: ink}, {Position: 1, Colour: ink}}}
	list := &paint.List{Bounds: bounds, Commands: []paint.Command{
		{Bounds: bounds, Clip: &bounds, Transform: &move, ImageClip: clip, Gradient: gradient},
	}}
	var p Painter
	defer p.Close()
	for range 2 {
		c, err := p.Paint(list, bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Image.RGBAAt(20, 20); got != ink {
			t.Fatalf("centre = %v, want %v", got, ink)
		}
		if got := c.Image.RGBAAt(2, 3); got.A != 0 {
			t.Fatalf("rounded corner = %v, want transparent", got)
		}
	}
}
