package raster

import (
	"context"
	"image"
	"image/color"
	"math"

	"github.com/elsebrowser/else/internal/lib/blur"
	"github.com/elsebrowser/else/internal/render/paint"
)

// filter applies filters in turn to a picture, of which only one area has to be right in the end.
func (c *Canvas) filter(ctx context.Context, filters []paint.Filter, shown image.Rectangle, origin image.Point, factor float64) {
	img := c.Image
	for i, f := range filters {
		if ctx.Err() != nil || img.Rect.Empty() {
			return
		}
		switch {
		case f.Colours != nil:
			recolour(img, f.Colours)
		case f.Shadow != nil:
			shadow(img, f, factor)
		default:
			area := img.Rect
			if i == len(filters)-1 {
				area = shown.Intersect(area)
			}
			blur.Region(ctx, img, area, f.Blur*factor, origin)
		}
	}
}

func recolour(img *image.RGBA, m *[4][5]float64) {
	var last, result [4]uint8 // Neighbours are often alike.
	for i := 0; i+3 < len(img.Pix); i += 4 {
		p := img.Pix[i : i+4 : i+4]
		if p[3] == 0 { // No filter adds to alpha.
			continue
		}
		if [4]uint8(p) != last {
			last = [4]uint8(p)
			c := paint.Recolour(m, color.RGBA{p[0], p[1], p[2], p[3]})
			result = [4]uint8{c.R, c.G, c.B, c.A}
		}
		copy(p, result[:])
	}
}

// shadow puts a blurred copy of a picture's shape, in one colour, under it.
func shadow(img *image.RGBA, f paint.Filter, factor float64) {
	move := image.Pt(int(math.Round(float64(f.Shadow.Offset.X)*factor)), int(math.Round(float64(f.Shadow.Offset.Y)*factor)))
	shape := image.NewAlpha(img.Rect)
	from := img.Rect.Intersect(img.Rect.Sub(move))
	for y := from.Min.Y; y < from.Max.Y; y++ {
		src, dst := row(img, from, y), shape.Pix[shape.PixOffset(from.Min.X+move.X, y+move.Y):]
		for i := range from.Dx() {
			dst[i] = src[4*i+3]
		}
	}
	blur.Gaussian(f.Blur * factor).Alpha(shape)
	ink := [4]uint8{f.Shadow.Colour.R, f.Shadow.Colour.G, f.Shadow.Colour.B, f.Shadow.Colour.A}
	for i, a := range shape.Pix {
		if a == 0 {
			continue
		}
		p := img.Pix[4*i : 4*i+4]
		show := int(a) * (255 - int(p[3]))
		for k := range p {
			p[k] += uint8((int(ink[k])*show + 255*255/2) / (255 * 255))
		}
	}
}
