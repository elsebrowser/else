package raster

import (
	"image"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/image/draw"
)

// DrawImage scales the entire source into rect and composites it over the canvas.
func (c *Canvas) DrawImage(rect image.Rectangle, src image.Image) {
	c.drawImage(rect, src, src.Bounds(), nil, false)
}

// drawImage takes the nearest pixel of the source for each, if nearest is set.
func (c *Canvas) drawImage(rect image.Rectangle, src image.Image, source image.Rectangle, mask *image.Alpha, nearest bool) {
	if source.Empty() {
		source = src.Bounds()
	}
	if large, ok := src.(content.Shrunk); ok {
		src, source = large.Pixels, large.Part(source)
	}
	// A 1:1 composite needs no filter buffer. Check only the pixels
	// this tile will read, even when the source spans the entire page.
	if rgba, ok := src.(*image.RGBA); ok && mask == nil && rect.Size() == source.Size() && source.In(rgba.Rect) {
		visible := rect.Intersect(c.Image.Bounds())
		if visible.Empty() {
			return
		}
		part := visible.Add(source.Min.Sub(rect.Min))
		if part != rgba.Rect {
			rgba = rgba.SubImage(part).(*image.RGBA)
		}
		op := draw.Over
		if rgba.Opaque() {
			op = draw.Src
		}
		draw.Draw(c.Image, visible, rgba, part.Min, op)
		return
	}
	c.scale(rect, src, source, mask, nearest)
}

type vectorKey struct {
	image *svg.Scalable
	as    svg.Drawing
}

// Bound both vector decoding work and additional rasters per display list.
// Cache unsuccessful attempts too, so partial repaints never retry them.
type vectorCache struct {
	images map[vectorKey]*image.RGBA
	pixels int
}

// drawing is how to draw the picture of a command with a number of pixels.
func drawing(cmd *paint.Command, pixels image.Point, factor float64) svg.Drawing {
	as := svg.Drawing{Dark: cmd.DarkImage, Pixels: pixels}
	if cmd.Exact != nil {
		as.Exact, as.Scale = *cmd.Exact, factor
	}
	return as
}

func (c *vectorCache) sample(img image.Image, src image.Rectangle, as svg.Drawing) (image.Image, image.Rectangle) {
	v, ok := img.(*svg.Scalable)
	if !ok {
		return img, src
	}
	b, size := v.Bounds(), as.Pixels
	if !as.Dark && size == b.Size() && as.Exact == [2]float64{} || !src.Empty() && src != b || size.X <= 0 || size.Y <= 0 || size.X > 4096 || size.Y > 4096 {
		return v.RGBA, src
	}
	r := c.draw(v, as)
	if r != nil {
		return r, r.Bounds()
	}
	return v.RGBA, src
}

func (c *vectorCache) draw(v *svg.Scalable, as svg.Drawing) *image.RGBA {
	key, size := vectorKey{v, as}, as.Pixels
	r, found := c.images[key]
	if !found && len(c.images) < 32 && fitsPixels(size, (1<<22)-c.pixels) {
		if c.images == nil {
			c.images = make(map[vectorKey]*image.RGBA)
		}
		r = v.Draw(as)
		c.images[key] = r
		if r != nil {
			c.pixels += size.X * size.Y
		}
	}
	return r
}
