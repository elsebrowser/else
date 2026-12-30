package pixeldiff

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
)

// Tolerance is how far a colour channel may be from Chrome's, out of 255, for
// a pixel to match.
const Tolerance = 35

// The caller owns the painted page and can composite fixed layers directly
// onto it. Only short or translucent pages need a fresh white background.
func Viewport(page *image.RGBA, pixels image.Rectangle) *image.RGBA {
	if page.Bounds() == pixels && page.Opaque() {
		return page
	}
	img := image.NewRGBA(pixels)
	draw.Draw(img, pixels, image.White, image.Point{}, draw.Src)
	draw.Draw(img, pixels, page, page.Rect.Min, draw.Over)
	return img
}

// Ignore small channel changes. Text rasterisation and shifted content can
// still affect many pixels, so the result is a review aid, never a pass mark.
func ChannelsChanged(r, g, bl, u, v, w uint32) bool {
	return max(max(r, u)-min(r, u), max(g, v)-min(g, v), max(bl, w)-min(bl, w)) > Tolerance*257
}

// Read screenshot pixels without boxing a color.Color for every sample.
func RGB(img image.Image, x, y int) (r, g, b uint32) {
	switch m := img.(type) {
	case *image.RGBA:
		r, g, b, _ = m.RGBAAt(x, y).RGBA()
	case *image.NRGBA:
		r, g, b, _ = m.NRGBAAt(x, y).RGBA()
	default:
		r, g, b, _ = img.At(x, y).RGBA()
	}
	return
}

// Opaque PNGs can use their decoded bytes directly, even when the
// encoder included a redundant alpha channel.
func rgbaPixels(img image.Image) *image.RGBA {
	switch m := img.(type) {
	case *image.RGBA:
		return m
	case *image.NRGBA:
		if m.Opaque() {
			return &image.RGBA{Pix: m.Pix, Stride: m.Stride, Rect: m.Rect}
		}
	}
	return nil
}

// Score matching runs in one comparison and keep the Tolerance in bytes.
func changedPixels(a, b []byte) int {
	changed := 0
	for len(a) > 0 {
		n := min(128, len(a))
		if !bytes.Equal(a[:n], b[:n]) {
			for i := 0; i < n; i += 4 {
				if max(a[i], b[i])-min(a[i], b[i]) > Tolerance ||
					max(a[i+1], b[i+1])-min(a[i+1], b[i+1]) > Tolerance ||
					max(a[i+2], b[i+2])-min(a[i+2], b[i+2]) > Tolerance {
					changed++
				}
			}
		}
		a, b = a[n:], b[n:]
	}
	return changed
}

// Pass nil for diff when only the percentage is needed.
func Percent(a, b image.Image, diff *image.RGBA) float64 {
	bounds := a.Bounds()
	left, right := rgbaPixels(a), rgbaPixels(b)
	changed := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		// Respect each image’s stride and expand bytes to the 16-bit range of Color.RGBA.
		var src, ref []byte
		if left != nil && right != nil && bounds == right.Bounds() {
			src = left.Pix[left.PixOffset(bounds.Min.X, y):]
			ref = right.Pix[right.PixOffset(bounds.Min.X, y):]
			if diff == nil {
				n := bounds.Dx() * 4
				changed += changedPixels(src[:n], ref[:n])
				continue
			}
		}
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			var r, g, bl, u, v, w uint32
			if src != nil {
				i := 4 * (x - bounds.Min.X)
				r, g, bl = uint32(src[i])*257, uint32(src[i+1])*257, uint32(src[i+2])*257
				u, v, w = uint32(ref[i])*257, uint32(ref[i+1])*257, uint32(ref[i+2])*257
			} else {
				r, g, bl = RGB(a, x, y)
				u, v, w = RGB(b, x, y)
			}
			if ChannelsChanged(r, g, bl, u, v, w) {
				changed++
				if diff != nil {
					diff.SetRGBA(x, y, color.RGBA{232, 55, 78, 255})
				}
			} else if diff != nil {
				gray := uint8(215 + (r+g+bl)*40/(3*65535))
				diff.SetRGBA(x, y, color.RGBA{gray, gray, gray, 255})
			}
		}
	}
	return 100 * float64(changed) / float64(bounds.Dx()*bounds.Dy())
}
