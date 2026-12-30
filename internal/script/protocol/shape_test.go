package protocol

import (
	"image"
	"image/color"
	"testing"
)

func TestShape(t *testing.T) {
	img := image.NewRGBA(image.Rect(5, 5, 8, 7))
	img.Set(7, 6, color.RGBA{A: 200})
	got := NewShape(img).Image()
	if got == nil || got.Bounds() != image.Rect(0, 0, 3, 2) || got.At(2, 1) != (color.Alpha{A: 200}) || got.At(0, 0) != (color.Alpha{}) {
		t.Fatal(got)
	}
	if s := NewShape(image.NewAlpha(image.Rect(0, 0, 2000, 1000))); len(s.Alpha) > MaxShape || s.Image() == nil {
		t.Fatal(s.Width, s.Height, len(s.Alpha))
	}
	for _, s := range []*Shape{nil, {}, {Width: 2, Height: 2, Alpha: make([]byte, 3)}, {Width: -1, Height: -4, Alpha: make([]byte, 4)}, {Width: 1 << 32, Height: 1 << 32}} {
		if s.Image() != nil {
			t.Error(s)
		}
	}
}
