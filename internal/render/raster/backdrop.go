package raster

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/elsebrowser/else/internal/render/paint"
)

// maxBackdropReach is as far as a backdrop is mirrored past its edges, in
// pixels, as wider blurs leave nothing to see but a colour.
const maxBackdropReach = 768

// Walk filters backwards so an earlier filter also gets the pixels needed
// by later overlapping filters. Each filter mirrors at its own edges.
func (p *Painter) backdropRegion(region image.Rectangle, factor float64) image.Rectangle {
	for i := len(p.filters) - 1; i >= 0; i-- {
		cmd := &p.list.Commands[p.filters[i]]
		r := cmd.Bounds.Intersect(region)
		if r.Empty() {
			continue
		}
		extra := int(math.Ceil(min(maxBackdropReach/factor, cmd.Backdrop.Reach())))
		region = region.Union(r.Inset(-extra).Intersect(cmd.Bounds))
	}
	return region
}

func mirror(x, lo, hi int) int {
	width := hi - lo
	off := (x - lo) % (2 * width)
	if off < 0 {
		off += 2 * width
	}
	return lo + min(off, 2*width-1-off)
}

// backdrop filters what is painted in an area so far. Past the edges of the
// area the filters find its mirror image.
func (c *Canvas) backdrop(ctx context.Context, b image.Rectangle, filter *paint.Backdrop, origin image.Point, factor float64, clip image.Rectangle) {
	area := b.Intersect(c.Image.Bounds())
	if area.Empty() || len(filter.Filters) == 0 {
		return
	}
	// Once sigma spans multiple mirror periods, the remaining variation
	// is below one channel step. Use the mean without a huge kernel.
	flat := len(filter.Filters) == 1 && filter.Filters[0].Shadow == nil && filter.Filters[0].Blur*factor >= 2*float64(max(b.Dx(), b.Dy()))
	pad := int(math.Ceil(min(maxBackdropReach, filter.Reach()*factor)))
	if flat {
		pad = 0
	}
	padded := area.Inset(-pad)
	if !fitsPixels(padded.Size(), maxGroupStorage) {
		return
	}
	over := &Canvas{image.NewRGBA(padded)}
	for y := padded.Min.Y; y < padded.Max.Y; y++ {
		from, to := row(c.Image, area, mirror(y, area.Min.Y, area.Max.Y)), row(over.Image, padded, y)
		for i := range padded.Dx() {
			copy(to[4*i:4*i+4], from[4*mirror(i+padded.Min.X-area.Min.X, 0, area.Dx()):])
		}
	}
	if flat {
		var sum [4]int64
		for i, v := range over.Image.Pix {
			sum[i%4] += int64(v)
		}
		count := int64(area.Dx() * area.Dy())
		avg := func(i int) uint8 { return uint8((sum[i] + count/2) / count) }
		draw.Draw(over.Image, area, image.NewUniform(color.RGBA{avg(0), avg(1), avg(2), avg(3)}), image.Point{}, draw.Src)
	} else {
		over.filter(ctx, filter.Filters, area, origin, factor)
	}
	if ctx.Err() != nil {
		return
	}
	area = area.Intersect(clip)
	if area.Empty() {
		return
	}
	if filter.Corners == (corners{}) {
		draw.Draw(c.Image, area, over.Image, area.Min, draw.Over)
		return
	}
	var r corners
	for i, p := range filter.Corners {
		r[i] = scaledPoint(p, factor)
	}
	coverage := new(alphaBuffer).mask(r.fit(b), b, area)
	draw.DrawMask(c.Image, area, over.Image, area.Min, coverage, area.Min, draw.Over)
}
