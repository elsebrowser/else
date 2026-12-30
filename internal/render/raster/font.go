package raster

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/elsebrowser/else/internal/lib/blur"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// Text draws a single run at the specified baseline origin.
func (c *Canvas) Text(x, baseline int, text string, face font.Face, colour color.Color) {
	d := font.Drawer{
		Dst:  c.Image,
		Src:  image.NewUniform(colour),
		Face: face,
		Dot:  fixed.P(x, baseline),
	}
	d.DrawString(text)
}

// textShadow draws a run's shadow. Its glyphs may reach an em outside the box.
func (c *Canvas) textShadow(d font.Drawer, s typography.Style, text string, rtl bool, box image.Rectangle, sh paint.Shadow, scale float64) {
	if sh.Colour.A == 0 {
		return
	}
	offset := scaledPoint(sh.Offset, scale)
	d.Dot = d.Dot.Add(fixed.P(offset.X, offset.Y))
	kernel := blur.Gaussian(min(128, sh.Blur*scale/2))
	halo := kernel.Halo()
	if halo == 0 {
		d.Src = image.NewUniform(sh.Colour)
		typography.DrawString(&d, s, text, rtl)
		return
	}
	ink := box.Add(offset).Inset(-int(math.Ceil(s.Size)))
	area := ink.Inset(-halo).Intersect(c.Image.Bounds())
	if area.Empty() {
		return
	}
	mask := image.NewAlpha(area.Inset(-halo))
	d.Dst, d.Src = mask, image.Opaque
	typography.DrawString(&d, s, text, rtl)
	kernel.Alpha(mask)
	draw.DrawMask(c.Image, area, image.NewUniform(sh.Colour), image.Point{}, mask, area.Min, draw.Over)
}
