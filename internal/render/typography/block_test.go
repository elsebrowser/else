package typography

import (
	"testing"

	"golang.org/x/image/math/fixed"
)

// A solid block drawn at a fraction of a pixel still has hard edges.
func TestBlocksFillWholePixels(t *testing.T) {
	f := Faces{}
	defer f.Close()
	face := f.Face(Style{Size: 20, Mono: true})
	rect, mask, at, _, ok := face.Glyph(fixed.Point26_6{X: 10*64 + 21, Y: 30*64 + 13}, '█')
	if !ok || rect.Dx() < 3 || rect.Dy() < 3 {
		t.Skip("the font has no full block")
	}
	for y := range rect.Dy() {
		for x := range rect.Dx() {
			if _, _, _, a := mask.At(at.X+x, at.Y+y).RGBA(); a != 0xffff {
				t.Fatalf("alpha %x at %d,%d of %v", a, x, y, rect)
			}
		}
	}
}
