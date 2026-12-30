package bitmap

import (
	"image"
	"image/color"
	"testing"
)

func TestWidenWebP(t *testing.T) {
	m := image.NewNYCbCrA(image.Rect(0, 0, 4, 1), image.YCbCrSubsampleRatio444)
	// White, black, the red of BT.601, and a value below black.
	copy(m.Y, []byte{235, 16, 81, 4})
	copy(m.Cb, []byte{128, 128, 90, 128})
	copy(m.Cr, []byte{128, 128, 240, 128})
	copy(m.A, []byte{255, 255, 255, 255})
	widen(m)
	for x, want := range []color.RGBA{{255, 255, 255, 255}, {0, 0, 0, 255}, {255, 0, 0, 255}, {0, 0, 0, 255}} {
		got := color.RGBAModel.Convert(m.At(x, 0)).(color.RGBA)
		for _, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B)} {
			if d < -2 || d > 2 {
				t.Errorf("%d: %v, want %v", x, got, want)
				break
			}
		}
	}
}
