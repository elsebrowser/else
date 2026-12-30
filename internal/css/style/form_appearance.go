package style

import (
	"image/color"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/cascade"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Buttons, text areas and text fields have these until the page changes them.
var (
	buttonFace    = color.RGBA{239, 239, 239, 255}
	buttonBorders = controlBorders("2px outset #767676")
	fieldFace     = color.RGBA{255, 255, 255, 255}
	fieldBorders  = controlBorders("1px solid #767676")
	inputBorders  = controlBorders("2px inset #767676")
	buttonPadding = Edges{{Set: true, Value: 1}, {Set: true, Value: 6}, {Set: true, Value: 1}, {Set: true, Value: 6}}
)

// coloured is whether a property can hold a colour, and so the name of a
// system colour, which depends on the element's scheme.
func coloured(name string) bool {
	switch name {
	case "background", "outline", "box-shadow", "text-shadow", "column-rule", "fill", "stroke", "text-decoration", "text-emphasis", "background-image":
		return true
	}
	return strings.Contains(name, "color") || strings.HasPrefix(name, "border")
}

// darkDefaults gives an element in a dark scheme the dark form of the colours
// that the browser gave it, before the page's own rules apply.
func (c *Computed) darkDefaults(n *html.Node, root bool) {
	system := func(name string) color.RGBA {
		ink, _ := colour.System(name, true)
		return ink
	}
	light := func(name string) color.RGBA {
		ink, _ := colour.System(name, false)
		return ink
	}
	if root && c.Colour == Initial().Colour {
		c.Colour = system("canvastext")
	}
	if n == nil {
		return
	}
	switch n.DataAtom {
	case atom.Button, atom.Input, atom.Textarea:
		if c.Background == buttonFace {
			c.Background, c.Colour = system("buttonface"), system("buttontext")
		} else if c.Background == fieldFace {
			c.Background, c.Colour = system("field"), system("fieldtext")
		}
	case atom.A:
		if c.Colour == light("linktext") {
			c.Colour = system("linktext")
		}
	}
}

func controlBorders(v string) Borders {
	var c Computed
	c.borderProperty("border", v, 16)
	return c.Borders
}

// ownFont gives a form control the font and colour that browsers do, as it
// takes none from the page around it.
func (c *Computed) ownFont() {
	c.TextIndent, c.TextTransform, c.TextShadows, c.Align = Offset{}, "", nil, ""
	c.LetterSpacing, c.WordSpacing = 0, 0
	c.Families, c.Mono, c.Size, c.sizeFixed, c.Line = "Arial", false, 40.0/3, true, Length{}
	c.Weight, c.exactWeight, c.Bold = 400, 0, false
	c.Italic, c.slope, c.oblique = false, 0, ""
	c.Colour = color.RGBA{A: 255}
}

// button sets the style of a button that the page has yet to change.
func (c *Computed) button() {
	c.Display, c.BorderBox = InlineBlock, true
	c.ownFont()
	c.Background = buttonFace
	c.Borders, c.Padding, c.usualLook = buttonBorders, buttonPadding, true
}

// bezelled reports whether a button, a menu, a text area or a text field keeps the look
// browsers give it, as the page has set neither its background nor its border.
func (c *Computed) bezelled() bool { return !c.NoAppearance && c.usualLook }

// setsLook reports whether the page gives an element a background or a border
// of its own, even one that is the same as the browser's. Each property counts
// unless its last value is revert, which leaves the browser's in place.
func (c *Computed) setsLook(ordered []cascade.Declaration) bool {
	var set map[string]bool
	for _, d := range ordered {
		name := standardName(d.Name)
		if !strings.HasPrefix(name, "background") && !strings.HasPrefix(name, "border") {
			continue
		}
		revert := strings.EqualFold(strings.TrimSpace(c.vars.Expand(d.Value)), "revert")
		if _, valid := Specified(name, d.Value); !valid {
			continue
		}
		names := []string{name}
		if s := shorthandNames[name]; s != nil {
			names = slices.Concat(s.Sets, s.Reset)
		}
		for _, name := range names {
			switch name {
			case "background-repeat", "background-blend-mode", "border-collapse", "border-spacing":
				continue // these change nothing in the look of a control
			}
			if side, ok := strings.CutPrefix(name, "border-"); ok {
				name = cascade.PhysicalName("border-" + physicalBorder(side))
			}
			if set == nil {
				set = map[string]bool{}
			}
			set[name] = !revert
		}
	}
	for _, own := range set {
		if own {
			return true
		}
	}
	return false
}

// PlainButton reports whether a button has its default look and padding.
func (c *Computed) PlainButton() bool { return c.bezelled() && c.Padding == buttonPadding }

// BlockAlign returns the side that blocks in an element go to when they leave
// room beside them, as they do in a center element, or "" for no change.
func (c *Computed) BlockAlign() string {
	if c.markup {
		return c.Align
	}
	return ""
}

// Bezel gives a button, a menu, a text area or a text field the look browsers draw while
// the page has set neither its background nor its border, which is a thin,
// rounded edge. It is only for painting, as the control is laid out with the
// border it has in CSS.
func (c *Computed) Bezel() bool {
	if !c.bezelled() {
		return false
	}
	for i := range c.Borders {
		c.Borders[i].SpecifiedWidth, c.Borders[i].Style = 1, "solid"
	}
	round := Length{Set: true, Value: 2.5}
	c.Corners = &Corners{{round, round}, {round, round}, {round, round}, {round, round}}
	return true
}
