package raster

import (
	"image"
	"image/color"
	"math"
)

// relief returns the colours of the outer and inner halves of one side of a
// border, which differ for a groove or ridge. The light comes from the top left.
func relief(style string, side int, c color.RGBA) (outer, inner color.RGBA) {
	raised := style == "outset" || style == "ridge"
	switch style {
	case "inset", "outset", "groove", "ridge":
	default:
		return c, c
	}
	dark, light := shades(c)
	if raised == (side == 0 || side == 3) {
		dark, light = light, dark
	}
	if style == "groove" || style == "ridge" {
		return dark, light
	}
	return dark, dark
}

// shades returns the dark and light colours of a border in relief, with
// limits measured in Chrome. Near black both are lighter than the colour, and
// near white the light one is the colour itself.
func shades(c color.RGBA) (dark, light color.RGBA) {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	linear := func(v uint8) float64 { return math.Pow((float64(v)/255+.055)/1.055, 2.4) }
	switch l := .2126*linear(n.R) + .7152*linear(n.G) + .0722*linear(n.B); {
	case l < .015:
		return shade(n, .33), shade(n, .66)
	case l > .835:
		return shade(n, -.33), c
	}
	return shade(n, -.33), shade(n, .33)
}

// shade moves the strongest channel of a colour and scales the others with it.
func shade(c color.NRGBA, by float64) color.RGBA {
	strongest := float64(max(c.R, c.G, c.B))
	to := min(255, max(0, strongest+by*255))
	scale := func(v uint8) uint8 {
		if strongest == 0 {
			return uint8(to + .5)
		}
		return uint8(float64(v)*to/strongest + .5)
	}
	return color.RGBAModel.Convert(color.NRGBA{scale(c.R), scale(c.G), scale(c.B), c.A}).(color.RGBA)
}

// within returns how much of a pixel is inside the middle of the border.
func (r *ring) within(x, y int) float64 {
	b, px, py := r.bounds, float64(x)+.5, float64(y)+.5
	var half [4]float64
	for i, w := range r.width {
		half[i] = float64(w) / 2
	}
	edge := [4]float64{
		py - float64(b.Min.Y) - half[0], float64(b.Max.X) - px - half[1],
		float64(b.Max.Y) - py - half[2], px - float64(b.Min.X) - half[3],
	}
	depth := min(edge[0], edge[1], edge[2], edge[3])
	for i, p := range r.radii {
		h, v := 3, 0
		if i == 1 || i == 2 {
			h = 1
		}
		if i >= 2 {
			v = 2
		}
		rx, ry := float64(p.X)-half[h], float64(p.Y)-half[v]
		if rx <= 0 || ry <= 0 || edge[h] >= rx || edge[v] >= ry {
			continue
		}
		u, w := 1-edge[h]/rx, 1-edge[v]/ry
		if t := math.Hypot(u, w); t > 0 {
			depth = min(depth, (1-t)*t/math.Hypot(u/rx, w/ry))
		}
	}
	return min(1, max(0, depth+.5))
}

// halves returns a picture of a border whose sides have two colours each.
func (r *ring) halves(area image.Rectangle, mask *image.Alpha, outer, inner [4]color.RGBA) *image.RGBA {
	m := image.NewRGBA(area)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if mask.AlphaAt(x, y).A == 0 {
				continue
			}
			k, t := r.side(x, y), r.within(x, y)
			a, b := outer[k], inner[k]
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-t) + float64(b)*t + .5) }
			m.SetRGBA(x, y, color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), mix(a.A, b.A)})
		}
	}
	return m
}
