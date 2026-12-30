package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestFillAndPNG(t *testing.T) {
	c := New(4, 3)
	c.Fill(image.Rect(-1, -1, 2, 2), color.RGBA{B: 255, A: 255})
	c.Fill(image.Rect(1, 1, 4, 3), color.NRGBA{R: 255, A: 128})
	var buf bytes.Buffer
	if err := c.PNG(&buf); err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != image.Rect(0, 0, 4, 3) {
		t.Fatal(got.Bounds())
	}
	for pt, want := range map[image.Point]color.RGBA{
		{0, 0}: {B: 255, A: 255},
		{1, 1}: {R: 128, B: 127, A: 255},
		{3, 2}: {R: 128, A: 128},
		{2, 0}: {},
	} {
		if actual := color.RGBAModel.Convert(got.At(pt.X, pt.Y)); actual != want {
			t.Errorf("%v: got %v, want %v", pt, actual, want)
		}
	}
}
