package pixeldiff

import (
	"image"
	"testing"
)

func TestDifference(t *testing.T) {
	a, b := image.NewRGBA(image.Rect(0, 0, 2, 2)), image.NewRGBA(image.Rect(0, 0, 2, 2))
	b.Pix[0], b.Pix[5] = 3, 9
	if largest, pixels := Difference(a, b); largest != 9 || pixels != 2 {
		t.Error(largest, pixels)
	}
}

func TestDifferenceClippedRows(t *testing.T) {
	rect := image.Rect(1, 1, 4, 5)
	a := image.NewRGBA(image.Rect(0, 0, 6, 5)).SubImage(rect).(*image.RGBA)
	b := image.NewRGBA(image.Rect(0, 0, 7, 5)).SubImage(rect).(*image.RGBA)
	a.Pix[12] = 255 // Outside the selected columns.
	if d, n := Difference(a, b); d != 0 || n != 0 {
		t.Fatal(d, n)
	}
	a.Pix[0], a.Pix[1] = 9, 13
	b.Pix[b.PixOffset(3, 4)+3] = 200
	if d, n := Difference(a, b); d != 200 || n != 2 {
		t.Fatal(d, n)
	}
}

// A line drawn heavier differs only at its edge, and a patch of another
// colour differs in its middle, where nothing beside it is the other colour.
func TestEdges(t *testing.T) {
	white := func() *image.RGBA {
		m := image.NewRGBA(image.Rect(0, 0, 6, 6))
		for i := range m.Pix {
			m.Pix[i] = 255
		}
		return m
	}
	ink := func(m *image.RGBA, x, y int, v byte) {
		copy(m.Pix[y*m.Stride+4*x:], []byte{v, v, v, 255})
	}
	a, b := white(), white()
	for y := range 6 {
		ink(a, 2, y, 0)
		ink(b, 2, y, 0)
		ink(b, 3, y, 130) // heavier on one side
	}
	if !Edges(a, b) {
		t.Error("a heavier line is not at an edge")
	}
	c := white()
	for y := 1; y < 5; y++ {
		for x := 1; x < 5; x++ {
			ink(c, x, y, 130)
		}
	}
	if Edges(white(), c) {
		t.Error("a patch of another colour is at an edge")
	}
}
