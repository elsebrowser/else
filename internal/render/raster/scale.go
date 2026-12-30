package raster

import (
	"image"
	"math"
)

// share is how much of each source column or row, from the first, shows in one of the result.
type share struct {
	first   int
	weights []float64
	inverse float64 // of their total
}

// shares spreads a length of source pixels over a result with a tent filter,
// for just the part of the result that is asked for. With nearest, each takes
// all of the one pixel it is in.
func shares(from, to, length, source int, nearest bool) (list []share, longest int) {
	scale := float64(source) / float64(length)
	if nearest {
		for i := from; i < to; i++ {
			list = append(list, share{min(source-1, int((float64(i)+0.5)*scale)), []float64{1}, 1})
		}
		return list, 1
	}
	reach := max(1, scale)
	list = make([]share, 0, to-from)
	weights := make([]float64, 0, (to-from)*(int(2*reach)+2))
	for i := from; i < to; i++ {
		center := float64((float64(i)+0.5)*scale) - 0.5
		first := max(0, int(math.Floor(center-reach)))
		end := min(source, int(math.Ceil(center+reach)))
		start, total := len(weights), 0.0
		for k := first; k < end; k++ {
			w := max(0, 1-math.Abs((center-float64(k))*(1/reach)))
			if w == 0 && len(weights) == start {
				first++
				continue
			}
			weights = append(weights, w)
			total += w
		}
		list = append(list, share{first, weights[start:], 1 / total})
		longest = max(longest, len(weights)-start)
	}
	return list, longest
}

// scale draws part of a picture over the canvas at the size of rect. It reads
// only the pixels that show, and holds only the rows that it is blending, as
// a tile may show a little of a large picture.
func (c *Canvas) scale(rect image.Rectangle, src image.Image, source image.Rectangle, mask *image.Alpha, nearest bool) {
	visible := rect.Intersect(c.Image.Rect)
	if visible.Empty() || source.Empty() {
		return
	}
	columns, _ := shares(visible.Min.X-rect.Min.X, visible.Max.X-rect.Min.X, rect.Dx(), source.Dx(), nearest)
	lines, held := shares(visible.Min.Y-rect.Min.Y, visible.Max.Y-rect.Min.Y, rect.Dy(), source.Dy(), nearest)
	last := columns[len(columns)-1]
	left, right := columns[0].first, last.first+len(last.weights)
	line := make([][4]float64, right-left)
	read := pixelReader(src, source)

	width := visible.Dx()
	buffer := make([][4]float64, held*width)
	in := make([]int, held) // the source row in each part of the buffer, from 1
	sum := make([][4]float64, width)
	for y, r := range lines {
		clear(sum)
		for k, weight := range r.weights {
			at := r.first + k
			part := buffer[at%held*width:][:width]
			if in[at%held] != at+1 {
				in[at%held] = at + 1
				read(line, source.Min.X+left, source.Min.Y+at)
				for x := range part {
					s := &columns[x]
					var p [4]float64
					for i, v := range line[s.first-left:][:len(s.weights)] {
						w := s.weights[i]
						p[0] += float64(v[0] * w)
						p[1] += float64(v[1] * w)
						p[2] += float64(v[2] * w)
						p[3] += float64(v[3] * w)
					}
					inverse := s.inverse / 0xffff
					part[x] = [4]float64{p[0] * inverse, p[1] * inverse, p[2] * inverse, p[3] * inverse}
				}
			}
			for x := range sum {
				p, v := &sum[x], &part[x]
				p[0] += float64(v[0] * weight)
				p[1] += float64(v[1] * weight)
				p[2] += float64(v[2] * weight)
				p[3] += float64(v[3] * weight)
			}
		}
		dst := row(c.Image, visible, visible.Min.Y+y)
		for x := range sum {
			p, d := &sum[x], dst[4*x:][:4]
			shown := uint32(0xffff)
			if mask != nil {
				shown = uint32(mask.AlphaAt(visible.Min.X+x, visible.Min.Y+y).A) * 0x101
			}
			if p[3] == 0 || shown == 0 {
				continue
			}
			alpha := sixteen(p[3]*r.inverse) * shown / 0xffff
			rest := (0xffff - alpha) * 0x101
			for i := range 3 {
				d[i] = uint8((uint32(d[i])*rest/0xffff + sixteen(min(p[i], p[3])*r.inverse)*shown/0xffff) >> 8)
			}
			d[3] = uint8((uint32(d[3])*rest/0xffff + alpha) >> 8)
		}
	}
}

// sixteen converts from 0 to 1 into 16 bits.
func sixteen(f float64) uint32 {
	return uint32(min(0xffff, max(0, int32(float64(0xffff*f)+0.5))))
}

// pixelReader returns a function that reads a run of pixels in 16 bits, given
// where it starts in the picture.
func pixelReader(src image.Image, source image.Rectangle) func(line [][4]float64, x, y int) {
	if source.In(src.Bounds()) {
		switch src := src.(type) {
		case *image.RGBA:
			return func(line [][4]float64, x, y int) {
				pix := src.Pix[src.PixOffset(x, y):]
				for i := range line {
					p := pix[4*i:][:4]
					line[i] = [4]float64{
						float64(uint32(p[0]) * 0x101), float64(uint32(p[1]) * 0x101),
						float64(uint32(p[2]) * 0x101), float64(uint32(p[3]) * 0x101),
					}
				}
			}
		case *image.NRGBA:
			return func(line [][4]float64, x, y int) {
				for i := range line {
					r, g, b, a := src.NRGBAAt(x+i, y).RGBA()
					line[i] = [4]float64{float64(r), float64(g), float64(b), float64(a)}
				}
			}
		case *image.NYCbCrA:
			return func(line [][4]float64, x, y int) {
				for i := range line {
					r, g, b, a := src.NYCbCrAAt(x+i, y).RGBA()
					line[i] = [4]float64{float64(r), float64(g), float64(b), float64(a)}
				}
			}
		case *image.YCbCr:
			return func(line [][4]float64, x, y int) {
				for i := range line {
					r, g, b, _ := src.YCbCrAt(x+i, y).RGBA()
					line[i] = [4]float64{float64(r), float64(g), float64(b), 0xffff}
				}
			}
		}
	}
	return func(line [][4]float64, x, y int) {
		for i := range line {
			r, g, b, a := src.At(x+i, y).RGBA()
			line[i] = [4]float64{float64(r), float64(g), float64(b), float64(a)}
		}
	}
}
