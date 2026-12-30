package animation

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// channels are the red, green and blue of a colour, multiplied by its opacity,
// which is the last. Sums of colours can be past what can be shown.
type Channels [4]float64

// readChannels also reads what wide writes.
func ReadChannels(s string) (c Channels, ok bool) {
	if n, _ := fmt.Sscanf(s, "color(srgb %g %g %g / %g)", &c[0], &c[1], &c[2], &c[3]); n != 4 {
		_, ink, ok := colour.ParseWritten(s)
		if !ok {
			return c, false
		}
		c = Channels{float64(ink.R) / 255, float64(ink.G) / 255, float64(ink.B) / 255, float64(ink.A) / 255}
	}
	for i := range 3 {
		c[i] *= min(c[3], 1)
	}
	return c, true
}

// plain returns the channels without the opacity in them.
func (c Channels) plain() Channels {
	for i := range 3 {
		if c[3] > 0 {
			c[i] /= min(c[3], 1)
		}
	}
	return c
}

func (c Channels) wide() string {
	c = c.plain()
	return fmt.Sprintf("color(srgb %g %g %g / %g)", c[0], c[1], c[2], c[3])
}

func (c Channels) Text() string {
	c = c.plain()
	level := func(v float64) uint8 { return uint8(math.Round(min(max(v, 0), 1) * 255)) }
	return colour.LegacyText(color.NRGBA{R: level(c[0]), G: level(c[1]), B: level(c[2]), A: level(c[3])})
}

// sum adds some number of a token to another, both measured from a value at
// which they do nothing.
func Sum(a, b syntax.Token, times, rest float64) (string, bool) {
	if one, ok := ReadChannels(a.Text); ok {
		two, ok := ReadChannels(b.Text)
		for i := range one {
			one[i] += two[i] * times
		}
		return one.wide(), ok
	}
	x, unit, okX := value.Dimension(a.Text)
	y, other, okY := value.Dimension(b.Text)
	if (okX || IsMath(a)) && (okY || IsMath(b)) {
		if okX && okY && unit == other {
			if unit == "%" {
				rest *= 100
			}
			return value.Plain(x+(y-rest)*times) + unit, true
		}
		if rest != 0 {
			return "", false
		}
		return "calc((" + a.Text + ") + (" + b.Text + ")*" + value.Plain(times) + ")", true
	}
	if !a.Function && !okX && a.Text == b.Text {
		return a.Text, true
	}
	if !a.Function || !b.Function || a.Folded != b.Folded || len(a.Args) != len(b.Args) {
		return "", false
	}
	switch {
	case strings.HasPrefix(a.Folded, "matrix"), a.Folded == "rotate3d", a.Folded == "perspective":
		if times == 1 {
			return AddTransform(a, b)
		}
		return "", false // Their numbers don't add up one by one.
	case strings.HasPrefix(a.Folded, "scale"):
		rest = 1
	}
	var out strings.Builder
	for i := range a.Args {
		if a.Args[i].Text == "," && b.Args[i].Text == "," {
			out.WriteString(", ")
			continue
		}
		s, ok := Sum(a.Args[i], b.Args[i], times, rest)
		if !ok {
			return "", false
		}
		if i > 0 && a.Args[i-1].Text != "," {
			out.WriteByte(' ')
		}
		out.WriteString(s)
	}
	return a.Name() + "(" + out.String() + ")", true
}
