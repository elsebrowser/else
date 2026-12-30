package colour

import (
	"image/color"
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// System colours for a light page and for a dark one. A deprecated name
// shares the value of the name that replaced it.
var systemColours, darkColours = map[string]color.RGBA{}, map[string]color.RGBA{}

func init() {
	base := map[string]color.RGBA{
		"canvas": {255, 255, 255, 255}, "canvastext": {0, 0, 0, 255}, "linktext": {0, 0, 238, 255}, "visitedtext": {85, 26, 139, 255},
		"activetext": {255, 0, 0, 255}, "buttonface": {239, 239, 239, 255}, "buttontext": {0, 0, 0, 255}, "buttonborder": {118, 118, 118, 255},
		"field": {255, 255, 255, 255}, "fieldtext": {0, 0, 0, 255}, "highlight": {181, 213, 255, 255}, "highlighttext": {0, 0, 0, 255},
		"selecteditem": {181, 213, 255, 255}, "selecteditemtext": {0, 0, 0, 255}, "mark": {255, 255, 0, 255}, "marktext": {0, 0, 0, 255},
		"graytext": {128, 128, 128, 255}, "accentcolor": {0, 117, 255, 255}, "accentcolortext": {255, 255, 255, 255},
	}
	dark := map[string]color.RGBA{
		"canvas": {18, 18, 18, 255}, "canvastext": {255, 255, 255, 255}, "linktext": {158, 158, 255, 255}, "visitedtext": {208, 173, 240, 255},
		"activetext": {255, 158, 158, 255}, "buttonface": {107, 107, 107, 255}, "buttontext": {255, 255, 255, 255},
		"field": {59, 59, 59, 255}, "fieldtext": {255, 255, 255, 255}, "highlight": {63, 99, 139, 255}, "highlighttext": {255, 255, 255, 255},
		"selecteditem": {63, 99, 139, 255}, "selecteditemtext": {255, 255, 255, 255},
	}
	for name, c := range base {
		systemColours[name] = c
		darkColours[name] = c
	}
	for name, c := range dark {
		darkColours[name] = c
	}
	for old, name := range map[string]string{
		"activeborder": "buttonborder", "activecaption": "canvas", "appworkspace": "canvas", "background": "canvas",
		"buttonhighlight": "buttonface", "buttonshadow": "buttonface", "captiontext": "canvastext", "inactiveborder": "buttonborder",
		"inactivecaption": "canvas", "inactivecaptiontext": "graytext", "infobackground": "canvas", "infotext": "canvastext",
		"menu": "canvas", "menutext": "canvastext", "scrollbar": "canvas", "threeddarkshadow": "buttonborder", "threedface": "buttonface",
		"threedhighlight": "buttonborder", "threedlightshadow": "buttonborder", "threedshadow": "buttonborder", "window": "canvas",
		"windowframe": "buttonborder", "windowtext": "canvastext",
	} {
		systemColours[old] = base[name]
		darkColours[old] = darkColours[name]
	}
}

// System gives a system colour by its lowercase name, for a light or a dark
// scheme.
func System(name string, dark bool) (color.RGBA, bool) {
	if dark {
		c, ok := darkColours[name]
		return c, ok
	}
	c, ok := systemColours[name]
	return c, ok
}

// Schemed writes each system colour in a value as the colour it is for a dark
// scheme, so that whatever reads the value needs to know nothing of schemes.
// Text in quotes and in url() is left alone.
func Schemed(value string, dark bool) string {
	if !dark {
		return value
	}
	var out strings.Builder
	word := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b == '#' || b == '.' || b >= 0x80
	}
	changed := false
	for i := 0; i < len(value); {
		switch b := value[i]; {
		case b == '"' || b == '\'':
			end := i + 1
			for end < len(value) && value[end] != b {
				if value[end] == '\\' {
					end++
				}
				end++
			}
			end = min(len(value), end+1)
			out.WriteString(value[i:end])
			i = end
		case word(b):
			end := i
			for end < len(value) && word(value[end]) {
				end++
			}
			name := syntax.ASCIILower(value[i:end])
			if end < len(value) && value[end] == '(' {
				if name == "url" {
					if close := strings.IndexByte(value[end:], ')'); close >= 0 {
						end += close + 1
					} else {
						end = len(value)
					}
				}
				out.WriteString(value[i:end])
			} else if c, ok := darkColours[name]; ok && c != systemColours[name] {
				out.WriteString(Opaque(color.NRGBA(c)).Text())
				changed = true
			} else {
				out.WriteString(value[i:end])
			}
			i = end
		default:
			out.WriteByte(b)
			i++
		}
	}
	if !changed {
		return value
	}
	return out.String()
}

type matrix [3][3]float64

func (m matrix) apply(v [3]float64) [3]float64 {
	var out [3]float64
	for i := range m {
		out[i] = m[i][0]*v[0] + m[i][1]*v[1] + m[i][2]*v[2]
	}
	return out
}

// Matrices from CSS Color 4, to and from CIE XYZ with a D65 white.
var (
	xyzToLinear = matrix{{12831.0 / 3959, -329.0 / 214, -1974.0 / 3959}, {-851781.0 / 878810, 1648619.0 / 878810, 36519.0 / 878810}, {705.0 / 12673, -2585.0 / 12673, 705.0 / 667}}
	linearToXYZ = matrix{{506752.0 / 1228815, 87881.0 / 245763, 12673.0 / 70218}, {87098.0 / 409605, 175762.0 / 245763, 12673.0 / 175545}, {7918.0 / 409605, 87881.0 / 737289, 1001167.0 / 1053270}}
	d50ToD65    = matrix{{0.955473421488075, -0.02309845494876471, 0.06325924320057072}, {-0.0283697093338637, 1.0099953980813041, 0.021041441191917323}, {0.012314014864481998, -0.020507649298898964, 1.330365926242124}}
	p3ToXYZ     = matrix{{608311.0 / 1250200, 189793.0 / 714400, 198249.0 / 1000160}, {35783.0 / 156275, 247089.0 / 357200, 198249.0 / 2500400}, {0, 32229.0 / 714400, 5220557.0 / 5000800}}
	a98ToXYZ    = matrix{{573536.0 / 994567, 263643.0 / 1420810, 187206.0 / 994567}, {591459.0 / 1989134, 6239551.0 / 9945670, 374412.0 / 4972835}, {53769.0 / 1989134, 351524.0 / 4972835, 4929758.0 / 4972835}}
	proToXYZ50  = matrix{{0.7977666449006423, 0.13518129740053308, 0.0313477341283922}, {0.2880748288194013, 0.711835234241873, 0.00008993693872564}, {0, 0, 0.8251046025104602}}
	rec2020XYZ  = matrix{{63426534.0 / 99577255, 20160776.0 / 139408157, 47086771.0 / 278816314}, {26158966.0 / 99577255, 472592308.0 / 697040785, 8267143.0 / 139408157}, {0, 19567812.0 / 697040785, 295819943.0 / 278816314}}
)

func signedPow(v, exponent float64) float64 {
	return math.Copysign(math.Pow(math.Abs(v), exponent), v)
}

func srgbLinear(v float64) float64 {
	if math.Abs(v) <= 0.04045 {
		return v / 12.92
	}
	return signedPow((math.Abs(v)+0.055)/1.055, 2.4) * math.Copysign(1, v)
}

func srgbGamma(v float64) float64 {
	if math.Abs(v) <= 0.0031308 {
		return v * 12.92
	}
	return math.Copysign(1.055*math.Pow(math.Abs(v), 1/2.4)-0.055, v)
}

// colourValue reads a number, a percentage of the given reference or none.
func colourValue(s string, reference float64) (float64, bool) {
	if s == "none" {
		return 0, true
	}
	v, unit, ok := value.Dimension(s)
	if unit == "%" {
		return v / 100 * reference, ok && reference != 0
	}
	return v, ok && unit == ""
}

func hueValue(s string) (float64, bool) {
	if s == "none" {
		return 0, true
	}
	v, kind, ok := value.ResolveDimension(s, nil)
	if !ok || kind != value.KindNumber && kind != value.KindAngle {
		return 0, false
	}
	h := math.Mod(v, 360)
	if h < 0 {
		h += 360
	}
	return h, ok
}

func invert(m matrix) matrix {
	a, b, c, d, e, f, g, h, i := m[0][0], m[0][1], m[0][2], m[1][0], m[1][1], m[1][2], m[2][0], m[2][1], m[2][2]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	return matrix{{(e*i - f*h) / det, (c*h - b*i) / det, (b*f - c*e) / det}, {(f*g - d*i) / det, (a*i - c*g) / det, (c*d - a*f) / det}, {(d*h - e*g) / det, (b*g - a*h) / det, (a*e - b*d) / det}}
}

var (
	d65ToD50   = invert(d50ToD65)
	xyzToP3    = invert(p3ToXYZ)
	xyzToA98   = invert(a98ToXYZ)
	xyz50ToPro = invert(proToXYZ50)
	xyzTo2020  = invert(rec2020XYZ)
)

const labKappa, labEpsilon = 24389.0 / 27, 216.0 / 24389

var labWhite = [3]float64{0.3457 / 0.3585, 1, (1 - 0.3457 - 0.3585) / 0.3585}

func each(c [3]float64, f func(float64) float64) [3]float64 {
	return [3]float64{f(c[0]), f(c[1]), f(c[2])}
}

// hueChannel is the index of a colour space's hue angle, or -1.
func hueChannel(space string) int {
	switch space {
	case "lch", "oklch":
		return 2
	case "hsl", "hwb":
		return 0
	}
	return -1
}

func polar(c [3]float64) [3]float64 {
	hue := math.Atan2(c[2], c[1]) * 180 / math.Pi
	if hue < 0 {
		hue += 360
	}
	return [3]float64{c[0], math.Hypot(c[1], c[2]), hue}
}

func rectangular(c [3]float64) [3]float64 {
	chroma, hue := max(0, c[1]), c[2]*math.Pi/180
	return [3]float64{c[0], chroma * math.Cos(hue), chroma * math.Sin(hue)}
}

// CSS Color 4 gives OKLab by way of XYZ, to more places than the matrices
// from linear sRGB that it first had.
var (
	xyzToLMS   = matrix{{0.8190224379967030, 0.3619062600528904, -0.1288737815209879}, {0.0329836539323885, 0.9292868615863434, 0.0361446663506424}, {0.0481771893596242, 0.2642395317527308, 0.6335478284694309}}
	lmsToOKLab = matrix{{0.2104542683093140, 0.7936177747023054, -0.0040720430116193}, {1.9779985324311684, -2.4285922420485799, 0.4505937096174110}, {0.0259040424655478, 0.7827717124575296, -0.8086757549230774}}
	lmsToXYZ   = invert(xyzToLMS)
	okLabToLMS = invert(lmsToOKLab)
)

// hslToRGB is the conversion in CSS Color 4, with the hue in degrees and the
// others out of 100. Nothing is kept within the gamut.
func hslToRGB(c [3]float64) [3]float64 {
	saturation, lightness := c[1]/100, c[2]/100
	a := saturation * min(lightness, 1-lightness)
	var rgb [3]float64
	for i, n := range [...]float64{0, 8, 4} {
		k := math.Mod(n+c[0]/30, 12)
		if k < 0 {
			k += 12
		}
		rgb[i] = lightness - a*max(-1, min(k-3, 9-k, 1))
	}
	return rgb
}

// rgbToHSL is its inverse. A colour far outside the gamut has a negative
// saturation, which turned is the hue opposite: turned is false to leave it.
func rgbToHSL(rgb [3]float64, turned bool) [3]float64 {
	high, low := max(rgb[0], rgb[1], rgb[2]), min(rgb[0], rgb[1], rgb[2])
	hue, saturation, lightness, d := 0.0, 0.0, (high+low)/2, high-low
	if d != 0 {
		if lightness != 0 && lightness != 1 {
			saturation = (high - lightness) / min(lightness, 1-lightness)
		}
		switch high {
		case rgb[0]:
			hue = (rgb[1] - rgb[2]) / d
			if rgb[1] < rgb[2] {
				hue += 6
			}
		case rgb[1]:
			hue = (rgb[2]-rgb[0])/d + 2
		default:
			hue = (rgb[0]-rgb[1])/d + 4
		}
		hue *= 60
	}
	if saturation < 0 && turned {
		hue, saturation = hue+180, -saturation
	}
	if hue >= 360 {
		hue -= 360
	}
	return [3]float64{hue, saturation * 100, lightness * 100}
}

// toLinear converts a colour to linear-light sRGB, which may lie outside
// the unit cube. Percentages of hsl and hwb are on a scale of 100.
func toLinear(space string, c [3]float64) ([3]float64, bool) {
	switch space {
	case "srgb":
		return each(c, srgbLinear), true
	case "srgb-linear":
		return c, true
	case "hsl":
		return each(hslToRGB(c), srgbLinear), true
	case "hwb":
		white, black := c[1]/100, c[2]/100
		if white+black >= 1 {
			grey := white / (white + black)
			return each([3]float64{grey, grey, grey}, srgbLinear), true
		}
		rgb := hslToRGB([3]float64{c[0], 100, 50})
		return each(rgb, func(v float64) float64 { return srgbLinear(v*(1-white-black) + white) }), true
	case "lch", "lab":
		if space == "lch" {
			c = rectangular(c)
		}
		f1 := (c[0] + 16) / 116
		f0, f2 := c[1]/500+f1, f1-c[2]/200
		xyz := [3]float64{(116*f0 - 16) / labKappa, c[0] / labKappa, (116*f2 - 16) / labKappa}
		if f0*f0*f0 > labEpsilon {
			xyz[0] = f0 * f0 * f0
		}
		if c[0] > labKappa*labEpsilon {
			xyz[1] = f1 * f1 * f1
		}
		if f2*f2*f2 > labEpsilon {
			xyz[2] = f2 * f2 * f2
		}
		for i := range xyz {
			xyz[i] *= labWhite[i]
		}
		return xyzToLinear.apply(d50ToD65.apply(xyz)), true
	case "oklch", "oklab":
		if space == "oklch" {
			c = rectangular(c)
		}
		lms := each(okLabToLMS.apply(c), func(v float64) float64 { return v * v * v })
		return xyzToLinear.apply(lmsToXYZ.apply(lms)), true
	case "display-p3":
		return xyzToLinear.apply(p3ToXYZ.apply(each(c, srgbLinear))), true
	case "display-p3-linear":
		return xyzToLinear.apply(p3ToXYZ.apply(c)), true
	case "a98-rgb":
		return xyzToLinear.apply(a98ToXYZ.apply(each(c, func(v float64) float64 { return signedPow(v, 563.0/256) }))), true
	case "prophoto-rgb":
		return xyzToLinear.apply(d50ToD65.apply(proToXYZ50.apply(each(c, func(v float64) float64 {
			if math.Abs(v) <= 16.0/512 {
				return v / 16
			}
			return signedPow(v, 1.8)
		})))), true
	case "rec2020":
		return xyzToLinear.apply(rec2020XYZ.apply(each(c, func(v float64) float64 { return signedPow(v, 2.4) }))), true
	case "xyz", "xyz-d65":
		return xyzToLinear.apply(c), true
	case "xyz-d50":
		return xyzToLinear.apply(d50ToD65.apply(c)), true
	}
	return c, false
}

// fromLinear is the inverse of toLinear.
// settle drops the error a conversion leaves, far below what can be seen, so
// that a grey still has equal red, green and blue.
func settle(v float64) float64 { return math.Round(v*1e11) / 1e11 }

func fromLinear(space string, linear [3]float64) [3]float64 {
	switch space {
	case "srgb":
		return each(linear, srgbGamma)
	case "hsl":
		return rgbToHSL(each(each(linear, srgbGamma), settle), true)
	case "hwb":
		rgb := each(each(linear, srgbGamma), settle)
		return [3]float64{rgbToHSL(rgb, false)[0], min(rgb[0], rgb[1], rgb[2]) * 100, (1 - max(rgb[0], rgb[1], rgb[2])) * 100}
	case "lab", "lch":
		xyz := d65ToD50.apply(linearToXYZ.apply(linear))
		f := each([3]float64{xyz[0] / labWhite[0], xyz[1] / labWhite[1], xyz[2] / labWhite[2]}, func(v float64) float64 {
			if v > labEpsilon {
				return math.Cbrt(v)
			}
			return (labKappa*v + 16) / 116
		})
		lab := [3]float64{116*f[1] - 16, 500 * (f[0] - f[1]), 200 * (f[1] - f[2])}
		if space == "lch" {
			return polar(lab)
		}
		return lab
	case "oklab", "oklch":
		lab := lmsToOKLab.apply(each(xyzToLMS.apply(linearToXYZ.apply(linear)), math.Cbrt))
		if space == "oklch" {
			return polar(lab)
		}
		return lab
	case "display-p3":
		return each(xyzToP3.apply(linearToXYZ.apply(linear)), srgbGamma)
	case "display-p3-linear":
		return xyzToP3.apply(linearToXYZ.apply(linear))
	case "a98-rgb":
		return each(xyzToA98.apply(linearToXYZ.apply(linear)), func(v float64) float64 { return signedPow(v, 256.0/563) })
	case "prophoto-rgb":
		return each(xyz50ToPro.apply(d65ToD50.apply(linearToXYZ.apply(linear))), func(v float64) float64 {
			if math.Abs(v) < 1.0/512 {
				return 16 * v
			}
			return signedPow(v, 1/1.8)
		})
	case "rec2020":
		return each(xyzTo2020.apply(linearToXYZ.apply(linear)), func(v float64) float64 { return signedPow(v, 1/2.4) })
	case "xyz", "xyz-d65":
		return linearToXYZ.apply(linear)
	case "xyz-d50":
		return d65ToD50.apply(linearToXYZ.apply(linear))
	}
	return linear
}
