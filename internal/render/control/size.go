// Package control gives form controls the sizes they have before CSS applies.
// It holds no layout state. Sizes are of the
// content box in CSS pixels, except where a function says otherwise.
package control

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// MinWidth is how narrow a native control becomes in a tight space.
const MinWidth = 24

// SelectInset is the width a closed menu keeps for its arrow and spacing,
// unless the page removes its appearance.
const SelectInset = 16

// SelectPad is the space above and below the label of such a menu.
const SelectPad = 1

// SelectIndent is how far the label of such a menu is from its left edge.
const SelectIndent = 4

// zoomed is a length of a control's own, once the zoom property applies.
func zoomed(length int, c *styles.Computed) int {
	return int(math.Round(float64(length) * c.Magnified()))
}

// count reads a positive whole number, such as a number of rows.
func count(n *html.Node, key string, otherwise int) int {
	v, _ := state.Attr(n, key)
	x, err := strconv.ParseUint(v, 10, 16)
	if err != nil || x == 0 {
		return otherwise
	}
	return int(x)
}

// scrollbar is the width Chrome leaves for one beside the columns of a text area.
const scrollbar = 16

// unaveraged are the fonts whose record of an average character Chrome does not
// trust. It looks for them as the page writes the first of its font families.
var unaveraged = []string{
	"American Typewriter", "Apple Braille", "Apple LiGothic", "Apple LiSung", "Apple Symbols", "AppleGothic", "AppleMyungjo",
	"Arial Hebrew", "Chalkboard", "Cochin", "Corsiva Hebrew", "Courier", "Euphemia UCAS", "Geneva", "Gill Sans", "Hei", "Helvetica",
	"Hoefler Text", "InaiMathi", "Kai", "Lucida Grande", "Marker Felt", "Monaco", "Mshtakan", "New Peninim MT", "Osaka", "Raanana",
	"STHeiti", "Symbol", "Times",
}

// column returns how wide a text control takes a character to be: a zero for
// the fonts that have no average, and otherwise an x, or whole pixels if more.
func column(c *styles.Computed, faces typography.Faces) (width float64, averaged bool) {
	first, _, _ := strings.Cut(c.Families, ",")
	if slices.Contains(unaveraged, strings.Trim(first, ` "'`)) {
		return faces.Advance(c.Style, '0'), false
	}
	width = faces.Advance(c.Style, 'x')
	return max(width, math.Round(width)), true
}

// fieldSize measures the displayed text, keeping space for a caret even
// when the field is empty or its placeholder uses a smaller font.
func fieldSize(n *html.Node, c *styles.Computed, faces typography.Faces) (image.Point, int) {
	text, hint := FieldText(n)
	if n.DataAtom == atom.Textarea && !hint {
		text = state.ControlValue(n)
	}
	look := &c.Inherited
	if hint && text != "" && c.Placeholder != nil {
		look = c.Placeholder
	}
	up, down := faces.Line(c.Style)
	a, d := faces.Line(look.Style)
	up, down = max(up, a), max(down, d)
	height := up + down
	if n.DataAtom == atom.Textarea && c.Line.Set {
		height = max(height, int(math.Round(c.Line.CSSPixels(c.Size))))
	}
	width, rows := 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		_, advance := faces.Measure(look.Style, line)
		width = max(width, advance.Ceil())
		rows++
	}
	return image.Pt(width+1, height*rows), down + (height-up-down)/2
}

// Textarea returns the size of a text area from its columns and rows.
func Textarea(n *html.Node, c *styles.Computed, faces typography.Faces) image.Point {
	if c.FieldContent {
		size, _ := fieldSize(n, c, faces)
		return size
	}
	cols := min(16384, count(n, "cols", 20))
	rows := min(16384, count(n, "rows", 2))
	advance, _ := column(c, faces)
	above, below := faces.Line(c.Style)
	line := float64(above + below)
	if c.Line.Set {
		line = c.Line.CSSPixels(c.Size)
	}
	width := int(math.Ceil(advance * float64(cols)))
	if c.Width.Keyword == value.MaxContent || c.Height.Keyword == value.MaxContent {
		text := state.ControlValue(n)
		if c.Width.Keyword == value.MaxContent {
			width = 0
			for row := range strings.SplitSeq(text, "\n") {
				_, a := faces.Measure(c.Style, row)
				width = max(width, a.Ceil())
			}
		}
		if c.Height.Keyword == value.MaxContent {
			rows = 1 + strings.Count(text, "\n")
		}
	}
	return image.Pt(width+zoomed(scrollbar, c), int(math.Round(float64(rows)*line)))
}

// InputKind returns the type of an input in lower case, as it was written.
func InputKind(n *html.Node) string {
	kind, _ := state.Attr(n, "type")
	return strings.ToLower(kind)
}

// TextInput returns the size of a text field that is as tall as its font, and
// the part of its height that is below the baseline. It reports false for anything but a text field.
func TextInput(n *html.Node, c *styles.Computed, faces typography.Faces) (size image.Point, descent int, ok bool) {
	if n.DataAtom != atom.Input {
		return image.Point{}, 0, false
	}
	switch InputKind(n) {
	case "button", "submit", "reset", "checkbox", "radio", "image", "file", "color", "range", "hidden":
		return image.Point{}, 0, false
	}
	if c.FieldContent {
		size, descent = fieldSize(n, c, faces)
		return size, descent, true
	}
	up, down := faces.Line(c.Style)
	// One of the characters that the size attribute counts can be the widest
	// in the font, which Chrome takes to be as wide as the font is high.
	width, averaged := column(c, faces)
	wide := float64(count(n, "size", 20)) * width
	if averaged {
		up, _ := faces.Extent(c.Style)
		wide += max(0, float64(up)-width)
	}
	if c.Width.Keyword == value.MaxContent {
		text, _ := FieldText(n)
		_, a := faces.Measure(c.Style, text)
		wide = float64(a.Ceil())
	}
	size.X = int(math.Ceil(wide - 1.0/64))
	return image.Pt(size.X, up+down), down, true
}

// Input returns the border box of an input that is not a text field, for
// when no native control stands in for it. It reports false for text fields
// and hidden inputs.
func Input(n *html.Node, c *styles.Computed, faces typography.Faces) (image.Point, bool) {
	kind := InputKind(n)
	switch kind {
	case "checkbox", "radio":
		if _, ok := state.Attr(n, "switch"); ok && kind == "checkbox" && !c.NoAppearance {
			return image.Pt(zoomed(32, c), zoomed(18, c)), true
		}
		return image.Pt(zoomed(13, c), zoomed(13, c)), true
	case "range":
		return image.Pt(zoomed(129, c), zoomed(16, c)), true
	case "color":
		return image.Pt(zoomed(44, c), zoomed(23, c)), true
	case "image":
		alt, _ := state.Attr(n, "alt")
		_, width := faces.Measure(c.Style, alt)
		return image.Pt(max(zoomed(16, c), width.Ceil()), zoomed(21, c)), true
	case "button", "submit", "reset", "file":
		_, width := faces.Measure(c.Style, ButtonLabel(n))
		return image.Pt(width.Ceil()+zoomed(16, c), zoomed(21, c)), true
	}
	return image.Point{}, false
}

// Tick reports whether an element is a checkbox or a radio button.
func Tick(n *html.Node) bool {
	if n == nil || n.DataAtom != atom.Input {
		return false
	}
	kind := InputKind(n)
	return kind == "checkbox" || kind == "radio"
}

// IsButton reports whether an element is a button, or an input that is one
// with a label.
func IsButton(n *html.Node) bool {
	kind := InputKind(n)
	return n.DataAtom == atom.Button || n.DataAtom == atom.Input && (kind == "submit" || kind == "reset" || kind == "button")
}

// FileLabel puts the picker button at inline-start and the selection
// after it. The two English labels retain their own text direction.
func FileLabel(n *html.Node, rtl bool) string {
	button, status := FileParts(n)
	if rtl {
		return status + " – " + button
	}
	return button + " – " + status
}

// FileParts is what a file input's button says, and what is beside it.
func FileParts(n *html.Node) (button, status string) {
	if _, multiple := state.Attr(n, "multiple"); multiple {
		return "Choose Files", "No files chosen"
	}
	return "Choose File", "No file chosen"
}

// ButtonLabel returns the default label for a button or file picker.
func ButtonLabel(n *html.Node) string {
	kind := InputKind(n)
	switch kind {
	case "file":
		return FileLabel(n, false)
	case "button", "submit", "reset":
	default:
		return ""
	}
	label, given := state.Attr(n, "value")
	if !given && kind != "button" {
		label = strings.ToUpper(kind[:1]) + kind[1:]
	}
	return label
}

// FieldText returns the text shown in a text field, and whether that is its
// placeholder. The text of a password is hidden. A text area with no live
// value draws its original child nodes.
func FieldText(n *html.Node) (text string, placeholder bool) {
	switch kind := InputKind(n); {
	case n.DataAtom == atom.Textarea:
		if value, live := state.Attr(n, state.ValueMark); live {
			if value != "" {
				return value, false
			}
		} else if n.FirstChild != nil {
			return "", false
		}
	case n.DataAtom != atom.Input:
		return "", false
	default:
		switch kind {
		case "button", "submit", "reset", "checkbox", "radio", "image", "file", "color", "range", "hidden",
			"date", "datetime-local", "month", "time", "week":
			return "", false
		}
		if text = state.ControlValue(n); text != "" {
			if kind == "password" {
				text = strings.Repeat("•", utf8.RuneCountInString(text))
			}
			return text, false
		}
	}
	text, _ = state.Attr(n, "placeholder")
	return text, true
}

// SelectLabel returns the text a closed menu shows: the last option
// explicitly selected, or the first enabled one if there is none.
func SelectLabel(n *html.Node) string {
	for first := range n.ChildNodes() {
		if first.Type != html.ElementNode {
			continue
		}
		if first.DataAtom == atom.Button {
			return OptionLabel(first)
		}
		break
	}
	var chosen *html.Node
	for opt := range n.Descendants() {
		if opt.DataAtom != atom.Option {
			continue
		}
		_, selected := state.Attr(opt, "selected")
		_, disabled := state.Attr(opt, "disabled")
		if opt.Parent.DataAtom == atom.Optgroup {
			_, groupDisabled := state.Attr(opt.Parent, "disabled")
			disabled = disabled || groupDisabled
		}
		if selected || chosen == nil && !disabled {
			chosen = opt
		}
	}
	if chosen == nil {
		return ""
	}
	return OptionLabel(chosen)
}

// OptionLabel returns the unqualified label or the normalized option text.
func OptionLabel(opt *html.Node) string {
	for _, a := range opt.Attr {
		if a.Namespace == "" && a.Key == "label" && a.Val != "" {
			return a.Val
		}
	}
	var b strings.Builder
	var collect func(*html.Node)
	collect = func(parent *html.Node) {
		for child := range parent.ChildNodes() {
			switch {
			case child.Type == html.TextNode:
				b.WriteString(child.Data)
			case child.DataAtom == atom.Img:
				alt, _ := state.Attr(child, "alt")
				b.WriteString(alt)
			case child.DataAtom != atom.Script:
				collect(child)
			}
		}
	}
	collect(opt)
	return strings.Join(strings.Fields(b.String()), " ")
}

// ListRows returns how many options a list of several choices has room for.
func ListRows(n *html.Node) int { return count(n, "size", 4) }

// SelectWidth sizes a menu to the selected label or the widest option.
func SelectWidth(n *html.Node, c *styles.Computed, faces typography.Faces) int {
	labelWidth := func(text string) int {
		switch c.TextTransform {
		case "uppercase":
			text = strings.ToUpper(text)
		case "lowercase":
			text = strings.ToLower(text)
		}
		_, w := faces.Measure(c.Style, text)
		return w.Ceil()
	}
	width := 0
	button := false
	for child := range n.ChildNodes() {
		if child.Type == html.ElementNode {
			button = child.DataAtom == atom.Button
			break
		}
	}
	if (button || c.FieldContent) && !formstate.ListBox(n) {
		width = labelWidth(SelectLabel(n))
	} else {
		for opt := range n.Descendants() {
			if opt.DataAtom == atom.Option {
				width = max(width, labelWidth(OptionLabel(opt)))
			}
		}
	}
	if c.NoAppearance {
		return width
	}
	return width + zoomed(SelectInset, c)
}

// PageMenu reports whether a control is a menu, which the page sizes and draws
// itself, all but the label. The platform puts that on top and opens the menu.
func PageMenu(field *forms.Control) bool {
	return field.Kind == "select" && !field.Multiple
}

// Platform reports whether the platform draws a control. The page draws the
// others itself, under a hit target or an editor.
func Platform(field *forms.Control, n *html.Node, c *styles.Computed) bool {
	switch n.DataAtom {
	case atom.Textarea:
		return false
	case atom.Button:
		// Keep the native bezel for unstyled buttons and generated titles.
		return c.PlainButton() || n.FirstChild == nil || field.Label == ""
	case atom.Input:
		return !c.NoAppearance || field.Kind != "search" && field.Kind != "text"
	}
	return true
}

// Native returns the size of the border box of a control that the platform
// draws. A hidden control has no size.
func Native(field *forms.Control, c *styles.Computed, faces typography.Faces) image.Point {
	switch field.Kind {
	case "hidden":
		return image.Point{}
	case "checkbox", "radio":
		return image.Pt(zoomed(20, c), zoomed(22, c))
	case "submit", "reset", "button":
		_, width := faces.Measure(c.Style, field.Label)
		return image.Pt(max(zoomed(82, c), width.Ceil()+zoomed(32, c)), zoomed(30, c))
	}
	return image.Pt(zoomed(180, c), zoomed(28, c))
}
