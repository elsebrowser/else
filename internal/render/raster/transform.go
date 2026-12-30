package raster

import (
	"context"
	"image"
	"math"

	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"
)

// maxEnlarged is the most that what a transform enlarges is drawn larger.
const maxEnlarged = 256

// Draw in the command's original coordinates, then composite through the
// transform. Map the visible tile back to source pixels before allocating.
func (p *Painter) transformed(ctx context.Context, target *Canvas, cmd *paint.Command, region image.Rectangle, origin image.Point, factor float64) {
	m := cmd.Transform.Scaled(factor)
	base := scaledPoint(cmd.Bounds.Min, factor).Sub(origin)
	m = m.Around(float64(base.X), float64(base.Y))
	if !m.Flat() {
		p.projected(ctx, target, cmd, region, origin, factor, m)
		return
	}
	// An axis-aligned backdrop can sample the destination directly. Scale
	// the blur and corner radii with the box without resampling the pixels.
	if cmd.Backdrop != nil && m[1] == 0 && m[3] == 0 && m[0] == m[4] && m[0] > 1.0/(1<<30) && m[0] <= maxEnlarged && math.Abs(m[2]) < 1<<30 && math.Abs(m[5]) < 1<<30 {
		end := scaledPoint(cmd.Bounds.Max, factor).Sub(origin)
		project := func(p image.Point) image.Point {
			return image.Pt(int(math.Round(m[0]*float64(p.X)+m[2])), int(math.Round(m[4]*float64(p.Y)+m[5])))
		}
		target.backdrop(ctx, image.Rectangle{Min: project(base), Max: project(end)}, cmd.Backdrop, origin, factor*m[0], target.Image.Bounds())
		return
	}
	// A quarter turn maps the text baseline onto the other pixel axis.
	// Fold fractional translation into the glyph origin before rasterizing,
	// so the normal baseline snapping and subpixel advances apply just once.
	if cmd.Text != "" && m[0] == 0 && m[4] == 0 && math.Abs(m[1]) == 1 && m[3] == -m[1] {
		x, y := math.Round(m[2]), math.Round(m[5])
		run := *cmd
		run.Dot.X += fixed.Int26_6(math.Round((m[5] - y) * m[3] * 64 / factor))
		run.Dot.Y += fixed.Int26_6(math.Round((m[2] - x) * m[1] * 64 / factor))
		cmd = &run
		m[2], m[5] = x, y
	}
	// Supersample small enlarged backgrounds from the original source.
	// Scaling an already reduced icon blurs fractional edges.
	if cmd.Image != nil && cmd.Pattern == nil && cmd.ImageClip == nil && len(cmd.Layers) == 0 &&
		cmd.ImageSize == cmd.Bounds.Size() && !cmd.Bounds.Empty() && cmd.Source == nil && !cmd.Pixelated &&
		m[1] == 0 && m[3] == 0 && m[0] >= 1 && m[4] >= 1 && (m[0] > 1 || m[4] > 1) && m[0] <= 16 && m[4] <= 16 {
		r := cmd.Image.Bounds()
		if r.Empty() {
			return
		}
		end := scaledPoint(cmd.Bounds.Max, factor).Sub(origin)
		area := m.Bounds(image.Rectangle{Min: base, Max: end})
		if !area.Overlaps(target.Image.Bounds()) {
			return
		}
		if area.Dx() <= 256 && area.Dy() <= 256 {
			hi := p.transformLayer.surface(image.Rectangle{Min: area.Min.Mul(2), Max: area.Max.Mul(2)})
			sx, sy := 2*m[0]*float64(end.X-base.X)/float64(r.Dx()), 2*m[4]*float64(end.Y-base.Y)/float64(r.Dy())
			t := f64.Aff3{sx, 0, 2*(m[0]*float64(base.X)+m[2]) - sx*float64(r.Min.X), 0, sy, 2*(m[4]*float64(base.Y)+m[5]) - sy*float64(r.Min.Y)}
			draw.BiLinear.Transform(hi, t, cmd.Image, r, draw.Over, nil)
			draw.ApproxBiLinear.Scale(target.Image, area, hi, hi.Bounds(), draw.Over, nil)
			return
		}
	}
	// A drawing that only moves is drawn where it goes, which keeps it sharp.
	if v, ok := cmd.Image.(*svg.Scalable); ok && m == affine.Translate(m[2], m[5]) && cmd.ImageSize == (image.Point{}) &&
		cmd.Pattern == nil && cmd.ImageClip == nil && len(cmd.Layers) == 0 && cmd.Source == nil {
		x, y := math.Floor(m[2]), math.Floor(m[5])
		as := drawing(cmd, scaledPoint(cmd.Bounds.Max, factor).Sub(origin).Sub(base), factor)
		as.By = [2]float64{m[2] - x, m[5] - y}
		if img := p.vectors.draw(v, as); img != nil {
			at := img.Rect.Add(base).Add(image.Pt(int(x), int(y)))
			draw.Draw(target.Image, at, img, image.Point{}, draw.Over)
			return
		}
	}
	// What is made larger is drawn at that size, so that it stays sharp.
	if k := math.Round(min(math.Hypot(m[0], m[3]), math.Hypot(m[1], m[4]))); k > 1 && k <= maxEnlarged {
		factor *= k
		origin = origin.Mul(int(k))
		m[0], m[1], m[3], m[4] = m[0]/k, m[1]/k, m[3]/k, m[4]/k
	}
	// A large picture that is turned is drawn at twice the size first, as one
	// already reduced to its size on the page would be softened a second time.
	// Then it takes the nearest pixels only, which is as sharp as Chrome is but
	// would be jagged if the transform also made it much smaller.
	var turn draw.Transformer = draw.BiLinear
	if cmd.Image != nil && cmd.Pattern == nil && len(cmd.Layers) == 0 && (m[1] != 0 || m[3] != 0) &&
		math.Abs(m[0]*m[4]-m[1]*m[3]) > 0.5 && float64(cmd.Image.Bounds().Dx()) > factor*float64(cmd.Bounds.Dx()) {
		factor *= 2
		origin = origin.Mul(2)
		m = m.Mul(affine.Matrix{0.5, 0, 0, 0, 0.5, 0})
		turn = draw.ApproxBiLinear
	}
	b := inkBounds(cmd)
	// What is too big to draw whole and is made much smaller is drawn smaller.
	if k := max(math.Hypot(m[0], m[3]), math.Hypot(m[1], m[4])); k > 0 && k < .5 &&
		float64(b.Dx())*float64(b.Dy())*factor*factor > 4<<20 {
		k = min(.5, 2*k)
		at := image.Pt(int(math.Round(float64(origin.X)*k)), int(math.Round(float64(origin.Y)*k)))
		m = m.Mul(affine.Translate(float64(at.X)/k-float64(origin.X), float64(at.Y)/k-float64(origin.Y))).Mul(affine.Matrix{1 / k, 0, 0, 0, 1 / k, 0})
		factor, origin = factor*k, at
	}
	src := image.Rectangle{Min: scaledPoint(b.Min, factor), Max: scaledPoint(b.Max, factor)}.Sub(origin).Inset(-1)
	dst := m.Bounds(src).Intersect(target.Image.Bounds())
	if dst.Empty() {
		return
	}
	inv, ok := m.Inverse()
	if !ok {
		return
	}
	// Past a thousand million times, or as far away, nothing can be told
	// apart, and the positions of pixels no longer fit the numbers they are in.
	for i := range 6 {
		if v := max(math.Abs(m[i]), math.Abs(inv[i])); !(v < 1<<30) {
			return
		}
	}
	// Near-singular transforms can map adjacent output pixels to huge,
	// overlapping source regions. Bound both scratch storage and total work.
	budget := 64 << 20
	var tile func(image.Rectangle)
	tile = func(area image.Rectangle) {
		if ctx.Err() != nil || budget <= 0 {
			return
		}
		// Include neighbouring source pixels for bilinear filtering at tile edges.
		r := inv.Bounds(area).Inset(-2).Intersect(src)
		if r.Empty() {
			return
		}
		if r.Dx() > 4096 || r.Dy() > 4096 || r.Dx()*r.Dy() > 4<<20 {
			if area.Dx() <= 1 && area.Dy() <= 1 {
				return
			}
			a, b := area, area
			if area.Dx() >= area.Dy() {
				a.Max.X = area.Min.X + area.Dx()/2
				b.Min.X = a.Max.X
			} else {
				a.Max.Y = area.Min.Y + area.Dy()/2
				b.Min.Y = a.Max.Y
			}
			tile(a)
			tile(b)
			return
		}
		budget -= r.Dx() * r.Dy()
		if budget < 0 {
			return
		}
		layer := &Canvas{Image: p.transformLayer.surface(r)}
		if cmd.Backdrop != nil {
			// A rotated backdrop reads the scene already painted behind
			// it, in the local space where the filter will run.
			local := image.Rectangle{Min: scaledPoint(cmd.Bounds.Min, factor), Max: scaledPoint(cmd.Bounds.Max, factor)}.Sub(origin).Intersect(r)
			if local.Empty() {
				return
			}
			draw.BiLinear.Transform(layer.Image.SubImage(local).(*image.RGBA), f64.Aff3(inv[:6]), target.Image, target.Image.Bounds(), draw.Src, nil)
		}
		p.command(ctx, layer, *cmd, region, origin, factor)
		if m[0] == 1 && m[1] == 0 && m[3] == 0 && m[4] == 1 {
			shift(target.Image, area, layer.Image, m[2], m[5])
			return
		}
		// A horizontal skew moves each scanline by a constant amount.
		// Sample the transform at the centres of its pixels.
		if m[0] == 1 && m[3] == 0 && m[4] == 1 && m[5] == 0 {
			for y := area.Min.Y; y < area.Max.Y; y++ {
				shift(target.Image, image.Rect(area.Min.X, y, area.Max.X, y+1), layer.Image, m[2]+(float64(y)+.5)*m[1], 0)
			}
			return
		}
		turn.Transform(target.Image.SubImage(area).(*image.RGBA), f64.Aff3(m[:6]), layer.Image, r, draw.Over, nil)
	}
	tile(dst)
}
