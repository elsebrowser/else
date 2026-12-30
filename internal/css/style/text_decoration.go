package style

import (
	"image/color"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/render/typography"
)

// Thickness is text-decoration-thickness. The zero value is auto.
type Thickness struct {
	Length
	FromFont bool
}

// TextLine is a line on some text. The element that asks for the line decides
// how it looks and how far below the text it is, whatever is inside the element.
type TextLine struct {
	Inset          *[2]Length
	Apart          bool   // text-decoration-inset is auto, so it stops short of what is beside it
	Kind           string // underline, overline or line-through
	Style          string // double, dotted, dashed or wavy, or empty for solid
	Colour         color.RGBA
	ExplicitColour bool // selection colour only replaces currentColor
	Thickness      float64
	Auto           bool    // as thick as suits the text's size, which Thickness is for
	FromFont       bool    // as thick as the font says, or as Thickness if it doesn't
	Size           float64 // of the text of the element that asks for the line
	Position       string  // text-underline-position: under, from-font, or empty for auto
	Beside         string  // the side that text-underline-position names for vertical text, if any
	Offset         float64 // text-underline-offset
	Placed         bool    // text-underline-offset isn't auto
	zoom           float64 // that of the element that asks for the line
}

func (c *Computed) lineThickness(v string, root float64) (Thickness, bool) {
	switch v {
	case "auto":
		return Thickness{}, true
	case "from-font":
		return Thickness{FromFont: true}, true
	}
	d, ok := length(v, c.Size, root, c.viewport)
	return Thickness{Length: d}, ok
}

// setLineColour keeps text-decoration-color as written, as the text's colour may
// be declared after it. It reports whether the value is a colour.
func (c *Computed) setLineColour(v string) bool {
	if v == "currentcolor" || v == "initial" {
		c.lineColour = ""
		return true
	}
	_, _, ok := colour.ParseWithCurrent(v, color.NRGBA{A: 255})
	if ok {
		c.lineColour = v
	}
	return ok
}

// setLineStyle reads text-decoration-style.
func (c *Computed) setLineStyle(v string) bool {
	switch v {
	case "solid", "initial":
		c.lineStyle = ""
	case "double", "dotted", "dashed", "wavy":
		c.lineStyle = v
	default:
		return false
	}
	return true
}

// line returns one of the lines that a style asks for. A thickness in the style
// is cut to whole pixels here. The automatic one, a tenth of the text's size, keeps its
// fraction, as it counts towards the gap below the text. Chrome does the same.
func (c *Computed) line(kind string) TextLine {
	l := TextLine{Inset: c.decorationInset, Kind: kind, Style: c.lineStyle, Colour: c.Fill(), Size: c.Size, Thickness: c.Size / 10, Auto: !c.thickness.Set, FromFont: c.thickness.FromFont, zoom: c.Zoom}
	if c.thickness.Set {
		l.Thickness = math.Floor(c.thickness.CSSPixels(c.Size))
	}
	if l.Inset == &autoInset {
		l.Inset, l.Apart = nil, true
	}
	l.Thickness = LineThicknesses.Clamp(l.Thickness)
	if c.TextStrokeColour != nil && c.TextStrokeWidth.Value > 0 && c.TextStrokeColour.A > 0 {
		l.Colour = *c.TextStrokeColour
	}
	if c.lineColour != "" {
		if ink, _, ok := colour.ParseWithCurrent(c.lineColour, c.currentColour()); ok {
			l.Colour, l.ExplicitColour = ink, true
		}
	}
	l.Beside = c.UnderlineSide
	l.Position = c.UnderlineFrom
	if kind == "underline" {
		l.Offset, l.Placed = c.UnderlineOffset.Used(c.Size)
	}
	return l
}

// decorated gives a box the lines of the one it is inside, and then its own.
func (c *Computed) decorated(parent *Computed) {
	c.Lines = nil
	if parent != nil && !c.OwnLinesOnly() {
		c.Lines = parent.Lines
	}
	own := c.ownLines()
	if len(own) == 0 || c.Contents {
		return // an element with no box has no text of its own for a line to be on
	}
	c.Lines = slices.Clip(c.Lines)
	for _, l := range own {
		c.Lines = append(c.Lines, c.line(l))
	}
}

// OwnLinesOnly reports whether text-decoration on what a box is inside leaves it
// out. It does if the box is out of the flow, one item of a line or a ruby's
// annotation.
func (c *Computed) OwnLinesOnly() bool {
	if c.Contents {
		return false
	}
	switch c.Display {
	case InlineBlock, InlineFlex, InlineGrid:
		return true
	}
	return c.Detached() || c.Float != "" && c.Float != "none" || c.RubyText()
}

// autoInset stands for text-decoration-inset: auto.
var autoInset [2]Length

// decorations returns the lines on a style's text, as text-decoration-line has
// them.
func (c *Computed) decorations() string { return strings.Join(c.ownLines(), " ") }

func (c *Computed) ownLines() []string {
	var lines []string
	for _, l := range []struct {
		on   bool
		name string
	}{{c.Underline, "underline"}, {c.Overline, "overline"}, {c.LineThrough, "line-through"}} {
		if l.on {
			lines = append(lines, l.name)
		}
	}
	return lines
}

// emphasisMarks are the characters of text-emphasis-style, filled and open.
var emphasisMarks = map[string][2]string{
	"dot":           {"\u2022", "\u25e6"},
	"circle":        {"\u25cf", "\u25cb"},
	"double-circle": {"\u25c9", "\u25ce"},
	"triangle":      {"\u25b2", "\u25b3"},
	"sesame":        {"\ufe45", "\ufe46"},
}

// emphasis reads text-emphasis and its parts. A value with a word it does not
// know changes nothing.
func (c *Computed) emphasis(name, value string) {
	words := syntax.SplitValues(value, false)
	switch name {
	case "text-emphasis-position":
		under, left, sides, lines := false, false, 0, 0
		for _, word := range words {
			switch syntax.ASCIILower(word) {
			case "over", "under":
				under, lines = syntax.ASCIILower(word) == "under", lines+1
			case "left", "right":
				left, sides = syntax.ASCIILower(word) == "left", sides+1
			case "initial", "auto":
				lines++
				if len(words) > 1 {
					return
				}
			default:
				return
			}
		}
		if lines == 1 && sides <= 1 {
			c.EmphasisUnder, c.EmphasisLeft = under, left
			c.emphasisPosition, _ = Specified(name, value)
		}
		return
	case "text-emphasis-color":
		c.emphasisColour(syntax.ASCIILower(value))
		return
	}
	fill, shape, text, none, colour := "", "", "", false, ""
	for _, word := range words {
		lower := syntax.ASCIILower(word)
		switch {
		case (lower == "none" || lower == "initial") && !none && len(words) <= 2:
			none = true
		case (lower == "filled" || lower == "open") && fill == "" && text == "":
			fill = lower
		case emphasisMarks[lower] != [2]string{} && shape == "" && text == "":
			shape = lower
		case len(word) > 1 && (word[0] == '"' || word[0] == '\'') && text == "" && fill == "" && shape == "":
			quoted, _, ok := syntax.Quoted(word)
			if !ok {
				return
			}
			_, size := utf8.DecodeRuneInString(quoted)
			text = quoted[:size]
			if text == "" {
				none = true
			}
		case name == "text-emphasis" && colour == "":
			colour = lower
		default:
			return
		}
	}
	if none && (fill != "" || shape != "" || text != "") || colour != "" && !c.emphasisColour(colour) {
		return
	}
	if name == "text-emphasis" && colour == "" {
		c.EmphasisColour = nil
	}
	switch {
	case text != "":
		c.EmphasisMark, c.EmphasisStyle = text, `"`+text+`"`
	case fill != "" || shape != "":
		open := slices.Index([]string{"filled", "open"}, fill)
		if shape == "" {
			shape = "circle"
			if c.Sideways && !c.SidewaysMode {
				shape = "sesame"
			}
		}
		c.EmphasisMark = emphasisMarks[shape][max(open, 0)]
		c.EmphasisStyle = strings.TrimSpace(strings.TrimPrefix(fill+" "+shape, "filled "))
	default:
		c.EmphasisMark, c.EmphasisStyle = "", ""
	}
}

// EmphasisAfter reports whether the marks come after the text in the direction
// that lines are stacked, and not before it.
func (c *Inherited) EmphasisAfter() bool {
	switch {
	case !c.Sideways:
		auto := c.emphasisPosition == "" || c.emphasisPosition == "auto"
		return c.EmphasisUnder || auto && typography.FontLanguage(c.Language) == "zh"
	case c.VerticalRL:
		return c.EmphasisLeft
	}
	return !c.EmphasisLeft
}

func (c *Computed) emphasisColour(value string) bool {
	if value == "currentcolor" || value == "initial" {
		c.EmphasisColour = nil
		return true
	}
	v, _, ok := colour.ParseWithCurrent(value, c.currentColour())
	if ok {
		c.EmphasisColour = &v
	}
	return ok
}
