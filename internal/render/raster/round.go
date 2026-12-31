package raster

import (
	"image"
	"math"

	"github.com/elsebrowser/else/internal/render/paint"
)

// saved is a part of a canvas as it was before a command that a round clip
// may cut there.
type saved struct {
	clip *paint.RoundClip
	area image.Rectangle
	pix  []byte
}

// save copies what a command could paint over outside its round clips. Only the
// corners of a clip matter, unless it is transformed.
func (c *Canvas) save(cmd *paint.Command, origin image.Point, factor float64) (parts []saved) {
	b := pageBounds(cmd)
	painted := image.Rectangle{Min: scaledPoint(b.Min, factor), Max: scaledPoint(b.Max, factor)}.Sub(origin).Inset(-1).Intersect(c.Image.Rect)
	keep := func(clip *paint.RoundClip, area image.Rectangle) {
		if area = area.Intersect(painted); area.Empty() {
			return
		}
		pix := make([]byte, 0, 4*area.Dx()*area.Dy())
		for y := area.Min.Y; y < area.Max.Y; y++ {
			pix = append(pix, row(c.Image, area, y)...)
		}
		parts = append(parts, saved{clip, area, pix})
	}
	for clip := cmd.Rounds; clip != nil && !painted.Empty(); clip = clip.Outer {
		if clip.Transform != nil || clip.Lines != nil {
			keep(clip, painted)
			continue
		}
		box, r := roundBox(clip, origin, factor)
		for k, p := range r {
			corner := image.Rectangle{Max: p}.Add(box.Min)
			if k == 1 || k == 2 {
				corner = corner.Add(image.Pt(box.Dx()-p.X, 0))
			}
			if k >= 2 {
				corner = corner.Add(image.Pt(0, box.Dy()-p.Y))
			}
			keep(clip, corner)
		}
	}
	return parts
}

// restore puts back what was saved, as far as it is outside the clips.
func (c *Canvas) restore(parts []saved, scratch *alphaBuffer, origin image.Point, factor float64) {
	for _, part := range parts {
		inside := scratch.round(part.clip, part.area, origin, factor)
		before := part.pix
		for y := part.area.Min.Y; y < part.area.Max.Y; y++ {
			out, shares := row(c.Image, part.area, y), inside.Pix[(y-part.area.Min.Y)*inside.Stride:]
			for i := range out {
				if in := int(shares[i/4]); in < 255 {
					out[i] = uint8((int(out[i])*in + int(before[i])*(255-in) + 127) / 255)
				}
			}
			before = before[len(out):]
		}
	}
}

// roundBox is the box of a clip that isn't transformed, in pixels.
func roundBox(clip *paint.RoundClip, origin image.Point, factor float64) (image.Rectangle, corners) {
	b := image.Rectangle{Min: scaledPoint(clip.Bounds.Min, factor), Max: scaledPoint(clip.Bounds.Max, factor)}.Sub(origin)
	var r corners
	for i, v := range clip.Corners {
		r[i] = scaledPoint(v, factor)
	}
	return b, r.fit(b)
}

// round fills an area with how much of each pixel is inside a clip.
func (a *alphaBuffer) round(clip *paint.RoundClip, area image.Rectangle, origin image.Point, factor float64) *image.Alpha {
	if clip.Transform == nil && clip.Lines == nil {
		b, r := roundBox(clip, origin, factor)
		return a.mask(r, b, area)
	}
	out := a.resize(area)
	if out.Rect.Empty() {
		return out
	}
	w, h := float64(clip.Bounds.Dx()), float64(clip.Bounds.Dy())
	r := corners(clip.Corners).fit(image.Rectangle{Max: clip.Bounds.Size()})
	const steps = 16 // lines in a quarter turn
	var line [][2]float64
	for k, p := range r {
		// The centre of the ellipse, going clockwise from its left side.
		x, y := [4]float64{0, w, w, 0}[k], [4]float64{0, 0, h, h}[k]
		rx, ry := float64(p.X), float64(p.Y)
		if rx == 0 || ry == 0 {
			line = append(line, [2]float64{x, y})
			continue
		}
		x += [4]float64{rx, -rx, -rx, rx}[k]
		y += [4]float64{ry, ry, -ry, -ry}[k]
		for i := range steps + 1 {
			sin, cos := math.Sincos(math.Pi * (1 + float64(k)/2 + float64(i)/(2*steps)))
			line = append(line, [2]float64{x + rx*cos, y + ry*sin})
		}
	}
	cut := paint.Command{Cut: &paint.Outline{Lines: [][][2]float64{clip.Lines}}}
	if clip.Lines == nil {
		m := clip.Transform.Around(-float64(clip.Bounds.Min.X), -float64(clip.Bounds.Min.Y))
		cut = paint.Command{Bounds: clip.Bounds, Transform: &m, Cut: &paint.Outline{Lines: [][][2]float64{line}}}
	}
	edges := outline(&cut, origin, factor)
	inside := make([]float32, area.Dx())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		clear(inside)
		edges.cover(inside, area.Min.X, y, false)
		to := out.Pix[(y-area.Min.Y)*out.Stride:]
		for x, v := range inside {
			to[x] = uint8(255*min(1, v) + .5)
		}
	}
	return out
}
