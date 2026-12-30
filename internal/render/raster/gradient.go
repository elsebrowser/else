package raster

import (
	"image"
	"image/color"
	"math"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/render/paint"
)

// gradientImage finds each pixel's place in a table of the colours along the
// full gradient, even for clipped tiles.
type gradientImage struct {
	rect           image.Rectangle
	kind           paint.GradientKind
	repeat         bool
	dx, dy, offset float64 // Linear
	cx, cy, rx, ry float64 // Radial and Conic, in pixels from the corner of rect
	from           float64
	low, scale     float64 // the first place in the table, and entries per whole gradient
	ramp           []color.RGBA
}

func (g *gradientImage) Bounds() image.Rectangle { return g.rect }
func (g *gradientImage) ColorModel() color.Model { return color.RGBAModel }
func (g *gradientImage) At(x, y int) color.Color {
	return g.sample(x, y)
}

// Let image/draw read the premultiplied channels without allocating a
// color.Color interface value for each pixel.
func (g *gradientImage) RGBA64At(x, y int) color.RGBA64 {
	r, green, b, a := g.sample(x, y).RGBA()
	return color.RGBA64{R: uint16(r), G: uint16(green), B: uint16(b), A: uint16(a)}
}

func (g *gradientImage) sample(x, y int) color.RGBA {
	px, py := float64(x-g.rect.Min.X), float64(y-g.rect.Min.Y)
	var t float64
	switch g.kind {
	case paint.Linear:
		t = g.offset + g.dx*px + g.dy*py
	case paint.Radial:
		px, py = (px+.5-g.cx)/g.rx, (py+.5-g.cy)/g.ry
		t = math.Sqrt(px*px + py*py)
	case paint.Conic:
		t = math.Atan2(px+.5-g.cx, g.cy-py-.5)/(2*math.Pi) - g.from
		t -= math.Floor(t)
	}
	last := float64(len(g.ramp) - 1)
	t = (t - g.low) * g.scale
	if g.repeat {
		t -= math.Floor(t/last) * last
	}
	return g.ramp[int(max(0, min(last, t+.5)))]
}

// span returns the places nearest to and farthest from the centre of a radial
// gradient in a box of a size.
func (g *gradientImage) span(w, h float64) (near, far float64) {
	place := func(x, y float64) float64 { return math.Hypot((x-g.cx)/g.rx, (y-g.cy)/g.ry) }
	near = place(max(0, min(w, g.cx)), max(0, min(h, g.cy)))
	for _, x := range []float64{0, w} {
		far = max(far, place(x, 0), place(x, h))
	}
	return near, far
}

func (c *Canvas) gradient(dst image.Rectangle, g *paint.Gradient) {
	if dst.Empty() || !dst.Overlaps(c.Image.Bounds()) {
		return
	}
	src := gradientSource(dst, g)
	if src == nil {
		return
	}
	area := dst.Intersect(c.Image.Bounds())
	line := make([]color.RGBA, area.Dx())
	// Most gradients are the same all along each row, or down each column.
	alongRow := src.kind == paint.Linear && math.Abs(src.dx)*float64(dst.Dx()) < 1e-9
	downColumn := src.kind == paint.Linear && math.Abs(src.dy)*float64(dst.Dy()) < 1e-9
	for y := area.Min.Y; y < area.Max.Y; y++ {
		switch {
		case downColumn && y > area.Min.Y:
		case alongRow:
			colour := src.sample(area.Min.X, y)
			if !downColumn && colour.A == 255 {
				out := row(c.Image, area, y)
				out[0], out[1], out[2], out[3] = colour.R, colour.G, colour.B, 255
				for n := 4; n < len(out); n *= 2 {
					copy(out[n:], out[:n])
				}
				continue
			}
			for i := range line {
				line[i] = colour
			}
		default:
			for i := range line {
				line[i] = src.sample(area.Min.X+i, y)
			}
		}
		out := row(c.Image, area, y)
		for i, s := range line {
			d := out[4*i:][:4]
			switch s.A {
			case 255:
				d[0], d[1], d[2], d[3] = s.R, s.G, s.B, s.A
			case 0:
			default:
				// As image/draw rounds it.
				rest := (0xffff - uint32(s.A)*0x101) * 0x101
				d[0] = uint8((uint32(d[0])*rest/0xffff + uint32(s.R)*0x101) >> 8)
				d[1] = uint8((uint32(d[1])*rest/0xffff + uint32(s.G)*0x101) >> 8)
				d[2] = uint8((uint32(d[2])*rest/0xffff + uint32(s.B)*0x101) >> 8)
				d[3] = uint8((uint32(d[3])*rest/0xffff + uint32(s.A)*0x101) >> 8)
			}
		}
	}
}

// Gradient returns a picture of a gradient that is resolved to the size of dst,
// or nil if there is nothing in it.
func Gradient(dst image.Rectangle, g *paint.Gradient) image.Image {
	if g == nil || dst.Empty() {
		return nil
	}
	if src := gradientSource(dst, g); src != nil {
		return src
	}
	return nil
}

// gradientSource takes a gradient that is resolved to the size of dst.
func gradientSource(dst image.Rectangle, g *paint.Gradient) *gradientImage {
	w, h := float64(dst.Dx()), float64(dst.Dy())
	if len(g.Stops) < 2 {
		return nil
	}
	src := &gradientImage{rect: dst, kind: g.Kind, from: g.From, repeat: g.Repeat}
	first, last := g.Stops[0].Position, g.Stops[len(g.Stops)-1].Position
	high := 1.
	switch g.Kind {
	case paint.Linear:
		length := math.Abs(g.X)*w + math.Abs(g.Y)*h
		src.dx, src.dy = g.X/length, g.Y/length
		src.offset = .5 + src.dx*(1-w)/2 + src.dy*(1-h)/2
	case paint.Radial:
		src.rx, src.ry = g.Radii[0].Share*w, g.Radii[1].Share*h
		high = max(last, 1e-6)
		src.cx, src.cy = g.Centre[0].Share*w, g.Centre[1].Share*h
		// The table is only of what shows in a box that is a small part of a
		// vast gradient, as the whole of it would have no room for that.
		near, far := src.span(w, h)
		if far = min(far, high); !g.Repeat && far > near && (far-near)*256 < high {
			src.low, high = near, far
		}
	case paint.Conic:
		src.cx, src.cy = g.Centre[0].Share*w, g.Centre[1].Share*h
	}
	if g.Repeat {
		// With no distance between repeats the last colour fills the box.
		if last <= first {
			src.ramp = []color.RGBA{g.Stops[len(g.Stops)-1].Colour}
			return src
		}
		src.repeat = true
		src.low, high = first, last
	}
	// Sudden changes of colour need a finer table to be in the right place.
	size := 256
	for i, s := range g.Stops[1:] {
		if (s.Position-g.Stops[i].Position)*256 < high-src.low {
			size = 4096
		}
	}
	// Colours are mixed as written, unless all of them are plain sRGB ones.
	mixed := g.Space != "" && g.Space != "srgb"
	for i, s := range g.Stops {
		if s.Written.Space == "" || s.Written.Legacy {
			continue
		}
		mixed = mixed || g.Space != ""
		// One without a channel has that of its neighbour on either side.
		if i > 0 && i < len(g.Stops)-1 && s.Written.Missing != [4]bool{} {
			size = 4096
		}
	}
	src.ramp = make([]color.RGBA, size)
	src.scale = float64(size-1) / (high - src.low)
	var start, end colour.Colour
	j, converted := 1, 0
	for i := range src.ramp {
		t := src.low + float64(i)/src.scale
		for j < len(g.Stops)-1 && t >= g.Stops[j].Position {
			j++
		}
		left, right := g.Stops[j-1], g.Stops[j]
		a, b := left.Colour, right.Colour
		f := 0.
		if t >= right.Position {
			f = 1
		} else if t > left.Position {
			f = (t - left.Position) / (right.Position - left.Position)
		}
		if mixed {
			if converted != j {
				start, end = left.In(g.Space), right.In(g.Space)
				converted = j
			}
			if right.Curve != 0 {
				f = math.Pow(f, right.Curve)
			}
			ink := colour.Blend(start, end, f, g.Hue).NRGBA()
			src.ramp[i] = color.RGBAModel.Convert(ink).(color.RGBA)
			continue
		}
		mix := func(x, y uint8) uint8 { return uint8(float64(x)*(1-f) + float64(y)*f + .5) }
		src.ramp[i] = color.RGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: mix(a.A, b.A)}
	}
	return src
}
