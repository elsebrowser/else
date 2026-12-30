package svg

import (
	"image"
	"image/draw"
	"math"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/lib/blur"
)

func dropShadow(src *image.RGBA, a attrs, scale float64) *image.RGBA {
	flood := a["flood-color"]
	if flood == "" {
		flood = "black"
	}
	ink, ok := colour.Parse(flood)
	opacity := a.value("flood-opacity", 1)
	sigma := a.value("stdDeviation", 2) * scale
	dx, dy := a.value("dx", 2)*scale, a.value("dy", 2)*scale
	if !ok || !(opacity > 0 && opacity <= 1 && sigma >= 0 && sigma <= 4096 && math.Abs(dx) < 4096 && math.Abs(dy) < 4096) {
		return src
	}
	bounds := src.Bounds()
	mask := image.NewAlpha(bounds)
	draw.Draw(mask, bounds, src, image.Point{}, draw.Src)
	blur.Gaussian(sigma).Alpha(mask)
	for i, v := range mask.Pix {
		mask.Pix[i] = uint8(float64(v) * opacity)
	}
	dst := image.NewRGBA(bounds)
	offset := image.Pt(int(math.Round(dx)), int(math.Round(dy)))
	draw.DrawMask(dst, bounds, image.NewUniform(ink), image.Point{}, mask, offset.Mul(-1), draw.Src)
	draw.Draw(dst, bounds, src, image.Point{}, draw.Over)
	return dst
}

// Recognise a drop shadow expressed as filter primitives. Only collapse
// the graph when each input references the expected intermediate result.
type shadowChain struct {
	stage       int
	flood, mask string
	paint       attrs
}

func (c *shadowChain) complete() bool { return c.stage == 5 }

func (c *shadowChain) add(tag string, a attrs) {
	result := a["result"]
	valid := false
	switch c.stage {
	case 0:
		valid = tag == "feFlood" && result != ""
		c.flood = result
		c.paint = a
	case 1:
		valid = tag == "feGaussianBlur" && (a["in"] == "SourceGraphic" || a["in"] == "SourceAlpha") && result != "" && result != c.flood
		c.paint["stdDeviation"] = a["stdDeviation"]
		if c.paint["stdDeviation"] == "" {
			c.paint["stdDeviation"] = "0"
		}
		c.mask = result
	case 2:
		valid = tag == "feOffset" && a["in"] == c.mask && result != "" && result != c.flood
		for _, key := range []string{"dx", "dy"} {
			v := a[key]
			if v == "" {
				v = "0"
			}
			c.paint[key] = v
		}
		c.mask = result
	case 3:
		valid = tag == "feComposite" && a["operator"] == "in" && a["in"] == c.flood && a["in2"] == c.mask && result != ""
		c.mask = result
	case 4:
		valid = tag == "feComposite" && (a["operator"] == "over" || a["operator"] == "") && a["in"] == "SourceGraphic" && a["in2"] == c.mask
	}
	if valid {
		c.stage++
	} else {
		c.stage = -1
	}
}

// Filter the previous siblings within an axis-aligned object's fill bounds.
// Mirror the backdrop at those edges before convolving each premultiplied channel.
func (l layer) blurBehind(work *int) {
	p, b := l.pen, l.box
	if b.hollow() || p.xy != 0 || p.yx != 0 || l.backdrop > 512 {
		return
	}
	x, y := p.point(b.x, b.y)
	u, v := p.point(b.x+b.scale, b.y+b.scaleY)
	area := image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(u)), int(math.Round(v))).Intersect(l.parent.Bounds())
	if area.Empty() {
		return
	}
	k := blur.Gaussian(l.backdrop)
	region := area.Inset(-k.Halo())
	n := region.Dx() * region.Dy()
	if n > min(8000000, *work/4) {
		return
	}
	*work -= 4 * n
	mask := image.NewAlpha(region)
	scratch := make([]byte, n)
	mirror := func(i, start, size int) int {
		j := (i - start) % (2 * size)
		if j < 0 {
			j += 2 * size
		}
		return start + min(j, 2*size-1-j)
	}
	for channel := range 4 {
		for y := region.Min.Y; y < region.Max.Y; y++ {
			sy := mirror(y, area.Min.Y, area.Dy())
			for x := region.Min.X; x < region.Max.X; x++ {
				sx := mirror(x, area.Min.X, area.Dx())
				mask.Pix[mask.PixOffset(x, y)] = l.parent.Pix[l.parent.PixOffset(sx, sy)+channel]
			}
		}
		k.AlphaWithScratch(mask, scratch)
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				i := l.parent.PixOffset(x, y) + channel
				a := int(l.opacity)
				l.parent.Pix[i] = uint8((int(l.parent.Pix[i])*(255-a) + int(mask.Pix[mask.PixOffset(x, y)])*a + 127) / 255)
			}
		}
	}
}
