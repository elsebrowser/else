package style

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// CSS formats the values retained by the style engine, keeping relative units
// intact when their containing block is not known until layout.
func (c Computed) CSS() string { return c.written("") }

// written gives the value of one property only, if it has a name.
func (c Computed) written(only string) string {
	var out strings.Builder
	add := func(k, v string) {
		if v != "" && asked(k, only) {
			fmt.Fprintf(&out, "%s: %s;\n", k, v)
		}
	}
	ink := c.currentColour()
	fallback := func(value, def string) string {
		if value == "" {
			return def
		}
		return value
	}
	content := contentText(c.Content)
	if strings.HasPrefix(content, "image-set(") || strings.HasPrefix(content, "-webkit-image-set(") {
		content = computedImage(&c, content)
	}
	add("content", content)
	add("will-change", fallback(c.WillChange, "auto"))
	add("display", c.DisplayText())
	add("position", fallback(c.Position, "static"))
	if c.Overlay {
		add("overlay", "auto")
	} else {
		add("overlay", "none")
	}
	if c.ZSet {
		add("z-index", strconv.Itoa(c.ZIndex))
	} else {
		add("z-index", "auto")
	}
	add("color", colourText(ink))
	add("background-color", colourText(colour.AsWritten(c.Background, c.writtenBackground)))
	add("outline-style", fallback(c.Outline.Style, "none"))
	if c.Outline.Style == "auto" && c.Outline.Colour == nil && !c.Outline.Current {
		add("outline-color", "auto")
	} else if c.Outline.Colour != nil {
		add("outline-color", colourText(colour.AsWritten(*c.Outline.Colour, c.Outline.written)))
	} else {
		add("outline-color", colourText(ink))
	}
	add("outline-width", strconv.FormatFloat(c.Outline.Width, 'f', -1, 64)+"px")
	family := "sans-serif"
	if c.Mono {
		family = "monospace"
	}
	add("font-family", fallback(c.Families, family))
	add("font-size", value.FormatNumber(c.Size)+"px")
	add("font-weight", value.FormatNumber(cmp.Or(c.exactWeight, float64(c.Weight))))
	add("font-variation-settings", c.Settings)
	add("-webkit-font-smoothing", fallback(c.Smoothing, "auto"))
	add("font-kerning", fallback(c.Kerning, "auto"))
	if c.oblique != "" {
		add("font-style", c.oblique)
	} else if c.Italic {
		add("font-style", "italic")
	} else {
		add("font-style", "normal")
	}
	add("line-height", fallback(c.Line.CSS(), "normal"))
	add("text-transform", fallback(c.TextTransform, "none"))
	add("direction", map[bool]string{false: "ltr", true: "rtl"}[c.RTL])
	add("unicode-bidi", fallback(c.Bidi, "normal"))
	add("text-align", fallback(c.Align, "start"))
	add("word-break", fallback(c.WordBreak, "normal"))
	add("line-break", fallback(c.LineBreak, "auto"))
	add("hyphens", fallback(c.Hyphens, "manual"))
	limits := [3]string{"auto", "auto", "auto"}
	for i, n := range c.HyphenLimits {
		if n > 0 {
			limits[i] = strconv.Itoa(n)
		}
	}
	length := 3
	if limits[2] == limits[1] {
		length = 2
		if limits[1] == "auto" {
			length = 1
		}
	}
	add("hyphenate-limit-chars", strings.Join(limits[:length], " "))
	add("text-justify", fallback(c.TextJustify, "auto"))
	add("hyphenate-character", fallback(c.HyphenMark, "auto"))
	add("text-align-all", fallback(c.Align, "start"))
	if c.matchLast {
		add("text-align-last", "match-parent")
	} else {
		add("text-align-last", fallback(c.AlignLast, "auto"))
	}
	if c.BreakSpaces && c.NoWrap {
		add("white-space", "break-spaces nowrap")
	} else if c.Space == PreLine && c.NoWrap {
		add("white-space", "preserve-breaks nowrap")
	} else if c.BreakSpaces {
		add("white-space", "break-spaces")
	} else if c.Space == Normal && c.NoWrap {
		add("white-space", "nowrap")
	} else {
		add("white-space", [...]string{"normal", "pre", "pre-wrap", "pre-line", "discard"}[c.Space])
	}
	add("overflow-wrap", fallback(c.OverflowWrap, "normal"))
	if c.NoWrap {
		add("text-wrap", "nowrap")
	} else if c.Balance {
		add("text-wrap", "balance")
	} else {
		add("text-wrap", "wrap")
	}
	if lines := c.decorations(); lines != "" {
		add("text-decoration", lines)
	}
	add("width", fallback(c.Width.CSS(), "auto"))
	add("height", fallback(c.Height.CSS(), "auto"))
	add("max-width", fallback(c.MaxWidth.CSS(), "none"))
	add("min-width", c.MinWidth.CSS())
	if c.BorderBox {
		add("box-sizing", "border-box")
	} else {
		add("box-sizing", "content-box")
	}
	edges := func(v Edges) string {
		var a []string
		for _, l := range v {
			a = append(a, fallback(l.CSS(), "0px"))
		}
		return strings.Join(a, " ")
	}
	add("margin", edges(c.Margin))
	add("padding", edges(c.Padding))
	widths, inks := c.Borders.Widths(), c.borderInks()
	if widths[0] > 0 && c.Borders[0] == c.Borders[1] && c.Borders[0] == c.Borders[2] && c.Borders[0] == c.Borders[3] {
		add("border", strconv.Itoa(widths[0])+"px "+c.Borders[0].Style+" "+colourText(inks[0]))
	} else {
		for i, side := range []string{"top", "right", "bottom", "left"} {
			if widths[i] > 0 {
				add("border-"+side, strconv.Itoa(widths[i])+"px "+c.Borders[i].Style+" "+colourText(inks[i]))
			}
		}
	}
	for i, off := range []Offset{c.Top, c.Right, c.Bottom, c.Left} {
		add([]string{"top", "right", "bottom", "left"}[i], off.CSS())
	}
	if c.Display == Flex {
		direction := "row"
		if c.Column {
			direction = "column"
		}
		if c.Reverse {
			direction += "-reverse"
		}
		add("flex-direction", direction)
		if c.FlexBalance && c.WrapReverse {
			add("flex-wrap", "wrap-reverse balance")
		} else if c.FlexBalance {
			add("flex-wrap", "balance")
		} else if c.WrapReverse {
			add("flex-wrap", "wrap-reverse")
		} else if c.Wrap {
			add("flex-wrap", "wrap")
		} else {
			add("flex-wrap", "nowrap")
		}
	}
	for i, text := range []string{c.ColumnsText, c.RowsText} {
		if text == "" {
			text = "none"
		}
		add([]string{"grid-template-columns", "grid-template-rows"}[i], text)
	}
	add("justify-content", c.Justify)
	add("align-items", c.AlignItems)
	add("row-gap", c.RowGap.CSS())
	add("column-gap", c.ColumnGap.CSS())
	add("flex-basis", c.Basis.CSS())
	add("flex-grow", value.FormatNumber(c.Grow))
	add("flex-shrink", value.FormatNumber(c.Shrink))
	return out.String()
}

// borderInks are the border colours as written.
func (c Computed) borderInks() (out [4]color.NRGBA) {
	for i, b := range c.Borders {
		out[i] = b.Written
		if !b.Explicit {
			out[i] = c.currentColour()
		}
	}
	return out
}

func colourText(v color.NRGBA) string {
	if v == (color.NRGBA{}) {
		return "transparent"
	}
	if v.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", v.R, v.G, v.B)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", v.R, v.G, v.B, v.A)
}

// contentText gives a content value the quotes that scripts expect.
func contentText(value string) string {
	switch syntax.ASCIILower(value) {
	case "", "initial", "unset":
		return "normal"
	}
	if value[0] == '"' || value[0] == '\'' {
		if text, rest, ok := syntax.Quoted(value); ok && rest == "" {
			return syntax.StringText(text)
		}
	}
	return value
}

// Variable is the value of a custom property.
// VariableNames lists the custom properties that have a value.
func (c Computed) VariableNames() []string {
	names := map[string]bool{}
	for scope := c.vars; scope != nil; scope = scope.Parent {
		for name := range scope.Values {
			names[name] = true
		}
		if scope.Shared != nil {
			for name := range scope.Shared.Values {
				names[name] = true
			}
		}
		for name := range scope.Registered {
			names[name] = true
		}
	}
	var out []string
	for name := range names {
		if _, ok := c.vars.Lookup(name); ok {
			out = append(out, PlainName(name))
		}
	}
	slices.Sort(out)
	return out
}

func (c Computed) Variable(name string) string {
	if c.vars == nil {
		return ""
	}
	value, ok := c.vars.Lookup(name)
	if ok && strings.Contains(syntax.ASCIILower(value), "currentcolor") {
		if r := c.vars.Registered[name]; r != nil {
			if part, items, valid := r.Syntax.Items(value); valid && part.Name == "<color>" {
				for i, item := range items {
					if ink, _, _, valid := c.readColour(item); valid {
						items[i] = ink.Text()
					}
				}
				value = part.Join(items)
			}
		}
	}
	if ok && value == "" {
		return " "
	}
	return value
}
