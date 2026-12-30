package raster

import (
	"context"
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"
)

// maskLayers paints what a mask lets through, of which only the alpha counts.
func (c *Canvas) maskLayers(ctx context.Context, cmd paint.Command, region image.Rectangle, origin image.Point, factor float64, dst image.Rectangle, whole, one *rgbaBuffer) {
	area := dst.Intersect(c.Image.Bounds())
	if area.Empty() {
		return
	}
	cmd.Mask = hiding(cmd)
	p := Painter{oneShot: true, list: &paint.List{}}
	layer := func(target *Canvas, layer paint.MaskLayer) {
		item := layer.Content
		if item.Image == nil && item.Gradient == nil || item.Bounds.Empty() {
			return
		}
		item.Bounds = item.Bounds.Add(cmd.Bounds.Min)
		if item.Clip != nil {
			clip := item.Clip.Add(cmd.Bounds.Min)
			item.Clip = &clip
		}
		p.place(ctx, target, &item, region, origin, factor)
		if layer.Luminance {
			// RGBA is premultiplied, so these channels already include alpha.
			for y := area.Min.Y; y < area.Max.Y; y++ {
				pix := row(target.Image, area, y)
				for i := 0; i < len(pix); i += 4 {
					pix[i+3] = uint8((2125*int(pix[i]) + 7154*int(pix[i+1]) + 721*int(pix[i+2]) + 5000) / 10000)
				}
			}
		}
	}
	all := &Canvas{c.Image.SubImage(area).(*image.RGBA)}
	if len(cmd.Mask) > 1 {
		all = &Canvas{whole.surface(area)}
	}
	layer(all, cmd.Mask[0])
	if len(cmd.Mask) == 1 {
		return
	}
	for _, over := range cmd.Mask[1:] {
		next := &Canvas{one.surface(area)}
		layer(next, over)
		for i := 3; i < len(next.Image.Pix); i += 4 {
			a, b := int(next.Image.Pix[i]), int(all.Image.Pix[i])
			switch over.Composite {
			case "add":
				a = 255*(a+b) - a*b
			case "subtract":
				a *= 255 - b
			case "intersect":
				a *= b
			case "exclude":
				a = 255*(a+b) - 2*a*b
			}
			all.Image.Pix[i] = uint8((a + 127) / 255)
		}
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		out, in := row(c.Image, area, y), row(all.Image, area, y)
		for i := 3; i < len(in); i += 4 {
			a := int(in[i])
			out[i] = uint8(a + (int(out[i])*(255-a)+127)/255)
		}
	}
}

// hiding leaves out the layers of a mask that let everything through, where
// it shows only what all of them do.
func hiding(cmd paint.Command) []paint.MaskLayer {
	for _, over := range cmd.Mask[1:] {
		if over.Composite != "intersect" {
			return cmd.Mask
		}
	}
	box := image.Rectangle{Max: cmd.Bounds.Size()}
	var kept []paint.MaskLayer
	for _, layer := range cmd.Mask {
		c := &layer.Content
		solid := !layer.Luminance && c.Gradient != nil && len(c.Gradient.Stops) > 1 && box.In(c.Bounds) &&
			c.Clip == nil && c.ImageClip == nil && c.Rounds == nil && c.Pattern == nil && c.Transform == nil &&
			!slices.ContainsFunc(c.Gradient.Stops, func(s paint.ColourStop) bool { return s.Colour.A != 255 })
		if !solid {
			kept = append(kept, layer)
		}
	}
	if kept == nil {
		return cmd.Mask[:1]
	}
	return kept
}

// MaskImage composites mask layers at their native CSS size for inline SVG.
// Only the alpha channel of the result is meaningful.
func MaskImage(cmd paint.Command) *image.RGBA {
	b := cmd.Bounds
	c := &Canvas{Image: image.NewRGBA(b)}
	c.maskLayers(context.Background(), cmd, b, image.Point{}, 1, b, new(rgbaBuffer), new(rgbaBuffer))
	return c.Image
}
