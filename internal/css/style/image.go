package style

import (
	"image/color"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/background"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

// orientPictures notes on the pictures of an element whether they are shown
// as they are stored, as its image-orientation may come after them.
func (c *Computed) orientPictures() {
	differs := func(im LayerImage) bool { return im.Src != "" && im.Unturned != c.Unturned }
	orient := func(list []LayerImage) []LayerImage {
		list = slices.Clone(list) // styles share it
		for i := range list {
			list[i].Unturned = c.Unturned
		}
		return list
	}
	if slices.ContainsFunc(c.Backgrounds.Images, differs) {
		c.Backgrounds.Images = orient(c.Backgrounds.Images)
	}
	if c.Mask != nil && slices.ContainsFunc(c.Mask.Images, differs) {
		mask := *c.Mask
		mask.Images = orient(mask.Images)
		c.Mask = &mask
	}
	if c.BorderImage != nil && differs(LayerImage{ImageSource: c.BorderImage.ImageSource}) {
		border := *c.BorderImage // styles share it
		border.Unturned = c.Unturned
		c.BorderImage = &border
	}
	c.Picture.Unturned = c.Picture.Src != "" && c.Unturned
}

// ViewArea returns the part of a picture that object-view-box shows, as its
// left, top, right and bottom, which can be outside the picture. It returns
// false for all of it.
func (c *Computed) ViewArea(w, h float64) (area [4]float64, ok bool) {
	if c.ViewBox == nil || !(w > 0 && h > 0) {
		return area, false
	}
	in := c.ViewBox.Insets
	area = [4]float64{in[3].Of(w), in[0].Of(h), w - in[1].Of(w), h - in[2].Of(h)}
	return area, area[2] > area[0] && area[3] > area[1]
}

func (c *Computed) gradient(text string, root float64) *paint.Gradient {
	ctx := background.Context{
		StopColour: c.stopColour,
		Extent:     func(v string) (paint.Extent, bool) { return c.extent(v, root) },
		Centre:     func(at *[2]paint.Extent, fields []string) ([]string, bool) { return c.centre(at, fields, root) },
	}
	return ctx.Gradient(text)
}

func (c *Computed) stopColour(v string) (color.RGBA, colour.Colour, bool) {
	if v == "currentcolor" {
		return c.Colour, c.current(), true
	}
	written, ink, _, ok := c.readColour(v)
	// rgb() is only written in the old way if it has all its channels.
	written.Legacy = written.Legacy && written.Missing == [4]bool{}
	return ink, written, ok
}

func (c *Computed) extent(v string, root float64) (paint.Extent, bool) {
	raw, negative := strings.CutPrefix(v, "-")
	d, ok := length(raw, c.Size, root, c.viewport)
	if !ok {
		return paint.Extent{}, false
	}
	e := paint.Extent{Pixels: d.Evaluate(0)}
	e.Share = d.Evaluate(1) - e.Pixels
	if negative {
		e.Share, e.Pixels = -e.Share, -e.Pixels
	}
	return e, true
}

// centre reads the position after "at", which is the middle if there is none.
func (c *Computed) centre(centre *[2]paint.Extent, fields []string, root float64) ([]string, bool) {
	at := slices.Index(fields, "at")
	*centre = [2]paint.Extent{{Share: .5}, {Share: .5}}
	if at < 0 {
		return fields, true
	}
	p, ok := c.parsePosition(strings.Join(fields[at+1:], " "), root)
	for i, d := range p {
		centre[i].Pixels = d.Evaluate(0)
		centre[i].Share = d.Evaluate(1) - centre[i].Pixels
	}
	return fields[:at], ok
}

type ObjectPosition = value.Position

func (c *Computed) parsePosition(v string, root float64) (ObjectPosition, bool) {
	return value.ParsePosition(v, c.Size, root, c.viewport)
}
