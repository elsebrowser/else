package bitmap

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/gif"
	"math"

	"github.com/elsebrowser/else/internal/lib/content"

	xdraw "golang.org/x/image/draw"
)

// Reserve returns the size of a picture and the size to keep it at.
func Reserve(doc *content.Document, remaining *int, width int) (size, kept image.Point, ok bool) {
	size, ok = content.RasterSize(bytes.NewReader(doc.Body), doc.MediaType, min(*remaining, content.MaxImagePixels))
	kept = size
	if ok && content.Shrinks(size) {
		kept = content.ShrunkSize(size, width)
		ok = content.Fits(kept, *remaining)
	}
	if ok {
		*remaining -= kept.X * kept.Y
	}
	return size, kept, ok
}

// DecodeGIF renders the first frame on the logical screen, including its
// offset. Check the canvas before allocating pixels and never decode later frames.
func DecodeGIF(body []byte, pixels, width int) image.Image {
	cfg, err := gif.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return nil
	}
	size := image.Pt(cfg.Width, cfg.Height)
	kept := size
	if content.Shrinks(size) {
		kept = content.ShrunkSize(size, width)
	}
	if !content.Fits(kept, pixels) {
		return content.NewBlank(size)
	}
	frame, err := gif.Decode(bytes.NewReader(body))
	if err != nil || frame.Bounds().Empty() {
		return nil
	}
	canvas := image.Rectangle{Max: size}
	if frame.Bounds() != canvas {
		img := image.NewRGBA(canvas)
		draw.Draw(img, frame.Bounds(), frame, frame.Bounds().Min, draw.Src)
		frame = img
	}
	return shrink(frame, kept)
}

func shrink(img image.Image, size image.Point) image.Image {
	if img == nil || img.Bounds().Size() == size {
		return img
	}
	natural := image.Rectangle{Max: img.Bounds().Size()}
	for {
		// Each pixel samples four, so halve the picture until that is enough.
		next, last := img.Bounds().Size().Add(image.Pt(1, 1)).Div(2), false
		if next.X <= size.X || next.Y <= size.Y {
			next, last = size, true
		}
		small := image.NewRGBA(image.Rectangle{Max: next})
		xdraw.ApproxBiLinear.Scale(small, small.Rect, img, img.Bounds(), xdraw.Src, nil)
		if img = small; last {
			return content.Shrunk{Rectangle: natural, Pixels: small}
		}
	}
}

// Decode reuses a cached image or decodes the dimensions chosen by Reserve.
func Decode(ctx context.Context, doc *content.Document, size, kept image.Point, width int) image.Image {
	// Reserve already charged this page for the pixels.
	if doc.Decoded != nil {
		if img := doc.Decoded.Lookup(width); img != nil && img.Bounds().Size() == size && content.Kept(img) == kept {
			return img
		}
	}
	img := readRaster(ctx, doc, size, kept, width)
	if doc.Decoded != nil && img != nil && ctx.Err() == nil {
		doc.Decoded.Store(width, img)
	}
	return img
}

func readRaster(ctx context.Context, doc *content.Document, size, kept image.Point, width int) image.Image {
	if size != kept && doc.MediaType == "image/jpeg" && content.NativeImages != nil {
		if img := content.NativeImages.Decode(ctx, doc, kept.X*kept.Y, width); img != nil {
			return img
		}
		if ctx.Err() != nil {
			return nil
		}
	}
	img, format, err := image.Decode(bytes.NewReader(doc.Body))
	if err != nil || img.Bounds().Size() != size {
		return nil
	}
	if format == "webp" {
		widen(img)
	}
	return shrink(img, kept)
}

// widen stretches the colours of a lossy WebP to the range that Go expects of
// YCbCr. The file has 16 to 235 for brightness and 16 to 240 for colour, and
// the decoder leaves them so, which makes white grey and black pale.
func widen(img image.Image) {
	var m *image.YCbCr
	switch img := img.(type) {
	case *image.YCbCr:
		m = img
	case *image.NYCbCrA:
		m = &img.YCbCr
	default:
		return
	}
	var bright, colour [256]uint8
	for i := range bright {
		bright[i] = uint8(min(max(math.Round(float64(i-16)*255/219), 0), 255))
		colour[i] = uint8(min(max(math.Round(128+float64(i-128)*255/224), 0), 255))
	}
	for i, v := range m.Y {
		m.Y[i] = bright[v]
	}
	for i, v := range m.Cb {
		m.Cb[i] = colour[v]
	}
	for i, v := range m.Cr {
		m.Cr[i] = colour[v]
	}
}
