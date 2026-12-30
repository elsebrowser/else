package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// Masked reports whether an element has a mask. A layer without an image, or
// whose image is missing, hides everything.
func (c *Computed) Masked() bool {
	if c.Mask != nil {
		for _, im := range c.Mask.Images {
			if im.Src != "" || im.Gradient != nil {
				return true
			}
		}
	}
	return false
}

// Grouped reports whether an element is painted with its contents as one
// picture, which is then filtered, clipped to a shape, masked, faded or blended with
// what is behind it.
func (c *Computed) Grouped() bool {
	return c.Fade > 0 || c.Blend != "" || len(c.Filters) > 0 || c.Masked() || c.Cut()
}

// BackdropRoot limits which painted pixels a descendant backdrop can sample.
func (c *Computed) BackdropRoot() bool {
	return c.Grouped() || c.ClipPath != nil || c.Backdrop != nil ||
		c.will("opacity", "filter", "backdrop-filter", "clip-path", "mask", "mask-image", "mask-border", "mix-blend-mode")
}

// Holds reports whether an element is what fixed boxes in it are placed in.
// A filter on the root element leaves them in the window.
func (c *Computed) Holds() bool {
	return c.Transform != nil || (c.Preserve3D || c.Perspective != 0) && !c.unmoved || (c.Filters != nil || c.Backdrop != nil) && !c.canvas || c.Enclosed() || c.promised&promisesHold != 0
}

// maskName is the standard name of a mask property, or empty for others.
func maskName(name string) string {
	name = strings.TrimPrefix(name, "-webkit-")
	switch name {
	case "mask", "mask-image", "mask-position", "mask-size", "mask-repeat", "mask-origin", "mask-clip", "mask-composite", "mask-mode":
		return name
	}
	return ""
}

var composites = map[string]string{
	"add": "add", "subtract": "subtract", "intersect": "intersect", "exclude": "exclude",
	// The names that -webkit-mask-composite has for them.
	"source-over": "add", "source-out": "subtract", "source-in": "intersect", "xor": "exclude",
}

func (c *Computed) applyMask(name, raw string, sheet *html.Node, root float64) {
	var m Mask
	if name == "mask-mode" {
		for _, v := range syntax.SplitValues(syntax.ASCIILower(raw), true) {
			switch mode := strings.TrimSpace(v); mode {
			case "alpha", "luminance", "match-source":
				m.Modes = append(m.Modes, mode)
			default:
				return
			}
		}
	} else if name == "mask-composite" {
		for _, v := range syntax.SplitValues(syntax.ASCIILower(raw), true) {
			v = composites[strings.TrimSpace(v)]
			if v == "" {
				return
			}
			m.Composites = append(m.Composites, v)
		}
	} else {
		b, ok := c.backgrounds(name, raw, sheet, root)
		if !ok {
			return
		}
		for i := range b.Images {
			b.Images[i].Mask = b.Images[i].Src != ""
		}
		m = Mask{Backgrounds: b.Backgrounds, Composites: b.composites, Modes: b.modes}
	}
	c.setMask(name, &m)
}

// setMask copies one property. Styles share masks, so each change makes a new
// one.
func (c *Computed) setMask(name string, from *Mask) {
	if name == "mask" {
		c.Mask = from
		return
	}
	if from == nil {
		from = &Mask{}
	}
	var m Mask
	if c.Mask != nil {
		m = *c.Mask
	}
	switch name {
	case "mask-mode":
		m.Modes = from.Modes
	case "mask-image":
		m.Images = from.Images
	case "mask-position":
		m.Positions = from.Positions
	case "mask-size":
		m.Sizes = from.Sizes
	case "mask-repeat":
		m.Repeats, m.Fits = from.Repeats, from.Fits
	case "mask-origin":
		m.Origins = from.Origins
	case "mask-clip":
		m.Clips = from.Clips
	case "mask-composite":
		m.Composites = from.Composites
	}
	if m.Origins == nil {
		m.Origins = []string{"border-box"}
	}
	c.Mask = &m
}
