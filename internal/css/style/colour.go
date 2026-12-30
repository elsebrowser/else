package style

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// Colour reads a CSS colour with its channels multiplied by its opacity.
func Colour(value string) (color.RGBA, bool) {
	return colour.Parse(value)
}

func (c *Computed) currentColour() color.NRGBA {
	return colour.AsWritten(c.Colour, c.writtenColour)
}

// spaced gives a painted colour in the space it was written in, where kept
// is still the one that is painted.
func spaced(painted color.NRGBA, kept colour.Colour) colour.Colour {
	if kept.Space != "" && kept.NRGBA() == painted {
		return kept
	}
	return colour.Opaque(painted)
}

// current is the colour of the text in the space it was written in.
func (c *Computed) current() colour.Colour {
	return spaced(c.currentColour(), c.spacedColour)
}

func (c *Computed) background() colour.Colour {
	return spaced(colour.AsWritten(c.Background, c.writtenBackground), c.spacedBackground)
}

// readColour reads a colour on this element, whose own colour is what
// currentcolor means.
func (c *Computed) readColour(value string) (colour.Colour, color.RGBA, color.NRGBA, bool) {
	if c.linkColours != nil {
		for i, name := range []string{"linktext", "visitedtext", "activetext"} {
			if ink := c.linkColours[i]; ink.A != 0 && strings.EqualFold(name, value) {
				written := color.NRGBA(ink)
				return colour.Opaque(written), ink, written, true
			}
		}
	}
	ink := c.current()
	v, ok := colour.Read(value, colour.Context{Current: &ink, Dark: c.Dark})
	written := v.NRGBA()
	return v, color.RGBAModel.Convert(written).(color.RGBA), written, ok
}

// Following gives the computed value of a colour that is worked out from the
// colour of the text, which stays as it is written until it is used. It is
// empty for any other.
func (c Computed) Following(name string) string {
	if name != "background-color" || c.currentBackground == "" {
		return ""
	}
	text, _ := colour.Specified(syntax.ASCIILower(c.currentBackground))
	return text
}

// htmlColour parses legacy HTML colours. After named and short hex
// colours, each third of the padded input supplies one channel.
func htmlColour(raw string) (color.RGBA, bool) {
	if raw == "" {
		return color.RGBA{}, false
	}
	v := strings.Trim(raw, " \t\n\r\f")
	if strings.EqualFold(v, "transparent") {
		return color.RGBA{}, false
	}
	if len(v) == 4 && v[0] == '#' || !strings.ContainsAny(v, "#(") {
		if _, system := colour.System(strings.ToLower(v), false); !system {
			if ink, ok := Colour(v); ok {
				return ink, true
			}
		}
	}
	var digits [132]byte
	count := 0
	for _, r := range strings.TrimPrefix(v, "#") {
		if count >= 128 {
			break
		}
		if r > 0xffff {
			digits[count] = '0'
			count++
		}
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			r = '0'
		}
		digits[count] = byte(r)
		count++
	}
	for count == 0 || count%3 != 0 {
		digits[count] = '0'
		count++
	}
	width := count / 3
	start := max(0, width-8)
	for width-start > 2 && digits[start] == '0' && digits[start+width] == '0' && digits[start+2*width] == '0' {
		start++
	}
	channel := func(i int) uint8 {
		n, _ := strconv.ParseUint(string(digits[i*width+start:i*width+min(width, start+2)]), 16, 8)
		return uint8(n)
	}
	return color.RGBA{channel(0), channel(1), channel(2), 255}, true
}

func (c *Computed) HasScrollbarColour() bool { return c.scrollbarColor != "" }

// ScrollbarColours resolves inherited currentColor against the scroller.
func (c *Computed) ScrollbarColours() (thumb, track color.RGBA, custom bool) {
	if c.scrollbarColor == "" {
		return
	}
	parts := syntax.SplitValues(c.scrollbarColor, false)
	if len(parts) != 2 {
		return
	}
	_, thumb, _, ok := c.readColour(parts[0])
	_, track, _, valid := c.readColour(parts[1])
	return thumb, track, ok && valid
}
