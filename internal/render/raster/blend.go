package raster

import (
	"context"
	"image"
	"image/draw"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"
)

// Composite in isolation: the backdrop for the first layer is the element's
// own colour. Bound scratch storage even during full-page PNG exports.
func (c *Canvas) blendLayers(ctx context.Context, cmd paint.Command, region image.Rectangle, origin image.Point, factor float64, dst image.Rectangle, scrollTop int, faces typography.Faces) {
	visible := dst.Intersect(c.Image.Bounds())
	if visible.Empty() {
		return
	}
	for y := visible.Min.Y; y < visible.Max.Y; y += 128 {
		area := visible
		area.Min.Y = y
		area.Max.Y = min(y+128, visible.Max.Y)
		group := &Canvas{image.NewRGBA(area)}
		var src *Canvas
		group.Fill(area, cmd.Colour)
		for _, layer := range cmd.Layers {
			if ctx.Err() != nil {
				return
			}
			item := layer.Content
			base := cmd.Bounds.Min
			if layer.Fixed {
				base = image.Pt(0, scrollTop)
			}
			item.Bounds = item.Bounds.Add(base)
			if item.Clip != nil {
				clip := item.Clip.Add(base)
				item.Clip = &clip
			}
			p := Painter{oneShot: true, faces: faces, list: &paint.List{Commands: []paint.Command{item}}}
			if layer.Mode == "normal" {
				p.replay(ctx, group, region, origin, factor)
				continue
			}
			if src == nil {
				src = &Canvas{image.NewRGBA(area)}
			} else {
				clear(src.Image.Pix)
			}
			p.replay(ctx, src, region, origin, factor)
			colour.BlendPixels(group.Image.Pix, src.Image.Pix, layer.Mode)
		}
		draw.Draw(c.Image, area, group.Image, area.Min, draw.Over)
	}
}
