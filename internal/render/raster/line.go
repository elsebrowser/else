package raster

import (
	"image"
	"image/color"
	"math"

	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/image/draw"
	"golang.org/x/image/vector"
)

// gapped paints a line on text except where letters cross it.
func (c *Canvas) gapped(b image.Rectangle, l *paint.Line, ink color.RGBA, factor float64) {
	x, all := b.Min.X, c.Image.Bounds()
	part := func(end int) {
		if x < end {
			shown := image.Rect(x, all.Min.Y, end, all.Max.Y).Intersect(all)
			(&Canvas{c.Image.SubImage(shown).(*image.RGBA)}).line(b, l, ink)
		}
	}
	for _, gap := range l.Gaps {
		part(min(b.Max.X, b.Min.X+int(math.Round(gap[0]*factor))))
		x = max(x, b.Min.X+int(math.Round(gap[1]*factor)))
	}
	part(b.Max.X)
}

// line paints a line on text that isn't solid, given where a solid one would be.
// Its shapes are those that Chrome draws.
func (c *Canvas) line(b image.Rectangle, l *paint.Line, ink color.RGBA) {
	thick := b.Dy()
	if b.Empty() || ink.A == 0 {
		return
	}
	// The second line, or the middle of the waves, is this far from the text's
	// side of the first.
	away := thick + 1
	switch l.Style {
	case "":
		c.Fill(b, ink)
	case "double":
		if l.Side < 0 {
			away = -away
		}
		c.Fill(b, ink)
		c.Fill(b.Add(image.Pt(0, away)), ink)
	case "wavy":
		wave := newWave(thick)
		top := b.Min.Y + away*l.Side + wave.Rect.Min.Y
		length := wave.Rect.Dx()
		area := image.Rect(b.Min.X, top, b.Max.X, top+wave.Rect.Dy())
		shown := area.Intersect(c.Image.Bounds())
		if shown.Empty() {
			return
		}
		// Start with the wave that the visible part starts in.
		for x := b.Min.X + (shown.Min.X-b.Min.X)/length*length; x < shown.Max.X; x += length {
			dst := image.Rect(x, top, x+length, area.Max.Y).Intersect(shown)
			draw.DrawMask(c.Image, dst, image.NewUniform(ink), image.Point{}, wave, dst.Min.Sub(image.Pt(x, top)).Add(wave.Rect.Min), draw.Over)
		}
	default:
		area := b.Intersect(c.Image.Bounds())
		if area.Empty() {
			return
		}
		s := newStrokes(l.Style, thick, float64(b.Dx()), false)
		if l.Style == "dotted" && !s.round {
			s.gap = s.width // small dots are not spread out to fit
		}
		mask := image.NewAlpha(area)
		for y := area.Min.Y; y < area.Max.Y; y++ {
			row := mask.Pix[mask.PixOffset(area.Min.X, y):][:area.Dx()]
			if y > area.Min.Y && !s.round {
				copy(row, mask.Pix)
				continue
			}
			for i := range row {
				along := float64(area.Min.X+i-b.Min.X) + .5
				row[i] = uint8(255*min(1, max(0, s.cover(along, float64(y-b.Min.Y)+.5, true))) + .5)
			}
		}
		draw.DrawMask(c.Image, area, image.NewUniform(ink), image.Point{}, mask, area.Min, draw.Over)
	}
}

// maxWave is the thickest wavy line, in device pixels. The style allows less.
const maxWave = 256

// newWave returns one wave of a wavy line, which is a whole number of pixels
// long. The middle of the line is half a pixel below the origin. Each wave is a
// cubic curve, with control points halfway along it that are above and below.
func newWave(thick int) *image.Alpha {
	thick = min(thick, maxWave) // its buffer grows with the square of this
	half := 2*thick + 1         // rounded from 2×thick + ½, and then ½ more
	length, reach := 2*half+1, float64(3*thick+1)+.5
	pad := thick + thick/2 + 3
	step, middle := float64(length)/2, float64(pad)+.5

	// Trace both edges over three waves, and keep the middle one.
	steps := 16 + length
	var upper, lower [][2]float32
	for i := range 3*steps + 1 {
		t := float64(i%steps) / float64(steps)
		u := 1 - t
		x := float64(i/steps*length) + 3*u*u*t*step + 3*u*t*t*step + t*t*t*2*step
		y := middle + 3*u*t*(u-t)*reach
		dx := 3*u*u*step + 3*t*t*step
		dy := 3 * reach * (u*u - 4*u*t + t*t)
		n := float64(thick) / 2 / math.Hypot(dx, dy)
		upper = append(upper, [2]float32{float32(x + dy*n), float32(y - dx*n)})
		lower = append(lower, [2]float32{float32(x - dy*n), float32(y + dx*n)})
	}
	r := vector.NewRasterizer(3*length, 2*pad+1)
	r.MoveTo(upper[0][0], upper[0][1])
	for _, p := range upper[1:] {
		r.LineTo(p[0], p[1])
	}
	for i := len(lower) - 1; i >= 0; i-- {
		r.LineTo(lower[i][0], lower[i][1])
	}
	r.ClosePath()
	all := image.NewAlpha(image.Rect(0, 0, 3*length, 2*pad+1))
	r.Draw(all, all.Rect, image.Opaque, image.Point{})
	wave := image.NewAlpha(image.Rect(0, -pad, length, pad+1))
	draw.Draw(wave, wave.Rect, all, image.Pt(length, 0), draw.Src)
	return wave
}
