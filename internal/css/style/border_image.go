package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/background"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// BorderImage is a picture cut into nine pieces, which are drawn in place of
// the border. The sides are in the order top, right, bottom, left.
type BorderImage struct {
	ImageSource
	Gradient *paint.Gradient // in place of an address
	Slice    [4]Length       // from each edge of the picture, in its own pixels
	Fill     bool            // draw the middle piece too
	Width    [4]BorderImageSize
	Outset   [4]BorderImageSize
	Repeat   [2]string // of the horizontal and vertical pieces
}

// BorderImageSize is a length, or a multiple of the width of the border if the
// length isn't set. It can be auto for a width: that of the slice.
type BorderImageSize struct {
	Length
	Times float64
}

// Used is the size in pixels, for a side with a border of a width. A percentage
// is of the base.
func (s BorderImageSize) Used(border int, base float64) float64 {
	if s.Set {
		return s.Evaluate(base)
	}
	return s.Times * float64(border)
}

func initialBorderImage() *BorderImage {
	b := &BorderImage{Repeat: [2]string{"stretch", "stretch"}}
	for i := range 4 {
		b.Slice[i] = Length{Set: true, Percent: true, Value: 100}
		b.Width[i].Times = 1
	}
	return b
}

// borderImage applies border-image or one of its parts.
func (c *Computed) borderImage(name, raw string, sheet *html.Node, root float64) {
	b := initialBorderImage()
	if name == "border-image" {
		t, ok := syntax.Tokens(raw)
		if !ok || len(t) == 0 {
			return
		}
		sh := shorthandNames["border-image"]
		parts, ok := sh.Split(t)
		if !ok {
			return
		}
		for i, part := range sh.Sets {
			c.borderImagePart(b, part, parts[i], sheet, root)
		}
		if *b == *initialBorderImage() {
			b = nil
		}
	} else {
		value, ok, _ := standardValue(name, raw)
		if !ok {
			return
		}
		if c.BorderImage != nil {
			*b = *c.BorderImage
		}
		c.borderImagePart(b, name, value, sheet, root)
	}
	c.BorderImage = b
}

func (c *Computed) borderImagePart(b *BorderImage, name, value string, sheet *html.Node, root float64) {
	switch name {
	case "border-image-source":
		if b.ImageSource = (ImageSource{Src: background.Linked(value)}); b.Src != "" {
			b.Sheet = sheet
		}
		b.Gradient = c.gradient(syntax.ASCIILower(value), root)
		return
	case "border-image-repeat":
		b.Repeat[0], b.Repeat[1], _ = strings.Cut(value, " ")
		if b.Repeat[1] == "" {
			b.Repeat[1] = b.Repeat[0]
		}
		return
	}
	fields := syntax.SplitValues(borderImageEdges(value), false)
	if name == "border-image-slice" {
		b.Fill = len(fields) > 4
	}
	if len(fields) < 4 {
		return
	}
	for i, field := range fields[:4] {
		size := BorderImageSize{Length: Length{Set: true, Auto: true}}
		if field != "auto" {
			if x, ok := transform.ScaleFactor(field); ok && !strings.HasSuffix(field, "%") {
				size = BorderImageSize{Times: max(0, x)}
			} else if l, ok := length(field, c.Size, root, c.viewport); ok {
				size.Length = l
			} else {
				continue
			}
		}
		switch name {
		case "border-image-slice":
			if b.Slice[i] = size.Length; !size.Set {
				b.Slice[i] = Length{Set: true, Value: size.Times}
			}
		case "border-image-width":
			b.Width[i] = size
		case "border-image-outset":
			b.Outset[i] = size
		}
	}
}

// copyBorderImage takes a part of another style's, or all of it.
func (c *Computed) copyBorderImage(name string, from *BorderImage) {
	if name == "border-image" {
		c.BorderImage = from
		return
	}
	if from == nil {
		from = initialBorderImage()
	}
	b := initialBorderImage()
	if c.BorderImage != nil {
		*b = *c.BorderImage
	}
	switch name {
	case "border-image-source":
		b.ImageSource, b.Gradient = from.ImageSource, from.Gradient
	case "border-image-slice":
		b.Slice, b.Fill = from.Slice, from.Fill
	case "border-image-width":
		b.Width = from.Width
	case "border-image-outset":
		b.Outset = from.Outset
	case "border-image-repeat":
		b.Repeat = from.Repeat
	}
	c.BorderImage = b
}

// times is the image with its lengths multiplied, for zoom.
func (b *BorderImage) times(by float64) *BorderImage {
	if b == nil {
		return nil
	}
	out := *b
	out.Gradient = b.Gradient.Times(by)
	for i := range 4 {
		out.Width[i].Length = b.Width[i].Length.Times(by)
		out.Outset[i].Length = b.Outset[i].Length.Times(by)
	}
	return &out
}
