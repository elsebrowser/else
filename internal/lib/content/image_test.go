package content

import (
	"image"
	"testing"
)

// Compare the division check with a product that fits in int64 even for
// dimensions larger than the decoder accepts.
func TestImagePixelBudget(t *testing.T) {
	for _, w := range []int{0, 1, 2000, 4000, 8192, 8193, 65535} {
		for _, h := range []int{0, 1, 1000, 2000, 8192, 8193, 65535} {
			for _, left := range []int{0, 1, 7_999_999, 8_000_000, 32_000_000} {
				want := w > 0 && h > 0 && w <= 8192 && h <= 8192 && int64(w)*int64(h) <= int64(min(left, 8_000_000))
				if got := Fits(image.Pt(w, h), left); got != want {
					t.Errorf("Fits(%dx%d, %d) = %t, want %t", w, h, left, got, want)
				}
			}
		}
	}
}
