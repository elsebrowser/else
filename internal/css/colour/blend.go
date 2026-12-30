package colour

import "math"

type BlendColor [3]float64

func (c BlendColor) lum() float64 { return .3*c[0] + .59*c[1] + .11*c[2] }
func (c BlendColor) sat() float64 { return max(c[0], c[1], c[2]) - min(c[0], c[1], c[2]) }
func (c BlendColor) withSat(s float64) BlendColor {
	lo, span := min(c[0], c[1], c[2]), c.sat()
	if span == 0 {
		return BlendColor{}
	}
	for i := range c {
		c[i] = (c[i] - lo) * s / span
	}
	return c
}
func (c BlendColor) withLum(l float64) BlendColor {
	delta := l - c.lum()
	for i := range c {
		c[i] += delta
	}
	lo, hi := min(c[0], c[1], c[2]), max(c[0], c[1], c[2])
	for i, v := range c {
		if lo < 0 {
			c[i] = l + (v-l)*l/(l-lo)
		} else if hi > 1 {
			c[i] = l + (v-l)*(1-l)/(hi-l)
		}
	}
	return c
}
func BlendRGB(b, s BlendColor, mode string) BlendColor {
	switch mode {
	case "hue":
		return s.withSat(b.sat()).withLum(b.lum())
	case "saturation":
		return b.withSat(s.sat()).withLum(b.lum())
	case "color":
		return s.withLum(b.lum())
	case "luminosity":
		return b.withLum(s.lum())
	}
	for i, x := range b {
		y := s[i]
		switch mode {
		case "multiply":
			s[i] = x * y
		case "screen":
			s[i] = x + y - x*y
		case "overlay", "hard-light":
			if mode == "overlay" {
				x, y = y, x
			}
			if y <= .5 {
				s[i] = 2 * x * y
			} else {
				s[i] = 1 - 2*(1-x)*(1-y)
			}
		case "soft-light":
			d := math.Sqrt(x)
			if x <= .25 {
				d = ((16*x-12)*x + 4) * x
			}
			if y <= .5 {
				s[i] = x - (1-2*y)*x*(1-x)
			} else {
				s[i] = x + (2*y-1)*(d-x)
			}
		case "darken":
			s[i] = min(x, y)
		case "lighten":
			s[i] = max(x, y)
		case "difference":
			s[i] = math.Abs(x - y)
		case "exclusion":
			s[i] = x + y - 2*x*y
		case "color-dodge":
			if x == 0 {
				s[i] = 0
			} else {
				s[i] = min(1, x/(1-y))
			}
		case "color-burn":
			if x == 1 {
				s[i] = 1
			} else {
				s[i] = 1 - min(1, (1-x)/y)
			}
		}
	}
	return s
}

// Blend unassociated channels, then apply source-over in premultiplied space.
func BlendPixels(dst, src []byte, mode string) {
	if mode == "plus-lighter" {
		for i, v := range src {
			dst[i] = uint8(min(255, int(dst[i])+int(v)))
		}
		return
	}
	for i := 0; i < len(dst); i += 4 {
		a, b := float64(src[i+3]), float64(dst[i+3])
		if a == 0 {
			continue
		}
		if b == 0 {
			copy(dst[i:i+4], src[i:i+4])
			continue
		}
		var back, front BlendColor
		for k := range 3 {
			back[k] = float64(dst[i+k]) / b
			front[k] = float64(src[i+k]) / a
		}
		mix := BlendRGB(back, front, mode)
		alpha := a + b - a*b/255
		for k := range 3 {
			v := float64(dst[i+k])*(1-a/255) + float64(src[i+k])*(1-b/255) + a*b/255*mix[k]
			dst[i+k] = uint8(min(alpha, max(0, v)) + .5)
		}
		dst[i+3] = uint8(alpha + .5)
	}
}
