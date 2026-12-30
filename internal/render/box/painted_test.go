package box

import (
	"image"
	"testing"
)

// A frame a fraction wide keeps all its borders, and its padding ends where
// its content is painted (Wikipedia's thumbnails).
func TestPaintedPaddingMeetsItsContent(t *testing.T) {
	pad := units(3.3)
	b := painted(box(units(0.4), 0, units(259.7), units(20.3)), [4]int{1, 1, 1, 1}, [4]unit{pad, pad, pad, pad})
	if b.Bounds != image.Rect(0, 0, 260, 20) || b.Content() != image.Rect(5, 4, 255, 16) {
		t.Errorf("bounds %v, content %v", b.Bounds, b.Content())
	}
}
