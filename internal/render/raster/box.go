package raster

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/elsebrowser/else/internal/lib/blur"
	"github.com/elsebrowser/else/internal/render/paint"
)

func scaledPoint(p image.Point, scale float64) image.Point {
	return image.Pt(int(math.Round(float64(p.X)*scale)), int(math.Round(float64(p.Y)*scale)))
}

type corners [4]image.Point

// Scratch belongs to one painter, never to a returned tile. Keep the border
// mask alive through inset shadows. Blur scratch doubles as the cutout mask.
type maskBuffers struct{ outer, shape, expanded, work alphaBuffer }
type boxPainter struct {
	*Canvas
	*maskBuffers
}

type alphaBuffer struct{ image.Alpha }

const maxMaskStorage = 1 << 20

func (a *alphaBuffer) resize(area image.Rectangle) *image.Alpha {
	if area.Empty() || !fitsPixels(area.Size(), math.MaxInt) {
		return &image.Alpha{}
	}
	n := area.Dx() * area.Dy()
	if n > maxMaskStorage {
		return image.NewAlpha(area)
	}
	if cap(a.Pix) < n {
		a.Pix = make([]byte, n)
	} else {
		a.Pix = a.Pix[:n]
	}
	a.Rect, a.Stride = area, area.Dx()
	return &a.Alpha
}

// Scale all radii by the same factor if adjacent corners would overlap.
func (r corners) fit(b image.Rectangle) corners {
	w := max(r[0].X+r[1].X, r[2].X+r[3].X)
	h := max(r[0].Y+r[3].Y, r[1].Y+r[2].Y)
	f := min(1, float64(b.Dx())/float64(max(1, w)), float64(b.Dy())/float64(max(1, h)))
	for k, p := range r {
		r[k] = image.Pt(int(float64(p.X)*f), int(float64(p.Y)*f))
	}
	return r
}

// Small corners grow less than the spread. The correction vanishes
// for a corner covering at least half the box in both dimensions.
func (r corners) expand(d int, b image.Rectangle) corners {
	for k, p := range r {
		if p.X > 0 && p.Y > 0 {
			coverage := min(1, 2*float64(p.X)/float64(max(1, b.Dx())), 2*float64(p.Y)/float64(max(1, b.Dy())))
			grow := func(radius int) int {
				if radius >= d || coverage == 1 {
					return max(0, radius+d)
				}
				t := 1 - float64(radius)/float64(d)
				return radius + int(math.Round(float64(d)*(1-t*t*t*(1-coverage*coverage*coverage))))
			}
			r[k] = image.Pt(grow(p.X), grow(p.Y))
		}
	}
	return r
}

// Build coverage only for the requested area. Sample each curved edge at
// four vertical positions and integrate horizontal coverage analytically.
func (a *alphaBuffer) mask(r corners, b, area image.Rectangle) *image.Alpha {
	m := a.resize(area)
	clear(m.Pix)
	if m.Rect.Empty() || b.Empty() {
		return m
	}
	visible := b.Intersect(area)
	// The mask starts transparent. Fill its solid rectangle directly,
	// avoiding per-pixel colour conversion for the uniform alpha source.
	if visible.Empty() {
		return m
	}
	first := m.PixOffset(visible.Min.X, visible.Min.Y)
	row := m.Pix[first : first+visible.Dx()]
	for i := range row {
		row[i] = 255
	}
	for y := visible.Min.Y + 1; y < visible.Max.Y; y++ {
		first += m.Stride
		copy(m.Pix[first:], row)
	}
	for k, p := range r {
		if p.X == 0 || p.Y == 0 {
			continue
		}
		right, bottom := k == 1 || k == 2, k >= 2
		origin := b.Min
		if right {
			origin.X = b.Max.X - p.X
		}
		if bottom {
			origin.Y = b.Max.Y - p.Y
		}
		clip := (image.Rectangle{Max: p}).Add(origin).Intersect(visible)
		for y := clip.Min.Y; y < clip.Max.Y; y++ {
			row := y - origin.Y
			if bottom {
				row = p.Y - 1 - row
			}
			var edge [4]float64
			for j := range edge {
				t := 1 - (float64(row)+(float64(j)+.5)/4)/float64(p.Y)
				edge[j] = float64(p.X) * (1 - math.Sqrt(1-t*t))
			}
			for x := clip.Min.X; x < clip.Max.X; x++ {
				col := x - origin.X
				if right {
					col = p.X - 1 - col
				}
				coverage := 0.
				for _, cut := range edge {
					coverage += min(1, max(0, float64(col+1)-cut))
				}
				m.SetAlpha(x, y, color.Alpha{A: uint8(coverage*255/4 + .5)})
			}
		}
	}
	return m
}

func (c boxPainter) paintBox(b image.Rectangle, cmd paint.Command, scale float64) {
	box := cmd.Box
	var r corners
	for k, p := range box.Corners {
		r[k] = scaledPoint(p, scale)
	}
	if !box.Inner {
		r = r.fit(b)
	}
	for k := len(box.Shadows) - 1; k >= 0; k-- {
		if sh := box.Shadows[k]; !sh.Inset {
			c.shadow(b, r, sh, scale)
		}
	}
	area := b.Intersect(c.Image.Bounds())
	if area.Empty() {
		return
	}
	// Square boxes with a single border colour need only rectangular fills.
	colours := box.BorderColour
	var ink color.RGBA
	inside := colours
	uniform, first, split := true, true, false
	for i, w := range box.Border {
		if w == 0 {
			continue
		}
		colours[i], inside[i] = relief(box.BorderStyle[i], i, colours[i])
		if colours[i] != inside[i] {
			uniform, split = false, true
		}
		if !first && ink != colours[i] {
			uniform = false
		}
		first = false
		ink = colours[i]
	}
	var d [4]int
	for i, w := range box.Border {
		d[i] = int(math.Round(float64(w) * scale))
	}
	padding := image.Rectangle{Min: b.Min.Add(image.Pt(d[3], d[0])), Max: b.Max.Sub(image.Pt(d[1], d[2]))}
	dashes := broken(box)
	if box.Joins != nil {
		uniform = false
	}
	if uniform && !dashes && r == (corners{}) && len(box.Shadows) == 0 && padding.Min.X <= padding.Max.X && padding.Min.Y <= padding.Max.Y {
		if cmd.Colour.A != 0 {
			c.Fill(area, cmd.Colour)
		}
		if ink.A != 0 {
			c.Fill(image.Rect(b.Min.X, b.Min.Y, b.Max.X, padding.Min.Y), ink)
			c.Fill(image.Rect(b.Min.X, padding.Max.Y, b.Max.X, b.Max.Y), ink)
			c.Fill(image.Rect(b.Min.X, padding.Min.Y, padding.Min.X, padding.Max.Y), ink)
			c.Fill(image.Rect(padding.Max.X, padding.Min.Y, b.Max.X, padding.Max.Y), ink)
		}
		return
	}
	var outer *image.Alpha
	if d != [4]int{} {
		outer = c.outer.mask(r, b, area)
		if cmd.Colour.A != 0 {
			draw.DrawMask(c.Image, area, image.NewUniform(cmd.Colour), image.Point{}, outer, area.Min, draw.Over)
		}
	} else if cmd.Colour.A != 0 {
		c.fillRounded(b, area, r, cmd.Colour)
	}
	innerR := r
	for i, p := range r {
		dx, dy := d[3], d[0]
		if i == 1 || i == 2 {
			dx = d[1]
		}
		if i >= 2 {
			dy = d[2]
		}
		innerR[i] = image.Pt(max(0, p.X-dx), max(0, p.Y-dy))
	}
	for k := len(box.Shadows) - 1; k >= 0; k-- {
		if sh := box.Shadows[k]; sh.Inset {
			c.shadow(padding, innerR, sh, scale)
		}
	}
	if d == [4]int{} {
		return
	}
	inner := c.work.mask(innerR, padding, area)
	for j, v := range inner.Pix {
		outer.Pix[j] -= min(outer.Pix[j], v)
	}
	edge := ring{b, d, r}
	if dashes {
		edge.gaps(outer, box.BorderStyle)
	}
	if uniform {
		draw.DrawMask(c.Image, area, image.NewUniform(ink), image.Point{}, outer, area.Min, draw.Over)
		return
	}
	if split {
		draw.DrawMask(c.Image, area, edge.halves(area, outer, colours, inside), area.Min, outer, area.Min, draw.Over)
		return
	}
	// Reuse the inner mask storage for the side indices.
	sides := image.Paletted{Pix: inner.Pix, Stride: inner.Stride, Rect: area, Palette: color.Palette{colours[0], colours[1], colours[2], colours[3]}}
	if box.Joins != nil {
		for _, ink := range box.Joins {
			sides.Palette = append(sides.Palette, ink)
		}
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if outer.AlphaAt(x, y).A == 0 {
				sides.SetColorIndex(x, y, 0)
				continue
			}
			side := edge.side(x, y)
			if box.Joins != nil && (x < padding.Min.X || x >= padding.Max.X) && (y < padding.Min.Y || y >= padding.Max.Y) {
				corner := 0
				if x >= padding.Max.X {
					corner = 1
				}
				if y >= padding.Max.Y {
					corner = 3 - corner
				}
				if box.Joins[corner].A != 0 {
					side = 4 + corner
				}
			}
			sides.SetColorIndex(x, y, uint8(side))
		}
	}
	draw.DrawMask(c.Image, area, &sides, area.Min, outer, area.Min, draw.Over)
}

// Outer shadows exclude the border box. Inset shadows are the inverse of
// a blurred hole clipped to the padding box, above the background.
func (c boxPainter) shadow(b image.Rectangle, r corners, sh paint.Shadow, scale float64) {
	if sh.Colour.A == 0 || b.Empty() && (sh.Inset || sh.Spread <= 0) {
		return
	}
	spread := int(math.Round(float64(sh.Spread) * scale))
	if sh.Inset {
		spread = -spread
	}
	shape := b.Inset(-spread).Add(scaledPoint(sh.Offset, scale))
	kernel := blur.Gaussian(min(128, sh.Blur*scale/2))
	halo := kernel.Halo()
	region := shape.Inset(-halo)
	if sh.Inset {
		region = b
	} else if shape.Empty() {
		return
	}
	region = region.Intersect(c.Image.Bounds())
	silhouette := r.expand(spread, b).fit(shape)
	if region.Empty() {
		return
	}
	// Outer coverage is zero throughout the straight part of the border
	// box, even with translucent backgrounds. Keep all four rounded corners.
	if !sh.Inset {
		inside := b
		inside.Min.Y += max(r[0].Y, r[1].Y)
		inside.Max.Y -= max(r[2].Y, r[3].Y)
		hidden := inside.Intersect(region)
		if hidden == region {
			return
		}
		// Avoid paying for four overlapping blur halos on small boxes.
		if min(hidden.Dx(), hidden.Dy()) > max(24, 2*halo) {
			for _, band := range []image.Rectangle{
				image.Rect(region.Min.X, region.Min.Y, region.Max.X, hidden.Min.Y),
				image.Rect(region.Min.X, hidden.Max.Y, region.Max.X, region.Max.Y),
				image.Rect(region.Min.X, hidden.Min.Y, hidden.Min.X, hidden.Max.Y),
				image.Rect(hidden.Max.X, hidden.Min.Y, region.Max.X, hidden.Max.Y),
			} {
				if !band.Empty() {
					c.shadowRegion(b, r, sh, shape, silhouette, kernel, band)
				}
			}
			return
		}
	}
	c.shadowRegion(b, r, sh, shape, silhouette, kernel, region)
}

func (c boxPainter) shadowRegion(b image.Rectangle, r corners, sh paint.Shadow, shape image.Rectangle, silhouette corners, kernel blur.Kernel, region image.Rectangle) {
	// Bound temporary storage independently of document size and blur.
	for y := region.Min.Y; y < region.Max.Y; y += 1024 {
		for x := region.Min.X; x < region.Max.X; x += 1024 {
			dst := image.Rect(x, y, min(x+1024, region.Max.X), min(y+1024, region.Max.Y))
			mask := c.shadowMask(silhouette, shape, dst, kernel)
			if mask.Rect.Empty() {
				continue
			}
			overlap := dst.Intersect(b)
			if !overlap.Empty() {
				cut := c.work.mask(r, b, overlap)
				for row := range overlap.Dy() {
					at := mask.PixOffset(overlap.Min.X, overlap.Min.Y+row)
					for col, v := range cut.Pix[row*cut.Stride : (row+1)*cut.Stride] {
						a := mask.Pix[at+col]
						if sh.Inset {
							a, v = 255-a, 255-v
						}
						mask.Pix[at+col] = uint8(int(a) * (255 - int(v)) / 255)
					}
				}
			}
			draw.DrawMask(c.Image, dst, image.NewUniform(sh.Colour), image.Point{}, mask, dst.Min, draw.Over)
		}
	}
}

// shadowMask collapses identical rows and columns before convolution.
// Keep a full kernel halo between each corner and the repeated sample,
// so every output pixel still sees exactly the same neighbourhood.
func (c *maskBuffers) shadowMask(r corners, shape, dst image.Rectangle, kernel blur.Kernel) *image.Alpha {
	halo := kernel.Halo()
	if halo == 0 {
		return c.shape.mask(r, shape, dst)
	}
	straight := image.Rectangle{
		Min: shape.Min.Add(image.Pt(max(r[0].X, r[3].X), max(r[0].Y, r[1].Y))),
		Max: shape.Max.Sub(image.Pt(max(r[1].X, r[2].X), max(r[2].Y, r[3].Y))),
	}
	// Each axis can be shortened independently, even for thin boxes.
	first := image.Pt(max(dst.Min.X, straight.Min.X+halo), max(dst.Min.Y, straight.Min.Y+halo))
	last := image.Pt(min(dst.Max.X, straight.Max.X-halo), min(dst.Max.Y, straight.Max.Y-halo))
	skip := image.Pt(max(0, last.X-first.X-1), max(0, last.Y-first.Y-1))
	small := dst
	small.Max = small.Max.Sub(skip)
	// A second mask is only worthwhile for a substantial reduction.
	if small.Dx()*small.Dy()*2 > dst.Dx()*dst.Dy() {
		mask := c.shape.mask(r, shape, dst.Inset(-halo))
		if mask.Rect.Empty() {
			return mask
		}
		kernel.AlphaWithScratch(mask, c.work.resize(mask.Rect).Pix)
		return mask
	}
	shape.Max = shape.Max.Sub(skip)
	mask := c.shape.mask(r, shape, small.Inset(-halo))
	if mask.Rect.Empty() {
		return mask
	}
	kernel.AlphaWithScratch(mask, c.work.resize(mask.Rect).Pix)
	out := c.expanded.resize(dst)
	for y := dst.Min.Y; y < dst.Max.Y; y++ {
		row := out.Pix[(y-dst.Min.Y)*out.Stride:][:out.Stride]
		if skip.Y > 0 && y > first.Y && y < last.Y {
			copy(row, out.Pix[out.PixOffset(dst.Min.X, first.Y):])
			continue
		}
		sy := y
		if y >= last.Y {
			sy -= skip.Y
		}
		src := mask.Pix[mask.PixOffset(dst.Min.X, sy):][:small.Dx()]
		if skip.X == 0 {
			copy(row, src)
			continue
		}
		x := first.X - dst.Min.X
		copy(row[:x], src[:x])
		for i := x; i <= x+skip.X; i++ {
			row[i] = src[x]
		}
		copy(row[x+skip.X+1:], src[x+1:])
	}
	return out
}

// Only the top and bottom bands of a rounded background need alpha
// coverage. Fill the straight rows with the solid rectangle fast path.
func (c boxPainter) fillRounded(b, area image.Rectangle, r corners, col color.RGBA) {
	top := max(area.Min.Y, b.Min.Y+max(r[0].Y, r[1].Y))
	bottom := min(area.Max.Y, b.Max.Y-max(r[2].Y, r[3].Y))
	src := image.NewUniform(col)
	masked := func(a image.Rectangle) {
		if !a.Empty() {
			draw.DrawMask(c.Image, a, src, image.Point{}, c.outer.mask(r, b, a), a.Min, draw.Over)
		}
	}
	if top >= bottom || col.A != 255 {
		masked(area)
		return
	}
	masked(image.Rect(area.Min.X, area.Min.Y, area.Max.X, top))
	draw.Draw(c.Image, image.Rect(area.Min.X, top, area.Max.X, bottom), src, image.Point{}, draw.Src)
	masked(image.Rect(area.Min.X, bottom, area.Max.X, area.Max.Y))
}
