package raster

import (
	"context"
	"image"
	"math"

	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"
)

// projected draws a command seen in perspective. The matrix goes from the
// pixels of the command, from the origin, to those of the canvas.
func (p *Painter) projected(ctx context.Context, target *Canvas, cmd *paint.Command, region image.Rectangle, origin image.Point, factor float64, m affine.Matrix) {
	b := inkBounds(cmd)
	inv, ok := m.Inverse()
	if !ok {
		return
	}
	area := func() image.Rectangle {
		return image.Rectangle{Min: scaledPoint(b.Min, factor), Max: scaledPoint(b.Max, factor)}.Sub(origin).Inset(-1)
	}
	dst := m.Bounds(area()).Intersect(target.Image.Bounds())
	if dst.Empty() {
		return
	}
	// Draw it about as large as the largest part of it that is seen.
	most := 0.
	for _, at := range affine.Corners(dst) {
		x, y, w := inv.Apply(at[0]+.5, at[1]+.5)
		if w <= 0 {
			continue
		}
		most = max(most, enlarged(&m, x, y))
	}
	if x, y := float64(area().Min.X+area().Max.X)/2, float64(area().Min.Y+area().Max.Y)/2; most == 0 {
		most = enlarged(&m, x, y)
	}
	k := 1.
	if most > 1.1 {
		k = min(8, math.Ceil(most))
	} else if most < .5 && most > 0 {
		k = max(1./64, 2*most)
	}
	for k > 1 && float64(b.Dx())*float64(b.Dy())*factor*factor*k*k > 16<<20 {
		k = max(1, k/2)
	}
	if k != 1 {
		at := image.Pt(int(math.Round(float64(origin.X)*k)), int(math.Round(float64(origin.Y)*k)))
		m = m.Mul(affine.Translate(float64(at.X)/k-float64(origin.X), float64(at.Y)/k-float64(origin.Y))).Mul(affine.Matrix{1 / k, 0, 0, 0, 1 / k, 0})
		factor, origin = factor*k, at
		if inv, ok = m.Inverse(); !ok {
			return
		}
	}
	src := area()
	budget := 64 << 20
	var tile func(image.Rectangle)
	tile = func(part image.Rectangle) {
		if ctx.Err() != nil || budget <= 0 {
			return
		}
		r := inv.Bounds(part).Inset(-2).Intersect(src)
		if r.Empty() {
			return
		}
		if r.Dx() > 4096 || r.Dy() > 4096 || r.Dx()*r.Dy() > 4<<20 {
			if part.Dx() <= 1 && part.Dy() <= 1 {
				return
			}
			a, b := part, part
			if part.Dx() >= part.Dy() {
				a.Max.X = part.Min.X + part.Dx()/2
				b.Min.X = a.Max.X
			} else {
				a.Max.Y = part.Min.Y + part.Dy()/2
				b.Min.Y = a.Max.Y
			}
			tile(a)
			tile(b)
			return
		}
		if budget -= r.Dx() * r.Dy(); budget < 0 {
			return
		}
		layer := &Canvas{Image: p.transformLayer.surface(r)}
		if cmd.Backdrop != nil {
			local := image.Rectangle{Min: scaledPoint(cmd.Bounds.Min, factor), Max: scaledPoint(cmd.Bounds.Max, factor)}.Sub(origin).Intersect(r)
			if local.Empty() {
				return
			}
			warp(layer.Image, local, target.Image, target.Image.Bounds(), &m, false)
		}
		p.command(ctx, layer, *cmd, region, origin, factor)
		warp(target.Image, part, layer.Image, r, &inv, true)
	}
	tile(dst)
}

// enlarged is how many times larger a transform draws what is around a point.
func enlarged(m *affine.Matrix, x, y float64) float64 {
	x0, y0, w := m.Apply(x, y)
	if w <= 0 {
		return 0
	}
	x1, y1, _ := m.Apply(x+1, y)
	x2, y2, _ := m.Apply(x, y+1)
	return max(math.Hypot(x1-x0, y1-y0), math.Hypot(x2-x0, y2-y0))
}

// warp fills an area with what a matrix finds for each pixel in another picture,
// mixing the four pixels around that place. Over puts it on what is there.
func warp(to *image.RGBA, area image.Rectangle, from *image.RGBA, within image.Rectangle, back *affine.Matrix, over bool) {
	area = area.Intersect(to.Rect)
	within = within.Intersect(from.Rect)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		out := row(to, area, y)
		for i := 0; i < len(out); i += 4 {
			sx, sy, w := back.Apply(float64(area.Min.X+i/4)+.5, float64(y)+.5)
			sx, sy = sx-.5, sy-.5
			if w <= 0 || !(sx > float64(within.Min.X-1) && sy > float64(within.Min.Y-1) && sx < float64(within.Max.X) && sy < float64(within.Max.Y)) {
				continue
			}
			left, top := int(math.Floor(sx)), int(math.Floor(sy))
			// Most of a projected line of text is transparent.
			if over && left >= within.Min.X && top >= within.Min.Y && left+1 < within.Max.X && top+1 < within.Max.Y {
				i := from.PixOffset(left, top) + 3
				if from.Pix[i]|from.Pix[i+4]|from.Pix[i+from.Stride]|from.Pix[i+from.Stride+4] == 0 {
					continue
				}
			}
			fx, fy := sx-float64(left), sy-float64(top)
			var sum [4]float64
			for k, share := range [4]float64{(1 - fx) * (1 - fy), fx * (1 - fy), (1 - fx) * fy, fx * fy} {
				at := image.Pt(left+k&1, top+k>>1)
				if share == 0 || !at.In(within) {
					continue
				}
				pix := from.Pix[from.PixOffset(at.X, at.Y):][:4]
				for c, v := range pix {
					sum[c] += share * float64(v)
				}
			}
			rest := 0.
			if over {
				if sum[3] == 0 {
					continue
				}
				rest = 1 - sum[3]/255
			}
			for c := range sum {
				out[i+c] = uint8(min(255, sum[c]+rest*float64(out[i+c])+.5))
			}
		}
	}
}
