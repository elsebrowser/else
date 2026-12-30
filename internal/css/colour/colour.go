// Package colour parses CSS colours and converts between colour spaces.
package colour

import (
	"image/color"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Parse reads a colour in the form that is painted, with its channels
// multiplied by its opacity.
func Parse(value string) (color.RGBA, bool) {
	c, _, ok := ParseWritten(value)
	return c, ok
}

// ParseWritten also gives the channels as written, which the painted form
// is too coarse to recover.
func ParseWritten(value string) (color.RGBA, color.NRGBA, bool) {
	c, ok := Read(value, Context{})
	written := c.NRGBA()
	return painted(written), written, ok
}

// ParseWithCurrent is like ParseWritten, with currentcolor resolved against
// the element's current colour.
func ParseWithCurrent(value string, current color.NRGBA) (color.RGBA, color.NRGBA, bool) {
	ink := Opaque(current)
	c, ok := Read(value, Context{Current: &ink})
	written := c.NRGBA()
	return painted(written), written, ok
}

func painted(c color.NRGBA) color.RGBA { return color.RGBAModel.Convert(c).(color.RGBA) }

// AsWritten is the written form of a painted colour, or the nearest to it
// when the colour has changed since.
func AsWritten(c color.RGBA, written color.NRGBA) color.NRGBA {
	if painted(written) == c {
		return written
	}
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

// LightDark replaces each light-dark(a, b) with the colour for the scheme.
func LightDark(value string, dark bool) string {
	for range 16 {
		if !strings.Contains(value, "(") {
			break
		}
		at := strings.Index(syntax.ASCIILower(value), "light-dark(")
		if at < 0 {
			break
		}
		args, rest, ok := syntax.FunctionArgs(value[at+len("light-dark"):])
		pair := syntax.SelectorList(args)
		if !ok || len(pair) != 2 {
			break
		}
		choice := pair[0]
		if dark {
			choice = pair[1]
		}
		choice = strings.TrimSpace(choice)
		// No image, where one of the two might be, is a clear one.
		if strings.EqualFold(choice, "none") {
			choice = "image(transparent)"
		}
		value = value[:at] + choice + rest
	}
	return value
}
