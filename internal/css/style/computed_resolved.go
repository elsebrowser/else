package style

import (
	"cmp"
	"fmt"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Resolved adds to CSS the properties that only scripts read.
func (c Computed) Resolved() string { return c.resolved("") }

// ResolvedValue is the value that Resolved gives a property. Scripts often read
// one after another, and most of the work is in writing and parsing the rest.
func (c Computed) ResolvedValue(name string) string {
	found := ""
	for _, row := range parser.Declarations(c.resolved(name)) {
		if row.Name == name {
			found = row.Value
		}
	}
	return found
}

// asked is whether to write a property when only one is wanted, or all if that
// has no name.
func asked(name, only string) bool {
	return only == "" || name == only || strings.HasPrefix(name, "-webkit-") && parser.OldNames[name] == only
}

func (c Computed) resolved(only string) string {
	var out strings.Builder
	out.WriteString(c.written(only))
	add := func(name, value string) {
		if value != "" && asked(name, only) {
			fmt.Fprintf(&out, "%s: %s;\n", name, value)
		}
	}
	or := func(value, initial string) string {
		if value == "" {
			return initial
		}
		return value
	}
	pixels := func(v float64) string { return value.FormatNumber(v) + "px" }
	if c.ImageResolution > 0 {
		add("image-resolution", value.FormatNumber(c.ImageResolution)+"dppx")
	}
	// A colour outside rgb() is read back in the space it was written in.
	if ink := c.current(); !ink.Legacy || ink.Missing != [4]bool{} {
		add("color", ink.Text())
	}
	if ink := c.background(); !ink.Legacy || ink.Missing != [4]bool{} {
		add("background-color", ink.Text())
	}
	names := []string{"top", "right", "bottom", "left"}
	widths := c.Borders.Widths()
	inks := c.borderInks()
	for i, side := range names {
		add("margin-"+side, or(c.Margin[i].CSS(), "0px"))
		add("padding-"+side, or(c.Padding[i].CSS(), "0px"))
		add("border-"+side+"-width", strconv.Itoa(widths[i])+"px")
		add("border-"+side+"-style", or(c.Borders[i].Style, "none"))
		add("border-"+side+"-color", colourText(inks[i]))
		if off := []Offset{c.Top, c.Right, c.Bottom, c.Left}[i]; !off.Set {
			add(side, "auto")
		}
	}
	spacing := func(v float64) string {
		if v == 0 {
			return "normal"
		}
		return pixels(v)
	}
	if c.Line.Set {
		add("line-height", pixels(c.Line.CSSPixels(c.Size)))
	}
	if width := c.Outline.Width; width > 0 {
		add("outline-width", pixels(max(1, math.Floor(width+1e-6))))
	}
	if c.decorations() == "" {
		add("text-decoration", "none")
	}
	add("container-name", or(c.ContainerNames, "none"))
	add("container-type", c.containerTypeText())
	if kind := c.containerTypeText(); kind == "normal" {
		add("container", or(c.ContainerNames, "none"))
	} else {
		add("container", or(c.ContainerNames, "none")+" / "+kind)
	}
	if off := c.relativeLetterSpacing; off != nil {
		add("letter-spacing", off.CSS())
	} else {
		add("letter-spacing", spacing(c.LetterSpacing))
	}
	if off := c.relativeWordSpacing; off != nil {
		add("word-spacing", off.CSS())
	} else {
		add("word-spacing", pixels(c.WordSpacing))
	}
	add("text-emphasis-style", or(c.EmphasisStyle, "none"))
	add("text-emphasis-position", or(c.emphasisPosition, "auto"))
	if only == "" || only == "text-emphasis" {
		ink := c.currentColour()
		if c.EmphasisColour != nil {
			ink = color.NRGBAModel.Convert(*c.EmphasisColour).(color.NRGBA)
		}
		add("text-emphasis", or(c.EmphasisStyle, "none")+" "+colour.LegacyText(ink))
	}
	indent := or(c.TextIndent.CSS(), "0px")
	if c.IndentHanging {
		indent += " hanging"
	}
	if c.IndentEachLine {
		indent += " each-line"
	}
	add("text-indent", indent)
	add("text-shadow", c.textShadow())
	if c.TabLength > 0 || c.TabSize < 0 {
		add("tab-size", value.FormatNumber(c.TabLength)+"px")
	} else {
		add("tab-size", value.FormatNumber(c.TabSize))
	}
	add("opacity", value.FormatNumber(1-c.Fade))
	add("flex-line-count", strconv.Itoa(max(1, c.FlexLineCount)))
	add("order", strconv.Itoa(c.Order))
	add("min-height", or(c.MinHeight.CSS(), "auto"))
	add("max-height", or(c.MaxHeight.CSS(), "none"))
	for name, l := range map[string]Length{"flex-basis": c.Basis, "min-width": c.MinWidth} {
		if !l.Set {
			add(name, "auto")
		}
	}
	for name, l := range map[string]Length{"row-gap": c.RowGap, "column-gap": c.ColumnGap} {
		if !l.Set {
			add(name, "normal")
		}
	}
	add("object-position", c.ObjectPosition.CSS())
	add("object-fit", or(c.ObjectFit, "fill"))
	var positions, sizes []string
	across, down := []string{}, []string{}
	for _, p := range c.Backgrounds.Positions {
		positions = append(positions, p.CSS())
		across, down = append(across, p[0].CSS()), append(down, p[1].CSS())
	}
	if x := c.Backgrounds.Logical[0]; x != 0 {
		across = []string{[3]string{"x-start", "", "x-end"}[x+1]}
	}
	if y := c.Backgrounds.Logical[1]; y != 0 {
		down = []string{[3]string{"y-start", "", "y-end"}[y+1]}
	}
	add("background-position-x", or(strings.Join(across, ", "), "0%"))
	add("background-position-y", or(strings.Join(down, ", "), "0%"))
	for _, s := range c.Backgrounds.Sizes {
		size := s.Mode
		if size == "" {
			size = or(s.Width.CSS(), "auto")
			if s.Height.Set {
				size += " " + s.Height.CSS()
			} else if size != "auto" {
				size += " auto"
			}
		}
		sizes = append(sizes, size)
	}
	add("background-image", c.Backgrounds.ImageText())
	add("background-position", or(strings.Join(positions, ", "), "0% 0%"))
	add("background-size", or(strings.Join(sizes, ", "), "auto"))
	c.corners(add)
	translation := c.Translate
	if strings.Contains(translation, " ") || strings.Contains(translation, "calc(") {
		parts := syntax.SplitValues(translation, false)
		for i, part := range parts {
			if strings.HasPrefix(part, "calc(") {
				if d, ok := value.ParseLength(part, c.Size, 16, c.viewport); ok {
					parts[i] = d.CSS()
				}
			}
		}
		for len(parts) > 1 && parts[len(parts)-1] == "0px" {
			parts = parts[:len(parts)-1]
		}
		translation = strings.Join(parts, " ")
	}
	add("translate", or(translation, "none"))
	add("rotate", or(c.Rotate, "none"))
	scale := or(c.Scale, "none")
	add("scale", transform.ScaleText(scale))
	add("transform-box", or(c.TransformBox, "view-box"))
	if c.list == nil {
		add("transform", "none")
	} else {
		add("transform", c.TransformText(0, 0))
	}
	return out.String()
}

func (c Computed) textShadow() string {
	var out []string
	for _, s := range c.TextShadows {
		ink := s.written
		if s.Current {
			ink = c.currentColour()
		}
		out = append(out, fmt.Sprintf("%s %dpx %dpx %spx", colour.LegacyText(ink), s.X, s.Y, value.FormatNumber(s.Blur)))
	}
	if out == nil {
		return "none"
	}
	return strings.Join(out, ", ")
}

// TransformText is the matrix of the transform property for a box.
func (c Computed) TransformText(width, height float64) string {
	if c.list == nil {
		return "none"
	}
	return c.list.CSS(width, height)
}
func (c Computed) corners(add func(name, value string)) {
	names := []string{"top-left", "top-right", "bottom-right", "bottom-left"}
	var axes [2][]string
	for i, name := range names {
		var x, y Length
		if c.Corners != nil {
			x, y = c.Corners[i][0], c.Corners[i][1]
		}
		h, v := x.CSS(), y.CSS()
		if h == "" {
			h, v = "0px", "0px"
		}
		axes[0], axes[1] = append(axes[0], h), append(axes[1], v)
		if v != h {
			h += " " + v
		}
		add("border-"+name+"-radius", h)
	}
	text := shorthand(axes[0])
	if other := shorthand(axes[1]); other != text {
		text += " / " + other
	}
	add("border-radius", text)
}

// shorthand leaves out the sides that repeat the ones opposite.
func shorthand(v []string) string {
	n := 4
	if v[3] == v[1] {
		n = 3
		if v[2] == v[0] {
			n = 2
			if v[1] == v[0] {
				n = 1
			}
		}
	}
	return strings.Join(v[:n], " ")
}

// ComputedNames lists the properties of a computed style in the order that
// scripts see them.
var ComputedNames = sync.OnceValue(func() []string {
	names := make([]string, 0, len(properties))
	for name, p := range properties {
		if !p.Unlisted && shorthandNames[name] == nil {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if a[0] == '-' != (b[0] == '-') {
			return -cmp.Compare(a, b) // prefixed names come last
		}
		return cmp.Compare(a, b)
	})
	return names
})

// Longhands lists the properties that a shorthand is written from, or none
// for a property that is not a shorthand.
func Longhands(name string) []string {
	if s := shorthandNames[standardName(name)]; s != nil {
		if s.Name == "font" {
			return slices.Concat(s.Sets, s.Reset) // it is only written when the rest are unset
		}
		return s.Sets
	}
	return nil
}

// ComputedShorthand writes a shorthand from the values of its Longhands, which
// are empty for those that are never anything but the first value.
func ComputedShorthand(name string, values []string) string {
	s := shorthandNames[standardName(name)]
	if s == nil || len(values) < len(s.Sets) {
		return ""
	}
	// These include the initial longhands as well.
	if s.Name == "list-style" || s.Name == "text-emphasis" {
		return strings.Join(values[:len(s.Sets)], " ")
	}
	var all Style
	names := slices.Concat(s.Sets, s.Reset)
	if s.Name == "animation" {
		// No time at all is what auto comes to, which is not written.
		values = slices.Clone(values)
		times, delays := strings.Split(values[0], ", "), strings.Split(values[slices.Index(names, "animation-delay")], ", ")
		for i, v := range times {
			if v == "0s" && len(times) == len(delays) && delays[i] == "0s" {
				times[i] = "auto"
			}
		}
		values[0] = strings.Join(times, ", ")
	}
	for i, name := range names[:min(len(names), len(values))] {
		if name == "font-weight" && values[i] == "400" {
			values[i] = "normal"
		}
		value, ok := Specified(name, values[i])
		if values[i] == "" && s.Name[:4] == "font" && properties[name].Initial == "" {
			value, ok = properties[name].First, true // it is never anything else
		}
		if !ok || value == "" {
			return ""
		}
		all = append(all, parser.Declaration{Name: name, Value: value})
	}
	for _, name := range names[len(all):] {
		all = append(all, parser.Declaration{Name: name, Value: properties[name].First})
	}
	value, _ := all.combine(s)
	return value
}
