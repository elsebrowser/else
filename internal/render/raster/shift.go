package raster

import (
	"encoding/binary"
	"image"
	"math"
)

// shift draws src over an area of dst, moved by x and y. It does what
// draw.BiLinear.Transform does, but every pixel has the same weights when
// nothing is scaled or turned, as when a box is centred by a translation.
func shift(dst *image.RGBA, area image.Rectangle, src *image.RGBA, x, y float64) {
	// A pixel mixes the source pixel at this offset with those after it.
	left, top := math.Floor(-x), math.Floor(-y)
	fx, fy := -x-left, -y-top
	from := image.Pt(int(left), int(top))
	// Only draw pixels whose centres are in the source.
	centre := from.Add(image.Pt(int(fx+.5), int(fy+.5)))
	area = area.Intersect(dst.Rect).Intersect(src.Rect.Sub(centre))
	if area.Empty() {
		return
	}
	// The weights add up to 1<<16.
	right, below := uint32(math.Round(fx*256)), uint32(math.Round(fy*256))
	d, c := right*below, (256-right)*below
	b, a := right*(256-below), (256-right)*(256-below)
	line := func(y int) []byte {
		y = min(max(y, src.Rect.Min.Y), src.Rect.Max.Y-1)
		i := (y - src.Rect.Min.Y) * src.Stride
		return src.Pix[i : i+4*src.Rect.Dx()]
	}
	last := src.Rect.Dx() - 1
	for y := area.Min.Y; y < area.Max.Y; y++ {
		over, under, out := line(y+from.Y), line(y+from.Y+1), row(dst, area, y)
		column := area.Min.X + from.X - src.Rect.Min.X
		for ; len(out) >= 4; out, column = out[4:], column+1 {
			i, j := 4*max(column, 0), 4*min(column+1, last)
			p, q, r, s := over[i:i+4:i+4], over[j:j+4:j+4], under[i:i+4:i+4], under[j:j+4:j+4]
			whole := binary.LittleEndian.Uint32(p)
			if whole == binary.LittleEndian.Uint32(q) && whole == binary.LittleEndian.Uint32(r) && whole == binary.LittleEndian.Uint32(s) {
				// Most of a box is empty or one solid colour.
				if p[3] == 0 {
					continue
				}
				if p[3] == 255 {
					copy(out[:4], p)
					continue
				}
			}
			mix := func(k int) uint32 {
				return ((uint32(p[k])*a+uint32(q[k])*b+uint32(r[k])*c+uint32(s[k])*d)*0x101 + 1<<15) >> 16
			}
			alpha := mix(3)
			rest := (0xffff - alpha) * 0x101
			out[0] = uint8((uint32(out[0])*rest/0xffff + mix(0)) >> 8)
			out[1] = uint8((uint32(out[1])*rest/0xffff + mix(1)) >> 8)
			out[2] = uint8((uint32(out[2])*rest/0xffff + mix(2)) >> 8)
			out[3] = uint8((uint32(out[3])*rest/0xffff + alpha) >> 8)
		}
	}
}
