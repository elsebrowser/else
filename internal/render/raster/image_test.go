package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"golang.org/x/image/draw"
)

func TestDrawImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(7, 5, 9, 6))
	src.Set(7, 5, color.RGBA{R: 255, A: 255})
	src.Set(8, 5, color.RGBA{B: 255, A: 255})
	c := New(5, 4)
	c.Fill(c.Image.Bounds(), color.White)
	c.DrawImage(image.Rect(0, 1, 5, 3), src)
	if c.Image.RGBAAt(0, 1).R != 255 || c.Image.RGBAAt(4, 2).B != 255 {
		t.Fatal("lost source edges")
	}
	mid := c.Image.RGBAAt(2, 1)
	if mid.R < 126 || mid.R > 129 || mid.B < 126 || mid.B > 129 || mid.G != 0 {
		t.Errorf("expected blended centre: %v", mid)
	}
	c.DrawImage(image.Rect(-3, 2, 2, 4), src)
	if c.Image.RGBAAt(1, 3).B != 255 || c.Image.RGBAAt(1, 3).R != 0 {
		t.Fatal("clipping shifted source")
	}
	c.DrawImage(c.Image.Bounds(), image.NewRGBA(image.Rect(0, 0, 1, 1)))
	if c.Image.RGBAAt(2, 1) != mid || c.Image.RGBAAt(4, 3) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("transparent source changed destination")
	}
}

func TestVectorSamplingAtDeviceSize(t *testing.T) {
	data := []byte(`<svg width="80" height="80"><rect width="40" height="80" fill="red"/></svg>`)
	budget := 80 * 80
	v := svg.DecodeImage(data, &budget, budget)
	var cache vectorCache
	for _, size := range []int{10, 20, 10} {
		img, src := cache.sample(v, v.Bounds(), svg.Drawing{Pixels: image.Pt(size, size)})
		if src != image.Rect(0, 0, size, size) || src != img.Bounds() {
			t.Fatal(src)
		}
		_, _, _, left := img.At(size/2-1, 1).RGBA()
		_, _, _, right := img.At(size/2, 1).RGBA()
		if left != 65535 || right != 0 {
			t.Fatal("blurred aligned edge", left, right)
		}
	}
	if cache.pixels != 500 || len(cache.images) != 2 {
		t.Fatal(cache)
	}
	crop := image.Rect(0, 0, 40, 80)
	img, src := cache.sample(v, crop, svg.Drawing{Pixels: image.Pt(10, 10)})
	if img.Bounds() != v.Bounds() || src != crop {
		t.Fatal("lost crop", src)
	}
}

func TestImageAtNaturalSize(t *testing.T) {
	src := image.NewRGBA(image.Rect(5, 7, 13, 14))
	for y := 7; y < 14; y++ {
		for x := 5; x < 13; x++ {
			src.SetRGBA(x, y, color.RGBA{R: byte(x), G: byte(y), A: 255})
		}
	}
	source := image.Rect(6, 8, 12, 13)
	dst := image.Rect(-2, 1, 4, 6)
	c := New(5, 5)
	c.drawImage(dst, src, source, nil, false)
	if got := c.Image.RGBAAt(0, 1); got != src.RGBAAt(8, 8) || c.Image.RGBAAt(3, 4) != src.RGBAAt(11, 11) || c.Image.RGBAAt(4, 4).A != 0 {
		t.Fatal("incorrect clipped source", got)
	}
	c.Fill(c.Image.Bounds(), color.White)
	c.drawImage(dst, src, source, image.NewAlpha(c.Image.Bounds()), false)
	if c.Image.RGBAAt(0, 1) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("ignored destination mask")
	}
	src.SetRGBA(8, 8, color.RGBA{})
	src.SetRGBA(9, 8, color.RGBA{R: 120, A: 128})
	c.drawImage(dst, src, source, nil, false)
	if c.Image.RGBAAt(0, 1) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("transparent pixel replaced background")
	}
	if got := c.Image.RGBAAt(1, 1); got != (color.RGBA{247, 127, 127, 255}) {
		t.Fatal("incorrect alpha blend", got)
	}
}

func BenchmarkNaturalSizeImage(b *testing.B) {
	c := New(1280, 900)
	src := New(1280, 900)
	src.Fill(src.Image.Bounds(), color.White)
	b.ReportAllocs()
	for b.Loop() {
		c.DrawImage(c.Image.Bounds(), src.Image)
	}
}

func BenchmarkScaledImage(b *testing.B) {
	bench := func(b *testing.B, src image.Image, w, h int) {
		c := New(w, h)
		b.ReportAllocs()
		for b.Loop() {
			c.DrawImage(c.Image.Bounds(), src)
		}
	}
	b.Run("RGBA", func(b *testing.B) {
		src := New(1280, 900)
		src.Fill(src.Image.Bounds(), color.White)
		bench(b, src.Image, 640, 450)
	})
	b.Run("NRGBA", func(b *testing.B) {
		bench(b, image.NewNRGBA(image.Rect(0, 0, 600, 412)), 300, 206)
	})
	b.Run("NYCbCrA", func(b *testing.B) {
		bench(b, image.NewNYCbCrA(image.Rect(0, 0, 600, 412), image.YCbCrSubsampleRatio420), 300, 206)
	})
	b.Run("JPEG", func(b *testing.B) {
		// A photograph-sized JPEG, made here so the benchmark needs no file.
		photo := image.NewRGBA(image.Rect(0, 0, 600, 412))
		for i := range photo.Pix {
			photo.Pix[i] = byte(i * 7 >> (i & 3))
		}
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, photo, nil); err != nil {
			b.Fatal(err)
		}
		src, err := jpeg.Decode(&encoded)
		if err != nil {
			b.Fatal(err)
		}
		bench(b, src, 300, 206)
	})
}

// Scaling part of a picture gives the pixels that scaling it whole would.
func TestScaleMatchesLibrary(t *testing.T) {
	bounds := image.Rect(3, 2, 43, 33)
	rgba, nrgba := image.NewRGBA(bounds), image.NewNRGBA(bounds)
	ycc := image.NewYCbCr(bounds, image.YCbCrSubsampleRatio420)
	for i := range nrgba.Pix {
		nrgba.Pix[i] = byte(i * i * 7)
	}
	draw.Draw(rgba, bounds, nrgba, bounds.Min, draw.Src)
	for i := range ycc.Y {
		ycc.Y[i] = byte(i * 13)
	}
	for i := range ycc.Cb {
		ycc.Cb[i], ycc.Cr[i] = byte(i*31), byte(i*17)
	}
	alpha := image.NewNYCbCrA(bounds, image.YCbCrSubsampleRatio420)
	alpha.YCbCr = *ycc
	for i := range alpha.A {
		alpha.A[i] = byte(i * 29)
	}
	mask := image.NewAlpha(image.Rect(0, 0, 20, 16))
	for i := range mask.Pix {
		mask.Pix[i] = byte(i * 3)
	}
	for name, src := range map[string]image.Image{"RGBA": rgba, "NRGBA": nrgba, "YCbCr": ycc, "NYCbCrA": alpha} {
		for _, dst := range []image.Rectangle{
			image.Rect(0, 0, 20, 16), image.Rect(-30, -50, 90, 70), image.Rect(-3, 2, 9, 11),
			image.Rect(4, -100, 7, 100), image.Rect(-100, 5, 100, 8), image.Rect(19, 15, 60, 47),
		} {
			for _, part := range []image.Rectangle{bounds, image.Rect(10, 7, 31, 18), image.Rect(5, 5, 6, 6), image.Rect(0, 0, 50, 40)} {
				for _, m := range []*image.Alpha{nil, mask} {
					got, want := New(20, 16), New(20, 16)
					got.Fill(got.Image.Rect, color.RGBA{10, 90, 200, 255})
					want.Fill(want.Image.Rect, color.RGBA{10, 90, 200, 255})
					got.scale(dst, src, part, m, false)
					var opts *draw.Options
					if m != nil {
						opts = &draw.Options{DstMask: m}
					}
					draw.BiLinear.Scale(want.Image, dst, src, part, draw.Over, opts)
					if !bytes.Equal(got.Image.Pix, want.Image.Pix) {
						t.Errorf("%s from %v to %v, masked %v: differs", name, part, dst, m != nil)
					}
				}
			}
		}
	}
}

// A tile that shows a little of a large picture needs little memory.
func TestScaleTileMemory(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1816, 2165))
	c := New(512, 512)
	result := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			c.DrawImage(image.Rect(-200, -300, 708, 852), src)
		}
	})
	if size := result.AllocedBytesPerOp(); size > 1<<20 {
		t.Errorf("used %d bytes", size)
	}
}

func TestVectorBackgroundIsRedrawn(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 1"><rect width="1" height="1" fill="red"/></svg>`)
	budget := 1 << 20
	v := svg.DecodeImage(data, &budget, budget)
	size := image.Pt(1200, 600)
	for name, pattern := range map[string]*paint.Pattern{"once": nil, "repeated": {Repeat: [2]bool{true, false}}} {
		c := New(size.X, size.Y)
		var p Painter
		p.command(t.Context(), c, paint.Command{Bounds: image.Rectangle{Max: size}, Image: v, ImageSize: size, Pattern: pattern}, c.Image.Rect, image.Point{}, 1)
		if left, right := c.Image.RGBAAt(599, 300), c.Image.RGBAAt(600, 300); left != (color.RGBA{255, 0, 0, 255}) || right == left {
			t.Error(name, "has a blurred edge", left, right)
		}
	}
}

// A pixelated picture is enlarged in blocks of the colours that it has.
func TestPixelated(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	src.SetRGBA(1, 0, color.RGBA{B: 255, A: 255})
	c := New(6, 2)
	c.drawImage(c.Image.Bounds(), src, src.Bounds(), nil, true)
	for x := range 6 {
		if got, want := c.Image.RGBAAt(x, 1), src.RGBAAt(x/3, 0); got != want {
			t.Errorf("at %d: %v, want %v", x, got, want)
		}
	}
}
