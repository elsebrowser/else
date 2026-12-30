package style

import (
	"image/color"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	counters "github.com/elsebrowser/else/internal/css/style/counter"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

func containerNames(value string) string {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "none") || syntax.WideKeyword(value) {
		return ""
	}
	return value
}

func apply(c *Computed, name, value string, root float64) {
	switch name {
	case "grid", "grid-template", "grid-lanes", "place-content", "place-items", "place-self", "flex-flow", "gap", "grid-gap", "text-wrap", "text-spacing", "columns", "size", "min-size", "max-size",
		"border-block-color", "border-block-style", "border-block-width", "border-inline-color", "border-inline-style", "border-inline-width":
		if list, ok := longhands(standardName(name), value); ok {
			for _, d := range list {
				apply(c, d.Name, d.Value, root)
			}
			return
		}
	}
	switch name {
	case "contain-intrinsic-inline-size", "contain-intrinsic-width":
		c.flowWide = name == "contain-intrinsic-inline-size"
	case "contain-intrinsic-block-size", "contain-intrinsic-height":
		c.flowTall = name == "contain-intrinsic-block-size"
	}
	name = cascade.PhysicalName(name)
	// These non-inherited properties return to their initial values
	// when a media query cancels an earlier sizing or positioning rule.
	if value == "unset" || value == "initial" {
		switch name {
		case "width", "height", "min-width", "min-height", "flex-basis":
			value = "auto"
		case "max-width", "max-height", "contain-intrinsic-width", "contain-intrinsic-height":
			value = "none"
		case "position":
			value = "static"
		default:
			if p := properties[name]; p.Initial != "" && (value == "initial" || !p.Inherited) {
				value = p.Initial
			}
		}
	}
	switch name {
	default:
		if c.GridStyle.Apply(name, value, c.Size, root, c.viewport, standardValue) {
			return
		}
		typographyProperty(c, name, value, root)
		c.boxProperty(name, value, root)
		c.FlexStyle.Apply(name, value, c.Size, root, c.viewport, Specified)
		c.positionProperty(name, value, root)
	case "field-sizing":
		c.FieldContent = value == "content"
	case "appearance", "-webkit-appearance":
		c.BaseSelect = value == "base-select"
		switch value {
		case "none", "initial", "unset":
			c.NoAppearance = true
		default:
			// Every other name stands for the usual look of the element.
			c.NoAppearance = false
		}
	case "transform-style":
		c.Preserve3D = value == "preserve-3d"
	case "backface-visibility":
		c.OneSided = value == "hidden"
	case "perspective":
		c.Perspective = 0
		if d, ok := c.offset(value, root); ok && d.Set && value != "none" {
			c.Perspective = max(1, d.Resolve(0))
		}
	case "transform-box":
		switch value {
		case "fill-box", "stroke-box", "view-box", "content-box", "border-box":
			c.TransformBox = value
		default:
			c.TransformBox = ""
		}
	case "transform-origin", "perspective-origin":
		var depth float64
		fields := syntax.SplitValues(value, false)
		if len(fields) > 3 && !(name == "perspective-origin" && len(fields) == 4) {
			return
		}
		if len(fields) == 3 && name == "transform-origin" {
			z, ok := c.offset(fields[2], root)
			if !ok || strings.Contains(fields[2], "%") {
				return
			}
			depth = z.Resolve(0)
			fields = fields[:2]
		}
		if p, ok := c.parsePosition(strings.Join(fields, " "), root); ok {
			origin := &[2]paint.Extent{}
			if name == "perspective-origin" {
				c.PerspectiveOrigin = origin
			} else {
				c.Origin, c.OriginZ = origin, depth
			}
			for i, d := range p {
				origin[i].Pixels = d.Evaluate(0)
				origin[i].Share = d.Evaluate(1) - origin[i].Pixels
			}
		}
	case "cursor":
		// Pictures are not loaded, so the keyword after them is used.
		c.Cursor = strings.TrimPrefix(value[strings.LastIndexAny(value, ", ")+1:], "-webkit-")
		if c.Cursor == "auto" {
			c.Cursor = ""
		}
	case "pointer-events":
		// The other values only differ from auto inside an SVG picture.
		c.Untouchable, c.PointerOn = value == "none", value
	case "user-select", "-webkit-user-select":
		c.UserSelect = ""
		if value == "none" || value == "all" {
			c.UserSelect = value
		}
	case "visibility":
		if value == "hidden" || value == "visible" || value == "collapse" {
			c.Invisible, c.Collapsed = value != "visible", value == "collapse"
		}
	case "outline", "outline-style", "outline-color", "outline-width", "outline-offset":
		c.outline(name, value, root)
	case "accent-color":
		if value == "auto" {
			c.accent = nil
		} else if _, ink, _, ok := c.readColour(value); ok {
			c.accent = &ink
		}
	case "color":
		// Inside its own value, currentcolor is the inherited colour.
		if kept, v, written, ok := c.readColour(value); ok {
			c.Colour, c.writtenColour, c.specifiedColour, c.spacedColour = v, written, value, kept
		} else if value == "initial" {
			// The first colour of text is that of text on the canvas.
			c.Colour, _ = colour.System("canvastext", c.Dark)
		}
	case "text-emphasis", "text-emphasis-style", "text-emphasis-color", "text-emphasis-position":
		c.emphasis(name, value)
	case "-webkit-text-stroke-color":
		if value == "currentcolor" || value == "initial" {
			c.TextStrokeColour = nil
		} else if v, _, ok := colour.ParseWithCurrent(value, c.currentColour()); ok {
			c.TextStrokeColour = &v
		}
	case "-webkit-text-stroke-width":
		if w := map[string]float64{"thin": 1, "medium": 3, "thick": 5}[value]; w > 0 {
			c.TextStrokeWidth = Length{Set: true, Value: w}
		} else if w, ok := length(value, c.Size, root, c.viewport); ok {
			c.TextStrokeWidth = w
		}
	case "-webkit-text-fill-color":
		if value == "currentcolor" || value == "initial" {
			c.TextFill = nil
		} else if v, _, ok := colour.ParseWithCurrent(value, c.currentColour()); ok {
			c.TextFill = &v
		}
	case "background-blend-mode":
		modes := syntax.SplitValues(value, true)
		for _, mode := range modes {
			switch mode {
			case "normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn", "hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity", "plus-lighter":
			default:
				return
			}
		}
		c.BlendModes = modes
	case "background-color":
		// The colour may be declared later, so resolve after the cascade.
		if strings.Contains(value, "currentcolor") {
			if kept, v, written, ok := c.readColour(value); ok {
				c.Background, c.writtenBackground, c.currentBackground, c.spacedBackground = v, written, value, kept
			}
		} else if value == "inherit" {
			// Handled with the parent's value.
		} else if value == "initial" {
			c.Background, c.writtenBackground, c.currentBackground = color.RGBA{}, color.NRGBA{}, ""
		} else if kept, v, written, ok := c.readColour(value); ok {
			c.Background, c.writtenBackground, c.currentBackground, c.spacedBackground = v, written, "", kept
		}
	case "counter-reset", "counter-increment", "counter-set":
		if _, ok := counterList(value, 0); ok {
			c.counters[slices.Index([]string{"reset", "increment", "set"}, name[len("counter-"):])] = value
		}
	case "contain", "content-visibility", "contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height":
		c.containProperty(name, value, root)
	case "list-style", "list-style-type":
		if list, ok := longhands(name, value); ok {
			apply(c, list[0].Name, syntax.ASCIILower(list[0].Value), root)
			c.ListImage.Set(list[1].Value)
			value = list[2].Value // the type
		}
		switch kind := syntax.ASCIILower(value); {
		case kind == "initial":
			c.ListStyle = "disc"
		case kind == "none" || counters.Predefined(kind) != nil && counters.Fixed(kind):
			c.ListStyle = kind
		case strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "'"):
			if _, ok := markerString(value); ok {
				c.ListStyle = value
			}
		case styleName(value):
			c.ListStyle = value
		}
	case "list-style-image":
		c.ListImage.Set(value)
	case "list-style-position":
		if value == "inside" || value == "outside" || value == "initial" {
			c.ListInside = value == "inside"
		}
	case "display":
		c.setDisplay(value)
	case "reading-flow":
		c.readingFlow = value
	case "reading-order":
		if n, err := cssvalue.WholeNumber(value); err == nil {
			c.readingOrder = n
		}
	case "display-visibility":
		if value == "none" || value == "normal" {
			c.Removed = value == "none"
		}
	}
}
