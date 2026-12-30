package style

import (
	"cmp"
	"image/color"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/background"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

type ImageSource = background.ImageSource
type ImageMix = background.ImageMix
type LayerImage = background.LayerImage
type LayerSize = background.LayerSize
type Backgrounds = background.Backgrounds
type BackgroundLayer = background.Layer
type Mask = background.Mask

func imageSet(text string, computed *Computed) (string, background.Option, bool) {
	if computed == nil {
		return background.ImageSet(text, nil)
	}
	return background.ImageSet(text, func(source string) string { return computedColour(computed, source) })
}

// Fading a gradient against a solid colour is a weighted sum of
// premultiplied colours. With sRGB stops we can do it once per stop.
func (c *Computed) fadeLayer(text string, sheet *html.Node, root float64) (*ImageMix, *paint.Gradient) {
	var gradient *paint.Gradient
	var inks []color.RGBA
	at := -1
	mix := background.CrossFade(text, sheet, func(item string) bool {
		if _, ink, _, ok := c.readColour(item); ok {
			inks = append(inks, ink)
			return true
		}
		if gradient != nil {
			return false
		}
		gradient = c.gradient(item, root)
		at = len(inks)
		inks = append(inks, color.RGBA{})
		return gradient != nil && (gradient.Space == "" || gradient.Space == "srgb")
	})
	if mix == nil || len(inks) == 0 {
		return mix, nil
	}
	if len(inks) != len(mix.Weights) {
		return nil, nil
	}
	if gradient == nil {
		gradient = &paint.Gradient{Y: 1, Stops: []paint.ColourStop{{}, {Position: 1}}}
	}
	var solid [4]float64
	for i, ink := range inks {
		for j, v := range [4]uint8{ink.R, ink.G, ink.B, ink.A} {
			solid[j] += mix.Weights[i] * float64(v)
		}
	}
	factor := 0.
	if at >= 0 {
		factor = mix.Weights[at]
	}
	for i := range gradient.Stops {
		stop := &gradient.Stops[i]
		if stop.Hint {
			continue
		}
		ink := stop.Colour
		if stop.Current {
			ink = c.Colour
		}
		out := func(i int, v uint8) uint8 { return uint8(solid[i] + float64(v)*factor + .5) }
		stop.Colour = color.RGBA{out(0, ink.R), out(1, ink.G), out(2, ink.B), out(3, ink.A)}
		stop.Written, stop.Current = colour.Colour{}, false
	}
	return nil, gradient
}

// backgroundList is the value of a background or mask property.
type backgroundList struct {
	Backgrounds
	colour     color.RGBA
	written    color.NRGBA
	composites []string
	modes      []string
}

func (c *Computed) applyBackground(name, raw string, sheet *html.Node, root float64) {
	if name == "background" {
		c.currentBackground = ""
		value := syntax.ASCIILower(strings.TrimSpace(raw))
		if kept, ink, written, ok := c.readColour(value); ok {
			c.Backgrounds = Backgrounds{}
			c.Background, c.writtenBackground, c.spacedBackground = ink, written, kept
			if strings.Contains(value, "currentcolor") {
				c.currentBackground = value
			}
			return
		}
	}
	b, ok := c.backgrounds(name, raw, sheet, root)
	if !ok {
		return
	}
	switch name {
	case "background":
		c.Backgrounds, c.Background, c.writtenBackground = b.Backgrounds, b.colour, b.written
	case "background-attachment":
		c.Backgrounds.Fixed = b.Fixed
	case "background-image":
		c.Backgrounds.Images = b.Images
	case "background-position":
		c.Backgrounds.Positions = b.Positions
		c.Backgrounds.Logical = [2]int8{}
	case "background-size":
		c.Backgrounds.Sizes = b.Sizes
	case "background-repeat":
		c.Backgrounds.Repeats, c.Backgrounds.Fits = b.Repeats, b.Fits
	case "background-origin":
		c.Backgrounds.Origins = b.Origins
	case "background-clip":
		c.Backgrounds.Clips = b.Clips
	}
}

// applyBackgroundAxis sets where each layer is across (0) or down (1).
func (c *Computed) applyBackgroundAxis(axis int, raw string, root float64) {
	var offsets []Length
	for _, value := range syntax.SplitValues(strings.ToLower(raw), true) {
		parts := syntax.SplitValues(value, false)
		if len(parts) > 0 && (parts[0] == "x-start" || parts[0] == "x-end" || parts[0] == "y-start" || parts[0] == "y-end") {
			if (parts[0][0] == 'x') != (axis == 0) {
				return
			}
			reverse := c.Sideways && c.VerticalRL
			if (axis == 1) == c.Sideways {
				reverse = c.RTL != c.BottomUp
			}
			side := []string{"left", "top"}[axis]
			if strings.HasSuffix(parts[0], "-end") != reverse {
				side = []string{"right", "bottom"}[axis]
			}
			parts[0] = side
			value = strings.Join(parts, " ")
		}
		edge := len(parts) > 0 && !strings.ContainsAny(parts[0], "0123456789(") && parts[0] != "center"
		if edge && (parts[0] == "left" || parts[0] == "right") != (axis == 0) || len(parts) > 2 || len(parts) == 2 && !edge {
			return
		}
		other := []string{"top", "left"}[axis]
		if len(parts) == 2 {
			other += " 0px"
		}
		if axis == 0 {
			value += " " + other
		} else {
			value = other + " " + value
		}
		pos, ok := c.parsePosition(value, root)
		if !ok {
			return
		}
		offsets = append(offsets, pos[axis])
	}
	if len(offsets) == 0 {
		return
	}
	c.Backgrounds.SetAxis(axis, offsets)
	var logical int8
	switch strings.ToLower(raw) {
	case "x-start", "y-start":
		logical = -1
	case "x-end", "y-end":
		logical = 1
	}
	c.Backgrounds.Logical[axis] = logical
}

// backgrounds reads the layers of a background or mask property.
func (c *Computed) backgrounds(name, raw string, sheet *html.Node, root float64) (b backgroundList, ok bool) {
	rest, mask := strings.CutPrefix(name, "mask")
	if mask {
		name = "background" + rest
	}
	parts := syntax.SplitValues(raw, true)
	for index, value := range parts {
		if value == "" {
			return b, false
		}
		var layer LayerImage
		var size LayerSize
		pos := ObjectPosition{{Set: true, Percent: true}, {Set: true, Percent: true}}
		repeat := [2]bool{true, true}
		var fit [2]string
		origin, clip, composite, mode := "padding-box", "border-box", "add", "match-source"
		if mask {
			origin = "border-box"
		}
		var position, sizing, repeats, boxes []string
		slash, seen := false, false
		attachment := ""
		for _, part := range syntax.SplitValues(value, false) {
			lower := strings.ToLower(part)
			switch {
			case name == "background-attachment" || name == "background" && !mask && (lower == "fixed" || lower == "scroll"):
				if attachment != "" || lower != "fixed" && lower != "scroll" {
					return b, false
				}
				attachment = lower
			case name == "background-position":
				position = append(position, lower)
			case name == "background-size":
				sizing = append(sizing, lower)
			case name == "background-repeat":
				repeats = append(repeats, lower)
			case name == "background-origin" || name == "background-clip":
				boxes = append(boxes, lower)
			case strings.HasPrefix(lower, "cross-fade(") && !mask:
				if seen {
					return b, false
				}
				layer.Mix, layer.Gradient = c.fadeLayer(part, sheet, root)
				if layer.Mix == nil && layer.Gradient == nil {
					return b, false
				}
				seen = true
			case strings.HasPrefix(lower, "image-set(") || strings.HasPrefix(lower, "-webkit-image-set("):
				_, chosen, ok := imageSet(part, c)
				if seen || !ok || mask && strings.HasPrefix(chosen.Src, "#") {
					return b, false
				}
				seen = true
				layer.ImageSource = ImageSource{Sheet: sheet, Src: chosen.Src}
				if chosen.Fade != "" {
					layer.Mix, layer.Gradient = c.fadeLayer(chosen.Fade, sheet, root)
					if layer.Mix == nil && layer.Gradient == nil {
						return b, false
					}
				} else if chosen.Gradient != "" {
					layer.Gradient = c.gradient(chosen.Gradient, root)
					if layer.Gradient == nil {
						return b, false
					}
				} else if chosen.Density > 0 && chosen.Density != 1 {
					layer.Density = chosen.Density
				}
			case lower == "none" || strings.HasPrefix(lower, "url(") || background.IsGradient(lower) || background.SolidImage(lower) != "":
				if seen {
					return b, false
				}
				seen = true
				switch {
				case lower == "none":
				case strings.HasPrefix(lower, "url(") && strings.HasSuffix(lower, ")"):
					address, ok := syntax.Address(part)
					if !ok {
						return b, false
					}
					layer.ImageSource = ImageSource{Sheet: sheet, Src: address}
				default:
					layer.Gradient = c.gradient(cmp.Or(background.SolidImage(lower), lower), root)
					if layer.Gradient == nil {
						return b, false
					}
				}
			case name == "background-image":
				return
			case lower == "repeat" || lower == "no-repeat" || lower == "repeat-x" || lower == "repeat-y" || lower == "space" || lower == "round":
				repeats = append(repeats, lower)
			case lower == "padding-box" || lower == "border-box" || lower == "content-box" || (lower == "text" || lower == "border-area") && !mask:
				boxes = append(boxes, lower)
			case mask && (lower == "fill-box" || lower == "stroke-box" || lower == "view-box" || lower == "no-clip"):
				boxes = append(boxes, lower)
			case mask && (lower == "add" || lower == "subtract" || lower == "intersect" || lower == "exclude"):
				composite = lower
			case mask && (lower == "alpha" || lower == "luminance" || lower == "match-source"):
				mode = lower
			default:
				if ink, plain, ok := colour.ParseWritten(lower); ok {
					if mask || index != len(parts)-1 {
						return b, false
					}
					b.colour, b.written = ink, plain
					continue
				}
				before, after, cut := strings.Cut(lower, "/")
				if cut {
					if slash {
						return b, false
					}
					slash = true
					if before != "" {
						position = append(position, before)
					}
					if after != "" {
						sizing = append(sizing, after)
					}
				} else if slash {
					sizing = append(sizing, lower)
				} else {
					position = append(position, lower)
				}
			}
		}
		if len(position) == 3 && !mask {
			position = cssvalue.FromEdges(position) // only backgrounds take three values
			if position == nil {
				return b, false
			}
		}
		if len(position) > 0 {
			var ok bool
			pos, ok = c.parsePosition(strings.Join(position, " "), root)
			if !ok {
				return b, false
			}
		}
		if !mask && name != "background-origin" && slices.Contains(boxes, "border-area") {
			var box string
			text, area := false, false
			for _, v := range boxes {
				switch v {
				case "border-area":
					if area {
						return b, false
					}
					area = true
				case "text":
					if text {
						return b, false
					}
					text = true
				default:
					if box != "" || name == "background-clip" {
						return b, false
					}
					box = v
				}
			}
			if box == "" {
				box = "border-box"
			}
			clip = "border-area"
			if text {
				clip += " text"
			}
			boxes = []string{box, clip}
		}
		if slash && len(sizing) == 0 || len(sizing) > 2 || len(repeats) > 2 || len(boxes) > 2 {
			return b, false
		}
		if len(sizing) == 1 && (sizing[0] == "contain" || sizing[0] == "cover") {
			size.Mode = sizing[0]
		} else {
			for i, v := range sizing {
				if v == "auto" {
					continue
				}
				d, ok := length(v, c.Size, root, c.viewport)
				if !ok {
					return b, false
				}
				if i == 0 {
					size.Width = d
				} else {
					size.Height = d
				}
			}
		}
		if len(repeats) == 1 && repeats[0] == "repeat-x" {
			repeat[1] = false
		} else if len(repeats) == 1 && repeats[0] == "repeat-y" {
			repeat[0] = false
		} else if len(repeats) > 0 {
			for i := range repeat {
				v := repeats[i%len(repeats)]
				if v != "repeat" && v != "no-repeat" && v != "space" && v != "round" {
					return b, false
				}
				if repeat[i] = v != "no-repeat"; v != "repeat" && repeat[i] {
					fit[i] = v
				}
			}
		}
		for _, v := range boxes {
			if mask && (v == "fill-box" || v == "stroke-box" || v == "view-box" || v == "no-clip" && name != "background-origin") {
				continue
			}
			if v != "padding-box" && v != "content-box" && v != "border-box" && (v != "text" && v != "border-area" && v != "border-area text" || mask || name == "background-origin") {
				return b, false
			}
		}
		if len(boxes) == 2 && (boxes[0] == "text" || boxes[0] == "no-clip") {
			boxes[0], boxes[1] = boxes[1], boxes[0]
		}
		if len(boxes) > 0 {
			clip = boxes[len(boxes)-1]
			if boxes[0] != "text" && boxes[0] != "no-clip" {
				origin = boxes[0]
			}
		}
		if name == "background" || name == "background-attachment" {
			b.Fixed = append(b.Fixed, attachment == "fixed")
		}
		if name == "background" || name == "background-image" {
			b.Images = append(b.Images, layer)
		}
		if name == "background" || name == "background-size" {
			b.Sizes = append(b.Sizes, size)
		}
		if name == "background" || name == "background-position" {
			b.Positions = append(b.Positions, pos)
		}
		if name == "background" || name == "background-repeat" {
			b.Repeats = append(b.Repeats, repeat)
			b.Fits = append(b.Fits, fit)
		}
		if name == "background" || name == "background-origin" {
			b.Origins = append(b.Origins, origin)
		}
		if name == "background" || name == "background-clip" {
			b.Clips = append(b.Clips, clip)
		}
		if mask && name == "background" {
			b.composites = append(b.composites, composite)
			b.modes = append(b.modes, mode)
		}
	}
	return b, len(parts) > 0
}

// shapeImage reads the picture that shape-outside takes its shape from. It
// returns nil if the value is not one.

func (c *Computed) shapeImage(raw string, sheet *html.Node, root float64) *LayerImage {
	raw = strings.TrimSpace(raw)
	if src := background.Linked(raw); src != "" {
		return &LayerImage{ImageSource: ImageSource{Sheet: sheet, Src: src}}
	}
	lower := strings.ToLower(raw)
	if g := c.gradient(cmp.Or(background.SolidImage(lower), lower), root); g != nil {
		return &LayerImage{Gradient: g}
	}
	return nil
}

// Inheritance shares image layers. Resolve currentcolor on the receiving
// element without changing the gradient painted by its parent.
func (c *Computed) resolveGradientColours() {
	copied := false
	for i, layer := range c.Backgrounds.Images {
		g := layer.Gradient
		if g == nil {
			continue
		}
		for j, stop := range g.Stops {
			if !stop.Current || stop.Colour == c.Colour && stop.Written == c.current() {
				continue
			}
			if !copied {
				c.Backgrounds.Images = slices.Clone(c.Backgrounds.Images)
				copied = true
			}
			if g == layer.Gradient {
				clone := *g
				clone.Stops = slices.Clone(g.Stops)
				g = &clone
				c.Backgrounds.Images[i].Gradient = g
			}
			g.Stops[j].Colour, g.Stops[j].Written = c.Colour, c.current()
		}
	}
}
