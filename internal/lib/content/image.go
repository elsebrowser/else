package content

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"slices"

	"golang.org/x/image/webp"
)

const (
	MaxSVGBytes     = 1 << 20
	MaxImagePixels  = 8_000_000
	MaxShrinkPixels = 32_000_000 // of a picture that is shrunk once decoded
	MaxImageSide    = 8192
	MaxKnownSide    = 65535 // of a picture that is not decoded
)

// Blank has the size of a picture without its pixels, as it is too large for
// the limits, or a video that has yet to load. The page gives it its space.
type Blank struct{ image.Rectangle }

func (Blank) At(x, y int) color.Color { return color.Transparent }

func NewBlank(size image.Point) image.Image {
	return Blank{image.Rectangle{Max: size}}
}

// Shrunk has the size of a large picture, but only as many pixels as the
// window can show.
type Shrunk struct {
	image.Rectangle
	Pixels *image.RGBA
}

func (s Shrunk) At(x, y int) color.Color {
	b := s.Pixels.Rect
	return s.Pixels.At(x*b.Dx()/s.Dx(), y*b.Dy()/s.Dy())
}

// Part returns the pixels for an area of the picture.
func (s Shrunk) Part(r image.Rectangle) image.Rectangle {
	b := s.Pixels.Rect
	return image.Rect(r.Min.X*b.Dx()/s.Dx(), r.Min.Y*b.Dy()/s.Dy(),
		(r.Max.X*b.Dx()+s.Dx()-1)/s.Dx(), (r.Max.Y*b.Dy()+s.Dy()-1)/s.Dy())
}

// Kept returns the size of the pixels that a picture holds.
func Kept(img image.Image) image.Point {
	if s, ok := img.(Shrunk); ok {
		return s.Pixels.Rect.Size()
	}
	return img.Bounds().Size()
}

// Shrinks reports whether a picture is too large to keep whole, but can be shrunk.
func Shrinks(size image.Point) bool {
	return size.X > 0 && size.Y > 0 && size.X <= MaxImageSide && size.Y <= MaxImageSide &&
		size.X*size.Y > MaxImagePixels && size.X*size.Y <= MaxShrinkPixels
}

// ShrunkSize is the pixel reservation for a large raster at the window width.
func ShrunkSize(size image.Point, width int) image.Point {
	scale := min(1, float64(width)/float64(size.X), math.Sqrt(float64(MaxImagePixels)/float64(size.X*size.Y)))
	return image.Pt(int(float64(size.X)*scale), int(float64(size.Y)*scale))
}

// Fits reports whether a picture is within the limits and the pixels left.
func Fits(size image.Point, remaining int) bool {
	return size.X > 0 && size.Y > 0 && size.X <= MaxImageSide && size.Y <= MaxImageSide &&
		size.X <= min(remaining, MaxImagePixels)/size.Y
}

// NativeImages is installed once at startup by the engine, supervisor or its renderer proxy.
// Decode takes the pixels left, and the width to shrink a large picture to.
var NativeImages ImageDecoder

type ImageDecoder interface {
	Formats() []string
	Decode(ctx context.Context, doc *Document, pixels, width int) image.Image
}

// DecodeNative runs only after the caller has checked request policy. The
// original page's budget never authorizes pixels in a later document.
func (doc *Document) DecodeNative(ctx context.Context, pixels, width int) image.Image {
	return doc.DecodeWith(ctx, NativeImages, pixels, width)
}

func (doc *Document) DecodeWith(ctx context.Context, decoder ImageDecoder, pixels, width int) image.Image {
	if doc.Decoded != nil {
		if img := doc.Decoded.Lookup(width); img != nil && Fits(Kept(img), pixels) {
			return img
		}
	}
	img := decoder.Decode(ctx, doc, pixels, width)
	if doc.Decoded != nil && img != nil && ctx.Err() == nil && Fits(Kept(img), pixels) {
		doc.Decoded.Store(width, img)
	}
	return img
}

func NativeImage(media string) bool {
	// These formats have a built-in decoder even when a native worker
	// can help with resizing or caching.
	return media != "image/svg+xml" && !Raster(media) && NativeImages != nil && slices.Contains(NativeImages.Formats(), media)
}

// Raster formats can also be decoded in the renderer if the Mac helper
// declines a picture.
func Raster(media string) bool {
	return media == "image/jpeg" || media == "image/png" || media == "image/webp"
}

// RasterSize checks the declared format and dimensions without allocating
// the pixel buffer. Use the same check on the response stream and at decode.
// It returns the size of a picture that does not fit, or zero if it has none.
// A picture over MaxImagePixels passes if it can be shrunk.
func RasterSize(r io.Reader, media string, remaining int) (image.Point, bool) {
	var cfg image.Config
	var err error
	switch media {
	case "image/png":
		cfg, err = png.DecodeConfig(r)
	case "image/webp":
		cfg, err = webp.DecodeConfig(r)
	case "image/jpeg":
		cfg, err = jpeg.DecodeConfig(r)
	default:
		return image.Point{}, false
	}
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxKnownSide || cfg.Height > MaxKnownSide {
		return image.Point{}, false
	}
	size := image.Pt(cfg.Width, cfg.Height)
	return size, Shrinks(size) && remaining > 0 || Fits(size, remaining)
}
