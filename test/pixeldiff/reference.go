package pixeldiff

import (
	"bytes"
	"image"
)

// Edges reports whether every pixel that differs is at the edge of a shape:
// its colour in one picture is between the colours around it in the other.
// That is so of text drawn heavier, lighter or a fraction of a pixel aside,
// and not of a colour or a place that is wrong, unless what is wrong is
// under four pixels across.
func Edges(a, b *image.RGBA) bool {
	const slack = 16 // one colour drawn over the edge of another
	w, h := a.Rect.Dx(), a.Rect.Dy()
	// within reports whether the pixel of one is among its neighbours in the other.
	within := func(one, other *image.RGBA, x, y int) bool {
		p := one.Pix[y*one.Stride+4*x:]
		lo, hi := [4]int{255, 255, 255, 255}, [4]int{}
		for v := max(0, y-1); v <= min(h-1, y+1); v++ {
			for u := max(0, x-1); u <= min(w-1, x+1); u++ {
				q := other.Pix[v*other.Stride+4*u:]
				for c := range 4 {
					lo[c], hi[c] = min(lo[c], int(q[c])), max(hi[c], int(q[c]))
				}
			}
		}
		for c := range 4 {
			if int(p[c]) < lo[c]-slack || int(p[c]) > hi[c]+slack {
				return false
			}
		}
		return true
	}
	for y := range h {
		left := a.Pix[y*a.Stride : y*a.Stride+4*w]
		right := b.Pix[y*b.Stride : y*b.Stride+4*w]
		if bytes.Equal(left, right) {
			continue
		}
		for x := range w {
			if [4]byte(left[4*x:4*x+4]) != [4]byte(right[4*x:4*x+4]) && !within(a, b, x, y) && !within(b, a, x, y) {
				return false
			}
		}
	}
	return true
}

// Difference returns the largest channel difference and the number of
// pixels that differ.
func Difference(a, b *image.RGBA) (largest, pixels int) {
	// Most matches are exact, and most differences touch only a few rows.
	width := 4 * a.Rect.Dx()
	for y := range a.Rect.Dy() {
		left := a.Pix[y*a.Stride : y*a.Stride+width]
		right := b.Pix[y*b.Stride : y*b.Stride+width]
		if bytes.Equal(left, right) {
			continue
		}
		for i := 0; i < width; i += 4 {
			p, q := [4]byte(left[i:i+4]), [4]byte(right[i:i+4])
			if p == q {
				continue
			}
			pixels++
			for c := range 4 {
				largest = max(largest, int(p[c])-int(q[c]), int(q[c])-int(p[c]))
			}
		}
	}
	return largest, pixels
}
