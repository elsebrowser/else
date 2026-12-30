package raster

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

func TestAnimatedTileBackground(t *testing.T) {
	var p Painter
	defer p.Close()
	bounds := image.Rect(0, 0, 80, 40)
	tile := image.Rect(20, 10, 60, 40)
	src := shiftSource(bounds)
	for i := range 9 {
		ink := color.RGBA{R: 30, A: 255}
		if i >= 3 {
			ink.G = 230
		}
		scale := 2
		if i >= 6 {
			scale = 1
		}
		list := &paint.List{Bounds: bounds, Commands: []paint.Command{
			{Bounds: bounds, Colour: ink},
			{Bounds: bounds, Image: src},
			{Bounds: image.Rect(20+i, 10, 40+i, 30), Colour: color.RGBA{B: 90, A: 128}},
		}}
		got, err := p.Paint(list, tile, scale)
		if err != nil {
			t.Fatal(err)
		}
		want, err := Paint(list, tile, scale)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Image.Pix, want.Image.Pix) {
			t.Fatalf("stale tile on frame %d", i)
		}
		if i%3 == 2 && p.background.tiles[tile] == nil {
			t.Fatal("no background saved")
		}
		clear(got.Image.Pix)
	}
}
