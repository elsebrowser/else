package raster

import (
	"bytes"
	"image"
	"image/color"
	"math/rand/v2"
	"testing"

	"github.com/elsebrowser/else/internal/lib/blur"
	"github.com/elsebrowser/else/internal/render/paint"
)

// Include mask creation, convolution, clipping and composition, but exclude
// allocation of the destination frame.
func BenchmarkShadow(b *testing.B) {
	for _, tc := range []struct {
		name  string
		w, h  int
		blur  float64
		inset bool
	}{
		{"article", 984, 76, 4, false}, {"article2x", 1968, 152, 8, false},
		{"inset", 984, 76, 4, true}, {"small", 28, 28, 3, false}, {"largeBlur", 256, 160, 60, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			c := boxPainter{New(tc.w+128, tc.h+128), &maskBuffers{}}
			box := image.Rect(64, 64, 64+tc.w, 64+tc.h)
			r := corners{{6, 6}, {6, 6}, {6, 6}, {6, 6}}
			sh := paint.Shadow{Offset: image.Pt(2, 5), Blur: tc.blur, Inset: tc.inset, Colour: color.RGBA{A: 128}}
			b.ReportAllocs()
			for b.Loop() {
				c.shadow(box, r, sh, 1)
			}
		})
	}
}

// Compare every requested pixel to the original, full convolution. Vary
// asymmetric corners, narrow shapes, negative origins and partial tiles.
func TestShadowMaskMatchesFullBlur(t *testing.T) {
	rng := rand.New(rand.NewPCG(12, 34))
	for i := range 240 {
		shape := image.Rect(-20, -15, 1+rng.IntN(360), 1+rng.IntN(210))
		var r corners
		if i%3 != 0 {
			for k := range r {
				r[k] = image.Pt(rng.IntN(45), rng.IntN(39))
			}
		}
		r = r.fit(shape)
		sigma := []float64{0, .5, 1.25, 1.5, 1.75, 2, 3.125, 4, 7, 17}[i%10]
		k := blur.Gaussian(sigma)
		dst := shape.Inset(-k.Halo())
		if i%2 == 1 {
			x, y := dst.Min.X+rng.IntN(dst.Dx()), dst.Min.Y+rng.IntN(dst.Dy())
			dst = image.Rect(x, y, x+1+rng.IntN(dst.Max.X-x), y+1+rng.IntN(dst.Max.Y-y))
		}
		checkShadowMask(t, r, shape, dst, k)
	}
}

// Exercise long straight runs cut by the 1024px shadow tile boundary,
// including a tile entirely inside the straight section.
func TestShadowMaskAcrossTiles(t *testing.T) {
	shape := image.Rect(-27, 4, 2400, 174)
	r := corners{{12, 8}, {25, 11}, {32, 16}, {8, 6}}
	for _, dst := range []image.Rectangle{
		image.Rect(-64, -20, 960, 200), image.Rect(960, -20, 1984, 200), image.Rect(1984, -20, 2440, 200),
		image.Rect(100, 55, 1124, 90),
	} {
		checkShadowMask(t, r, shape, dst, blur.Gaussian(4.25))
	}
}

func checkShadowMask(t *testing.T, r corners, shape, dst image.Rectangle, k blur.Kernel) {
	t.Helper()
	want := new(alphaBuffer).mask(r, shape, dst.Inset(-k.Halo()))
	k.Alpha(want)
	got := new(maskBuffers).shadowMask(r, shape, dst, k)
	for y := dst.Min.Y; y < dst.Max.Y; y++ {
		a, b := got.PixOffset(dst.Min.X, y), want.PixOffset(dst.Min.X, y)
		if !bytes.Equal(got.Pix[a:a+dst.Dx()], want.Pix[b:b+dst.Dx()]) {
			t.Fatalf("halo %d box %v corners %v tile %v row %d", k.Halo(), shape, r, dst, y)
		}
	}
}

func TestOuterShadowSkipsInterior(t *testing.T) {
	box := image.Rect(20, 30, 495, 195)
	r := corners{{17, 12}, {9, 31}, {24, 8}, {18, 15}}
	for _, area := range []image.Rectangle{image.Rect(0, 0, 533, 222), image.Rect(37, 73, 160, 152), image.Rect(5, 24, 255, 75), image.Rect(182, 43, 498, 204)} {
		for _, spread := range []int{-5, 0, 7} {
			for _, sigma := range []float64{0, 1.25, 3, 24} {
				sh := paint.Shadow{Offset: image.Pt(-4, 10), Spread: spread, Blur: sigma * 2, Colour: color.RGBA{R: 89, A: 160}}
				shape := box.Inset(-spread).Add(sh.Offset)
				kernel := blur.Gaussian(sigma)
				region := shape.Inset(-kernel.Halo()).Intersect(area)
				want, got := Canvas{Image: image.NewRGBA(area)}, Canvas{Image: image.NewRGBA(area)}
				boxPainter{&want, &maskBuffers{}}.shadowRegion(box, r, sh, shape, r.expand(spread, box).fit(shape), kernel, region)
				boxPainter{&got, &maskBuffers{}}.shadow(box, r, sh, 1)
				if !bytes.Equal(got.Image.Pix, want.Image.Pix) {
					t.Fatalf("area %v spread %d sigma %g", area, spread, sigma)
				}
			}
		}
	}
}

func TestShadowSpreadRadii(t *testing.T) {
	r := corners{{1, 1}, {25, 25}, {20, 4}, {}}
	got := r.expand(50, image.Rect(0, 0, 50, 50))
	want := corners{{4, 4}, {75, 75}, {59, 15}, {}}
	if got != want {
		t.Fatalf("spread radii %v want %v", got, want)
	}
}
