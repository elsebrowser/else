package raster

import (
	"image"

	"github.com/elsebrowser/else/internal/render/paint"
)

// Rasterize at most one visible period. Even a 1px tile needs only one
// layout command and the phase stays anchored when repainting a subregion.
func (c *Canvas) pattern(dst image.Rectangle, cmd paint.Command, origin, size, gap image.Point) {
	region := dst.Intersect(c.Image.Bounds())
	if region.Empty() || size.X <= 0 || size.Y <= 0 {
		return
	}
	step := size.Add(gap)
	period := image.Pt(min(region.Dx(), step.X), min(region.Dy(), step.Y))
	tile := New(period.X, period.Y)
	offset := origin.Sub(region.Min)
	phase := func(d, n int) int { return (d%n - n) % n }
	if cmd.Pattern.Repeat[0] {
		offset.X = phase(offset.X, step.X)
	}
	if cmd.Pattern.Repeat[1] {
		offset.Y = phase(offset.Y, step.Y)
	}
	for y := offset.Y; y < period.Y; y += step.Y {
		for x := offset.X; x < period.X; x += step.X {
			r := image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x+size.X, y+size.Y)}
			if cmd.Gradient != nil {
				tile.gradient(r, cmd.Gradient)
			} else {
				tile.drawImage(r, cmd.Image, cmd.Image.Bounds(), nil, cmd.Pixelated)
			}
			if !cmd.Pattern.Repeat[0] {
				break
			}
		}
		if !cmd.Pattern.Repeat[1] {
			break
		}
	}
	// Blend premultiplied tile pixels directly into the destination.
	for y := region.Min.Y; y < region.Max.Y; y++ {
		row := tile.Image.Pix[(y-region.Min.Y)%period.Y*tile.Image.Stride:]
		drawRow := c.Image.Pix[c.Image.PixOffset(region.Min.X, y):][:4*region.Dx()]
		for x := 0; x < len(drawRow); x += 4 {
			i := x % (4 * period.X)
			alpha := uint32(255 - row[i+3])
			for k := range 4 {
				drawRow[x+k] = row[i+k] + uint8(uint32(drawRow[x+k])*alpha/255)
			}
		}
	}
}
