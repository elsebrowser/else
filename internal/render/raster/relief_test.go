package raster

import (
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

// The colours are those that Chrome paints.
func TestReliefBorders(t *testing.T) {
	grey := func(v uint8) color.RGBA { return color.RGBA{v, v, v, 255} }
	for _, test := range []struct {
		style  string
		width  int
		colour uint8
		left   []uint8 // from the left edge inwards
		right  uint8   // at the right edge
	}{
		{"inset", 2, 128, []uint8{44, 44, 255}, 212},
		{"outset", 2, 128, []uint8{212, 212, 255}, 44},
		{"groove", 2, 128, []uint8{44, 212, 255}, 212},
		{"ridge", 3, 128, []uint8{212, 128, 44, 255}, 44},
		{"inset", 1, 0, []uint8{84, 255}, 168},
		{"inset", 1, 238, []uint8{154, 255}, 238},
		{"solid", 1, 128, []uint8{128, 255}, 128},
	} {
		c := New(20, 20)
		c.Fill(c.Image.Rect, grey(255))
		w, ink := test.width, grey(test.colour)
		boxPainter{c, &maskBuffers{}}.paintBox(c.Image.Bounds(), paint.Command{Box: &paint.Box{
			Border: [4]int{w, w, w, w}, BorderColour: [4]color.RGBA{ink, ink, ink, ink},
			BorderStyle: [4]string{test.style, test.style, test.style, test.style},
		}}, 1)
		for x, want := range test.left {
			if got := c.Image.RGBAAt(x, 10); got != grey(want) {
				t.Errorf("%s %d: pixel %d is %v, want %d", test.style, w, x, got, want)
			}
		}
		if got := c.Image.RGBAAt(19, 10); got != grey(test.right) {
			t.Errorf("%s %d: right is %v, want %d", test.style, w, got, test.right)
		}
	}
}
