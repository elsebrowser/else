package colour

import (
	"fmt"
	"image/color"
	"math"

	"github.com/elsebrowser/else/internal/css/value"
)

// Colour is a colour in the space it was written in, which scripts read back
// and color-mix() and relative colours work from. The hue of hsl, hwb, lch
// and oklch is in degrees, the other channels of hsl and hwb are out of 100,
// and those of srgb are out of 1 however they were written.
type Colour struct {
	Space   string // srgb, hsl, hwb, lab, lch, oklab, oklch or a space of color()
	C       [3]float64
	Alpha   float64
	Missing [4]bool // the channels written as none, the opacity last
	// Legacy is set for a name, a hex colour and a plain rgb(), hsl() or
	// hwb(), which are read back as rgb().
	Legacy bool
}

// Opaque is a legacy colour from 8-bit channels.
func Opaque(c color.NRGBA) Colour {
	return Colour{Space: "srgb", C: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, Alpha: float64(c.A) / 255, Legacy: true}
}

// channels gives a colour's channels with nothing for those that are missing.
func (c Colour) channels() [3]float64 {
	out := c.C
	for i := range out {
		if c.Missing[i] {
			out[i] = 0
		}
	}
	return out
}

func (c Colour) alpha() float64 {
	if c.Missing[3] {
		return 0
	}
	return c.Alpha
}

// NRGBA is the colour that is painted, kept inside the sRGB gamut.
func (c Colour) NRGBA() color.NRGBA {
	rgb := c.channels()
	switch c.Space {
	case "lab", "lch", "oklab", "oklch":
		// Full and zero lightness are white and black whatever the chroma,
		// and so is a lightness too close to full to tell apart.
		if rgb[0] <= 0 {
			return opaque([3]float64{}, c.alpha())
		} else if rgb[0] >= functions[c.Space][0]*(1-1e-5) {
			return opaque([3]float64{1, 1, 1}, c.alpha())
		}
	}
	if c.Space != "srgb" {
		linear, _ := toLinear(c.Space, rgb)
		rgb = each(linear, srgbGamma)
	}
	return opaque(rgb, c.alpha())
}

func opaque(rgb [3]float64, alpha float64) color.NRGBA {
	// Conversions through another space leave an error far below a step.
	channel := func(v float64) uint8 {
		if math.IsNaN(v) {
			return 0
		}
		return uint8(math.Round(math.Round(255e6*min(1, max(0, v))) / 1e6))
	}
	return color.NRGBA{channel(rgb[0]), channel(rgb[1]), channel(rgb[2]), channel(alpha)}
}

// Text is the colour as scripts read its computed value.
func (c Colour) Text() string {
	alpha := ""
	if c.Missing[3] {
		alpha = " / none"
	} else if c.Alpha < 1 {
		alpha = " / " + value.FormatNumber(max(0, c.Alpha))
	}
	part := func(i int, unit string) string {
		if c.Missing[i] {
			return "none"
		}
		return value.FormatNumber(c.C[i]) + unit
	}
	missing := c.Missing != [4]bool{}
	switch c.Space {
	case "hsl", "hwb":
		if missing {
			return c.Space + "(" + part(0, "") + " " + part(1, "%") + " " + part(2, "%") + alpha + ")"
		}
		if c.Legacy {
			return LegacyText(c.NRGBA())
		}
		c = c.To("srgb")
	case "srgb":
		if c.Legacy && !missing {
			return LegacyText(c.NRGBA())
		}
	case "lab", "lch", "oklab", "oklch":
		return c.Space + "(" + part(0, "") + " " + part(1, "") + " " + part(2, "") + alpha + ")"
	}
	return "color(" + c.Space + " " + part(0, "") + " " + part(1, "") + " " + part(2, "") + alpha + ")"
}

// LegacyText writes a colour as rgb() or rgba(), with the opacity to two
// places when they are enough to tell its steps apart.
func LegacyText(c color.NRGBA) string {
	if c.A == 255 {
		return fmt.Sprintf("rgb(%d, %d, %d)", c.R, c.G, c.B)
	}
	alpha := float64(c.A) / 255
	short := math.Round(alpha*100) / 100
	if math.Round(short*255) != float64(c.A) {
		short = math.Round(alpha*1000) / 1000
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", c.R, c.G, c.B, value.FormatNumber(short))
}

// kinds says what each channel of a space measures, so that one missing from
// a colour stays missing when the colour moves to a space with its like:
// r, g and b for the three of an RGB or XYZ space, l for lightness, c for
// chroma or saturation, h for hue, and the rest for themselves.
func kinds(space string) string {
	switch space {
	case "hsl":
		return "hcl"
	case "hwb":
		return "hwk"
	case "lab", "oklab":
		return "lAB"
	case "lch", "oklch":
		return "lch"
	}
	return "rgb"
}

// grey is whether a colour has so little chroma in a space that its hue
// means nothing, by the limits of CSS Color 4.
func grey(space string, c [3]float64) bool {
	switch space {
	case "hsl":
		return c[1] <= 1e-3
	case "hwb":
		return c[1]+c[2] >= 100-1e-3
	case "lch":
		return c[1] <= 0.0015
	case "oklch":
		return c[1] <= 0.000004
	}
	return false
}

// To moves a colour to another space. A hue that the move leaves with no
// meaning is missing, and so is a channel whose like was missing before.
func (c Colour) To(space string) Colour {
	if c.Space == space {
		return c
	}
	out := Colour{Space: space, Alpha: c.Alpha}
	out.Missing[3] = c.Missing[3]
	from := c.channels()
	switch {
	case c.Space == "lab" && space == "lch", c.Space == "oklab" && space == "oklch":
		out.C = polar(from)
	case c.Space == "lch" && space == "lab", c.Space == "oklch" && space == "oklab":
		out.C = rectangular(from)
	default:
		linear, _ := toLinear(c.Space, from)
		out.C = fromLinear(space, linear)
	}
	if hue := hueChannel(space); hue >= 0 && grey(space, out.C) {
		out.Missing[hue] = true
	}
	before, after := kinds(c.Space), kinds(space)
	for i := range 3 {
		for k := range 3 {
			if before[k] == after[i] && c.Missing[k] {
				out.Missing[i] = true
			}
		}
	}
	// Two channels that between them say what two of the other space do.
	pair := func(a, b string) {
		for _, set := range [2][2]string{{a, b}, {b, a}} {
			if i, k := indexPair(before, set[0]), indexPair(after, set[1]); i >= 0 && k >= 0 && c.Missing[i] && c.Missing[i+1] {
				out.Missing[k], out.Missing[k+1] = true, true
			}
		}
	}
	pair("AB", "ch")
	pair("wk", "cl")
	for i := range out.C {
		if out.Missing[i] {
			out.C[i] = 0
		}
	}
	return out
}

func indexPair(kinds, pair string) int {
	for i := 0; i+1 < len(kinds); i++ {
		if kinds[i:i+2] == pair {
			return i
		}
	}
	return -1
}

// luminance is the relative luminance of WCAG, for the colour as painted.
func (c Colour) luminance() float64 {
	linear, _ := toLinear(c.Space, c.channels())
	return 0.2126*linear[0] + 0.7152*linear[1] + 0.0722*linear[2]
}

// contrast is black or white, whichever stands out more against a colour.
func contrast(c Colour) Colour {
	// The contrast with white is (1.05)/(l+0.05), and with black (l+0.05)/0.05.
	if l := c.luminance(); (l+0.05)*(l+0.05) > 1.05*0.05 {
		return Colour{Space: "srgb", Alpha: 1, Legacy: true}
	}
	return Colour{Space: "srgb", C: [3]float64{1, 1, 1}, Alpha: 1, Legacy: true}
}
