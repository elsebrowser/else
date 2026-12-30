package style

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/property"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	short "github.com/elsebrowser/else/internal/css/style/shorthand"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// declared is the declarations that set the properties below on an element,
// lowest first, with their lengths in pixels. The cascade keeps them only
// when scripts can read styles, as layout has no use for the text.
type declared struct {
	svg    bool
	list   []parser.Declaration
	parent *declared
}

// computedCaret is the colour of the caret, which is that of the text unless
// another is given.
func computedCaret(c *Computed, value string) string {
	value = strings.TrimSuffix(value, " auto")
	if value == "auto" {
		value = "currentcolor"
	}
	return computedColour(c, value)
}

// lengthOr is a length that has been read, or the keyword in its place.
func lengthOr(l Length, value string) string {
	if l.Set {
		return l.CSS()
	}
	return value
}

func computedColumnWidth(c *Computed, value string) string  { return lengthOr(c.ColumnWidth, value) }
func computedColumnHeight(c *Computed, value string) string { return lengthOr(c.ColumnHeight, value) }

// computedLine is the computed value of a property of the lines or the fill of an
// SVG shape, whose lengths are kept as numbers.
func (c *Computed) computedLine(name string) string {
	value := c.SVGLine[name]
	if value == "" {
		return properties[name].SVGInitial
	}
	if name != "stroke-width" && name != "stroke-dashoffset" && name != "stroke-dasharray" || value == "none" {
		return value
	}
	list := strings.Split(value, ",")
	for i, v := range list {
		if _, err := cssvalue.Number(v); err == nil {
			list[i] = v + "px"
		}
	}
	return strings.Join(list, ", ")
}

// TextInk reports whether a property is a colour that is computed as currentcolor.
func (c Computed) TextInk(name string) bool {
	switch name {
	case "color":
		return c.specifiedColour == "currentcolor"
	case "text-emphasis-color":
		return c.EmphasisColour == nil
	case "-webkit-text-fill-color":
		return c.TextFill == nil
	}
	p := properties[name]
	if !p.Ink || c.declared == nil {
		return false
	}
	value := c.declared.value(name, p.Inherited)
	return strings.EqualFold(cmp.Or(value, p.First), "currentcolor")
}

func computedAlpha(_ *Computed, value string) string {
	if x, ok := transform.ScaleFactor(value); ok {
		return cssvalue.FormatNumber(max(0, min(1, x)))
	}
	return value
}

// computedMaskPosition gives positions as distances from the left and top.
func computedMaskPosition(c *Computed, value string) string {
	if c.Mask == nil || len(c.Mask.Positions) == 0 {
		return value
	}
	out := make([]string, len(c.Mask.Positions))
	for i, p := range c.Mask.Positions {
		out[i] = p.CSS()
	}
	return strings.Join(out, ", ")
}

// Unlaid returns the computed value before layout resolves percentages
// and converts unitless line heights to pixels for getComputedStyle.
func (c Computed) Unlaid(name string) string {
	// A border with style none consumes no space, but keeps its width.
	if strings.HasPrefix(name, "border-") && strings.HasSuffix(name, "-width") {
		for i, side := range []string{"top", "right", "bottom", "left"} {
			if name == "border-"+side+"-width" {
				return strconv.Itoa(c.Borders[i].SpecifiedWidth) + "px"
			}
		}
	}
	switch name {
	case "text-emphasis-position", "white-space-collapse":
		if raw := c.declared.value(name, true); raw != "" {
			return raw
		}
	case "font-stretch":
		if raw := c.declared.value("font-width", true); raw != "" {
			return raw
		}
		return "normal"
	case "transform":
		return c.WrittenTransform()
	case "line-height":
		if c.Line.Percent {
			return cssvalue.FormatNumber(c.Line.Value / 100)
		}
		if raw := c.declared.value(name, true); raw == "0" {
			return raw
		}
	case "caret-color":
		if raw := c.declared.value(name, true); raw == "auto" || raw == "" {
			return "auto"
		}
	case "letter-spacing", "word-spacing":
		if raw := c.declared.value(name, true); strings.HasSuffix(raw, "%") {
			return raw
		}
	case "animation-duration":
		if raw := c.declared.value(name, false); raw == "auto" || raw == "" {
			return "auto"
		}
	}
	if c.TextInk(name) {
		return "currentcolor"
	}
	if text := c.Following(name); text != "" {
		return text
	}
	return c.Declared(name)
}

// WrittenTransform is the functions of a transform as they were written, or
// empty if their lengths go by the size of something else.
func (c Computed) WrittenTransform() string {
	if c.declared == nil {
		return ""
	}
	value := c.declared.value("transform", false)
	if value == "" {
		return "none"
	}
	if cssvalue.HasRelativeUnit(strings.ReplaceAll(value, "%", "")) {
		return ""
	}
	return value
}

// computedTimes gives a list of times in seconds.
func computedTimes(_ *Computed, value string) string { return resolveTimes(value, false) }
func resolveTimes(value string, keepAuto bool) string {
	list := syntax.SelectorList(value)
	for i, s := range list {
		if s = strings.TrimSpace(s); s == "auto" {
			list[i] = "0s"
			if keepAuto {
				list[i] = "auto"
			}
		} else {
			list[i] = cssvalue.FormatNumber(anim.Seconds(s)) + "s"
		}
	}
	return strings.Join(list, ", ")
}

// recorded is the names whose declarations are kept, with the shorthands.
var recorded map[string]bool

func recordedNames() map[string]bool {
	names := map[string]bool{"transform": true, "letter-spacing": true, "word-spacing": true, "line-height": true, "text-emphasis-position": true, "white-space-collapse": true}
	for name, p := range properties {
		if p.Initial == "" && !p.Ink {
			continue
		}
		names[name] = true
		for _, s := range shorthands {
			names[s.Name] = names[s.Name] || covers(s.Name, name)
		}
	}
	return names
}

func (d *declared) add(name, value string) {
	if name = standardName(name); recorded[name] {
		d.list = append(d.list, parser.Declaration{Name: name, Value: value})
	}
}

// own is the last valid declaration of a property on the element itself.
func (d *declared) own(name string) string {
	for i := len(d.list) - 1; i >= 0; i-- {
		at := d.list[i]
		if !covers(at.Name, name) {
			continue
		}
		// SVG writing directions distinguish left-to-right and right-to-left
		// even though both map to the same horizontal CSS writing mode.
		if d.svg && name == "writing-mode" {
			switch mode := syntax.ASCIILower(at.Value); mode {
			case "lr-tb", "rl-tb", "tb-rl":
				return mode
			}
		}
		value, ok := Specified(at.Name, at.Value)
		if !ok {
			continue
		}
		for _, part := range split(at.Name, value, false) {
			if part.Name != name {
				continue
			}
			if name == "text-combine-upright" && part.Value == "digits" {
				return "digits 2"
			}
			// Percent spacing is a computed value even before line layout
			// supplies a basis for it.
			if (name == "letter-spacing" || name == "word-spacing") && strings.HasSuffix(part.Value, "%") {
				return part.Value
			}
			// Preserve valid values whose visible effect depends on the box,
			// its contents or a background image.
			switch name {
			case "white-space-collapse", "text-overflow", "backdrop-filter", "background-attachment", "background-clip", "text-decoration-line", "text-decoration-thickness":
				return part.Value
			}
			if supportsDeclaration(name, part.Value) {
				return part.Value
			}
		}
	}
	return ""
}

// value is empty when the property has its initial value.
func (d *declared) value(name string, inherited bool) string {
	for ; d != nil; d = d.parent {
		switch value := d.own(name); value {
		case "", "unset", "revert", "revert-layer", "revert-rule":
			if !inherited {
				return ""
			}
		case "initial":
			return ""
		case "inherit":
		default:
			return value
		}
	}
	return ""
}

// Declared is the computed value of a property that Resolved leaves out or
// gives only in part. It is empty when the value is not known.
func (c Computed) Declared(name string) string {
	if c.declared != nil && c.declared.svg {
		if value, ok := c.presentation(name); ok {
			return value
		}
	}
	if name == "justify-items" && c.JustifyLegacy {
		return "legacy " + c.JustifyItems
	}
	switch name {
	case "text-emphasis-color":
		if c.EmphasisColour == nil {
			return colour.LegacyText(c.currentColour())
		}
	case "text-decoration-skip-spaces":
		return cmp.Or(c.SkipSpaces, "start end")
	case "text-decoration-inset":
		switch v := c.decorationInset; v {
		case nil:
			return "0px"
		case &autoInset:
			return "auto"
		default:
			return property.TidyPair(v[0].CSS() + " " + v[1].CSS())
		}
	case "content-visibility":
		return cmp.Or(c.Visibility, "visible")
	case "clip":
		if c.ClipRect != nil {
			var edges []string
			for _, edge := range c.ClipRect {
				v := "auto"
				if !edge.Auto {
					v = cssvalue.FormatNumber(edge.At) + "px"
				}
				edges = append(edges, v)
			}
			return "rect(" + strings.Join(edges, ", ") + ")"
		}
	case "fill":
		return cmp.Or(c.SVGFill, "black")
	case "stroke":
		return cmp.Or(c.SVGStroke, "none")
	case "border-collapse":
		if c.CollapseBorders {
			return "collapse"
		}
		return "separate"
	case "border-spacing":
		x, y := c.BorderSpacing[0].CSS(), c.BorderSpacing[1].CSS()
		if x == "" {
			return "0px"
		}
		if x == y {
			return x
		}
		return x + " " + y
	case "caption-side":
		if c.CaptionBottom {
			return "bottom"
		}
		return "top"
	case "empty-cells":
		if c.EmptyHidden {
			return "hide"
		}
		return "show"
	case "table-layout":
		if c.TableFixed {
			return "fixed"
		}
		return "auto"
	case "list-style-type":
		if c.ListStyle == "" {
			return "disc"
		}
		return c.ListStyle
	case "text-wrap-mode":
		if c.NoWrap || c.Space == Pre {
			return "nowrap"
		}
		return "wrap"
	case "white-space-collapse":
		switch {
		case c.Space == Discard:
			return "discard"
		case c.BreakSpaces:
			return "break-spaces"
		case c.Space == PreLine:
			return "preserve-breaks"
		case c.Space != Normal:
			return "preserve"
		}
		return "collapse"
	case "text-wrap-style":
		if c.Balance {
			return "balance"
		}
		return cmp.Or(c.WrapStyle, "auto")
	}
	if properties[name].SVGInitial != "" {
		return c.computedLine(name)
	}
	if name == "fill" || name == "stroke" {
		paint := cmp.Or(c.SVGFill, "rgb(0, 0, 0)")
		if name == "stroke" {
			paint = cmp.Or(c.SVGStroke, "none")
		}
		if ink, _, _, ok := c.readColour(paint); ok {
			return ink.Text()
		}
		return paint
	}
	switch name {
	case "outline-offset":
		if c.Outline.Inset {
			return "inset"
		}
		return cssvalue.FormatNumber(c.Outline.Offset) + "px"
	case "column-rule-width":
		width := c.ColumnRule.Width()
		if c.ColumnRule == (border{}) {
			width = 3
		}
		return strconv.Itoa(width) + "px"
	}
	name = c.scrollSide(c.overflowAxis(name))
	p := properties[name]
	if p.Initial == "" || c.declared == nil {
		return ""
	}
	value := c.declared.value(name, p.Inherited)
	switch name {
	case "overflow-x", "overflow-y":
		return c.computedOverflow(name, value)
	case "border-image-width", "text-decoration-thickness", "text-underline-offset":
		value = plainPercentage(value)
	case "translate":
		if strings.Contains(value, " + 0px)") {
			parts := syntax.SplitValues(value, false)
			for i, part := range parts {
				parts[i] = plainPercentage(part)
			}
			value = strings.Join(parts, " ")
		}
	case "text-decoration-line":
		if lines := c.decorations(); value == "" && lines != "" { // the browser's own style
			return lines
		}
	case "list-style-position":
		if c.ListInside {
			return "inside"
		}
		return "outside"
	case "visibility":
		if c.Collapsed {
			return "collapse"
		}
	case "float":
		if value == "" {
			value = c.Float
		}
	case "baseline-source":
		return cmp.Or(c.BaselineSource, "auto")
	case "vertical-align":
		if value == "" {
			value = cmp.Or(c.BaselineShift, c.Vertical)
		}
	case "cursor":
		if value == "" {
			value = c.Cursor // the browser's own style
		}
	case "justify-items":
		if strings.Contains(value, "legacy") {
			value = "normal" // the parent's is not legacy
		}
	case "text-decoration-color", "caret-color", "column-rule-color":
		if value == "" {
			value = p.Initial
		}
	}
	if value == "" {
		return p.Initial
	}
	if name == "animation-duration" && c.Declared("animation-timeline") != "auto" {
		return resolveTimes(cmp.Or(value, "auto"), true)
	}
	if p.Computed != property.AsDeclared {
		return computations[p.Computed](&c, value)
	}
	return value
}

// plainPercentage leaves out a zero length that is added to a percentage. A
// zero percentage still participates in resolving a length.
func plainPercentage(value string) string {
	if rest, ok := strings.CutPrefix(value, "calc("); ok {
		if pct, ok := strings.CutSuffix(rest, " + 0px)"); ok && strings.HasSuffix(pct, "%") && !strings.Contains(pct, " ") {
			return pct
		}
	}
	return value
}

// A visible axis becomes auto when the other scrolls. A clipped
// axis remains independent and does not become scrollable.
func (c *Computed) computedOverflow(name, value string) string {
	other := "overflow-x"
	if name == other {
		other = "overflow-y"
	}
	across := c.declared.value(other, false)
	if value == "" && across == "" && c.ClipX { // the browser's own style
		return "auto"
	}
	if value == "" {
		value = "visible"
	}
	if value == "visible" && across != "" && across != "visible" && across != "clip" {
		return "auto"
	}
	return value
}

func computedFloat(c *Computed, value string) string {
	if c.Detached() {
		return "none"
	}
	return value
}

// computedContain uses the names for several kinds of containment.
func computedContain(_ *Computed, value string) string {
	switch value {
	case "size layout style paint":
		return "strict"
	case "layout style paint":
		return "content"
	}
	return value
}

// computedIntrinsic is always one to remember if the contents can be skipped.
func computedIntrinsic(c *Computed, value string) string {
	if c.Visibility == "auto" && !strings.HasPrefix(value, "auto") {
		value = "auto " + value
	}
	return value
}

// computedImage keeps a relative address as it is written, for whoever knows
// the address of its sheet to complete.
func computedImage(c *Computed, value string) string {
	if strings.HasPrefix(value, "image-set(") || strings.HasPrefix(value, "-webkit-image-set(") {
		if text, _, ok := imageSet(value, c); ok {
			return text
		}
	}
	t, ok := syntax.Tokens(value)
	if !ok {
		return ""
	}
	return c.computedColours(t)
}

func computedColour(c *Computed, value string) string {
	t, ok := syntax.Tokens(value)
	if !ok {
		return value
	}
	return c.computedColours(t)
}

func computedShadow(c *Computed, value string) string {
	t, ok := syntax.Tokens(value)
	if !ok || value == "none" {
		return value
	}
	var out []string
	for _, layer := range short.Layers(t) {
		ink, inset := colour.LegacyText(c.currentColour()), ""
		var lengths []string
		for i, part := range layer {
			switch text := c.computedColours(layer[i : i+1]); {
			case part.Folded == "inset":
				inset = " inset"
			case text != part.Text || strings.HasPrefix(text, "rgb"):
				ink = text
			default:
				lengths = append(lengths, text)
			}
		}
		for len(lengths) < 4 {
			lengths = append(lengths, "0px")
		}
		out = append(out, ink+" "+strings.Join(lengths, " ")+inset)
	}
	return strings.Join(out, ", ")
}

// computedColours writes a value with its colours as rgb().
func (c *Computed) computedColours(t []syntax.Token) string {
	var parts []string
	for _, t := range t {
		text := t.Text
		if t.Folded == "currentcolor" {
			text = colour.LegacyText(c.currentColour())
		} else if t.Function && grammar.ModernStop(t.Folded) {
			if v, _, _, ok := c.readColour(text); ok {
				text = v.Text()
			}
		} else if _, ink, ok := colour.ParseWritten(text); ok {
			text = colour.LegacyText(ink)
		} else if t.Function && t.Folded == "cross-fade" {
			text = "cross-fade(" + c.computedColours(t.Args) + ")"
		} else if t.Function && (strings.HasSuffix(t.Folded, "-gradient") || t.Folded == "image") {
			text = t.Folded + "(" + c.computedColours(singleStops(sizedCircle(computedPlace(t)))) + ")"
		}
		parts = append(parts, text)
	}
	return grammar.Join(parts)
}

// sizedCircle leaves out the name of a circle with a radius, which says as much.
func sizedCircle(args []syntax.Token) []syntax.Token {
	circle, sized := -1, false
	for i, t := range args {
		if t.Text == "," || t.Folded == "at" {
			break
		}
		if t.Folded == "circle" {
			circle = i
		} else if strings.IndexAny(t.Text, "0123456789.-+") == 0 || strings.HasPrefix(t.Folded, "calc(") {
			sized = true
		}
	}
	if circle < 0 || !sized {
		return args
	}
	return slices.Delete(slices.Clone(args), circle, circle+1)
}

// singleStops writes a colour that has two places in a gradient once for each.
func singleStops(args []syntax.Token) []syntax.Token {
	var out []syntax.Token
	for i, start := 0, 0; i <= len(args); i++ {
		if i < len(args) && args[i].Text != "," {
			continue
		}
		stop := args[start:i]
		if len(stop) == 3 {
			if _, _, ok := colour.ParseWritten(stop[0].Text); ok || stop[0].Folded == "currentcolor" {
				out = append(append(out, stop[:2]...), syntax.Token{Text: ",", Folded: ","}, stop[0])
				stop = stop[2:]
			}
		}
		out = append(out, stop...)
		if i < len(args) {
			out = append(out, args[i])
		}
		start = i + 1
	}
	return out
}

// computedPlace gives the arguments of a gradient with the names in where its
// middle is as shares of the box, and without a middle that is the usual one.
func computedPlace(t syntax.Token) []syntax.Token {
	end := slices.IndexFunc(t.Args, func(t syntax.Token) bool { return t.Text == "," })
	if linear := strings.HasSuffix(t.Folded, "linear-gradient"); linear || end < 0 || t.Folded == "image" {
		return t.Args
	}
	first := slices.Clone(t.Args[:end])
	at := slices.IndexFunc(first, func(t syntax.Token) bool { return t.Folded == "at" })
	sizes := first
	if at >= 0 {
		sizes = first[:at]
	}
	for i := range sizes {
		if i > 0 && sizes[i-1].Folded == "from" && strings.HasSuffix(t.Folded, "conic-gradient") {
			if v, u, ok := cssvalue.Dimension(sizes[i].Text); ok && u == "deg" {
				sizes[i].Text = strconv.FormatFloat(v, 'g', 6, 64) + "deg"
			}
		}
		if v, unit, ok := cssvalue.Dimension(sizes[i].Text); ok && v < 0 && !strings.HasSuffix(t.Folded, "conic-gradient") {
			sizes[i].Text = "0" + unit
		}
	}
	if at < 0 {
		return append(first, t.Args[end:]...)
	}
	to := at + 1
	for to < len(first) && first[to].Folded != "in" {
		to++
	}
	place, ok := syntax.Tokens(cssvalue.PositionText(syntax.JoinTokens(first[at+1:to]), func(s string) string {
		if v, ok := cssvalue.ResolveNumbers(s, nil, numeric("object-position")); ok {
			return v
		}
		return s
	}))
	if !ok {
		return t.Args
	}
	out := slices.Clone(sizes)
	if syntax.JoinTokens(place) != "50% 50%" {
		out = append(append(out, first[at]), place...)
	}
	out = append(out, first[to:]...)
	if len(out) == 0 {
		end++ // Nothing is left before the comma.
	}
	return append(out, t.Args[end:]...)
}

// flowPlace computes the edges of a flex container, which are those of the
// flow for everything else.
func flowPlace(_ *Computed, value string) string {
	return strings.Replace(value, "flex-", "flow-", 1)
}
