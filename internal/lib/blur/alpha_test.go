package blur

import (
	"image"
	"math"
	"testing"
)

// A blurred step has a known Gaussian profile. Integrate to each pixel
// centre and allow for quantisation and the finite number of box passes.
func TestGaussianEdge(t *testing.T) {
	for _, sigma := range []float64{.5, 1, 2.5, 5, 17, 34} {
		k := Gaussian(sigma)
		mid := 2*k.Halo() + 1
		m := image.NewAlpha(image.Rect(0, 0, 2*mid, mid))
		for y := range mid {
			for x := range mid {
				m.Pix[y*m.Stride+x] = 255
			}
		}
		k.Alpha(m)
		maxErr := 0.
		for i := range k.Halo() {
			got := float64(m.AlphaAt(mid+i, mid/2).A)
			want := 127.5 * math.Erfc((float64(i)+.5)/(math.Sqrt2*sigma))
			maxErr = max(maxErr, math.Abs(got-want))
		}

		if maxErr > 3 {
			t.Errorf("sigma %g: maximum edge error %.2f", sigma, maxErr)
		}
	}
}
