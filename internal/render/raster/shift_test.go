package raster

import (
	"image"
	"image/color"
	"math/rand/v2"
	"testing"

	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// shiftSource has noise in one half, and solid and empty areas in the other.
func shiftSource(r image.Rectangle) *image.RGBA {
	img := image.NewRGBA(r)
	random := rand.New(rand.NewPCG(1, 2))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x < r.Min.X+r.Dx()/2 {
				a := random.IntN(256)
				img.SetRGBA(x, y, color.RGBA{uint8(random.IntN(a + 1)), uint8(random.IntN(a + 1)), uint8(a), uint8(a)})
			} else if y < r.Min.Y+r.Dy()/2 {
				img.SetRGBA(x, y, color.RGBA{200, 90, 10, 255})
			}
		}
	}
	return img
}

func TestShiftMatchesTransform(t *testing.T) {
	src := shiftSource(image.Rect(-7, 5, 43, 45))
	for _, by := range [][2]float64{{0, 0}, {3, -4}, {.40625, 0}, {.3, -.375}, {-12.5, 7.5}, {30.75, 20.9}, {-90, 0}} {
		want := image.NewRGBA(image.Rect(-10, -10, 50, 50))
		draw.Draw(want, want.Rect, image.NewUniform(color.RGBA{40, 60, 80, 160}), image.Point{}, draw.Src)
		got := image.NewRGBA(want.Rect)
		copy(got.Pix, want.Pix)
		area := image.Rect(-9, 0, 48, 44)
		m := f64.Aff3{1, 0, by[0], 0, 1, by[1]}
		draw.BiLinear.Transform(want.SubImage(area).(*image.RGBA), m, src, src.Rect, draw.Over, nil)
		shift(got, area, src, by[0], by[1])
		for i := range want.Pix {
			if d := int(want.Pix[i]) - int(got.Pix[i]); d < -1 || d > 1 {
				t.Errorf("moved by %v: byte %d is %d, want %d", by, i, got.Pix[i], want.Pix[i])
				break
			}
		}
	}
}

func BenchmarkShift(b *testing.B) {
	src := shiftSource(image.Rect(0, 0, 1000, 1000))
	dst := image.NewRGBA(src.Rect)
	for b.Loop() {
		shift(dst, dst.Rect, src, .40625, 0)
	}
}

func TestSkewMatchesTransform(t *testing.T) {
	src := shiftSource(image.Rect(0, 0, 50, 40))
	region := image.Rect(5, 7, 47, 39)
	for _, skew := range []float64{-.17, .05, .25} {
		m := affine.Matrix{1, skew, 2.25, 0, 1, 0}
		list := &paint.List{Bounds: src.Rect, Commands: []paint.Command{{Bounds: src.Rect, Image: src, Transform: &m}}}
		got, err := Paint(list, region, 1)
		if err != nil {
			t.Fatal(err)
		}
		want := image.NewRGBA(region)
		// The transform layer includes a transparent border for edge samples.
		padded := image.NewRGBA(src.Rect.Inset(-1))
		draw.Draw(padded, src.Rect, src, src.Rect.Min, draw.Src)
		draw.BiLinear.Transform(want, f64.Aff3(m[:6]), padded, padded.Rect, draw.Over, nil)
		for i, v := range want.Pix {
			if d := int(got.Image.Pix[i]) - int(v); d < -1 || d > 1 {
				t.Fatalf("skew %g byte %d: got %d, want %d", skew, i, got.Image.Pix[i], v)
			}
		}
	}
}
