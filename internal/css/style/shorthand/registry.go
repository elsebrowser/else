// Package shorthand splits CSS shorthands into longhands and joins them for CSSOM.
package shorthand

import (
	"slices"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/property"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// Readers supplies the property grammar and the normalizers used by shorthands.
type Readers struct {
	Properties map[string]property.Definition
	Standard   func(string, string) (string, bool, bool)
	Specified  func(string, string) (string, bool)
	MotionPath func(string) string
	Fallbacks  func(string) string
}

// New returns the shorthands in serialization order and indexed by name.
func New(readers Readers) ([]Property, map[string]*Property) {
	list := listShorthands()
	names := make(map[string]*Property, len(list))
	for i := range list {
		s := &list[i]
		s.read = &readers
		names[s.Name] = s
	}
	return list, names
}

// A shorthand sets several properties at once. Scripts see the properties it
// sets, and the shorthand is put back together from them.
type Property struct {
	read      *Readers
	Name      string
	split     func(s *Property, t []syntax.Token) ([]string, bool) // a value for each of sets
	join      func(s *Property, v []string, all bool) string
	Sets      []string // in the order they are written
	Reset     []string // set to their first values, and not written
	order     []string // in the order they are recognised, when it is not that of sets
	slash     string   // the property that follows a slash
	Empty     string   // written when every property has its first value
	Unwritten bool     // its properties are written apart
}

var borderImageParts = []string{"border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat"}

func listShorthands() []Property {
	each := func(before string, names []string, after string) (out []string) {
		for _, n := range names {
			out = append(out, before+n+after)
		}
		return out
	}
	sides := []string{"top", "right", "bottom", "left"}
	axes := []string{"block", "inline"}
	ends := []string{"-start", "-end"}
	parts := []string{"-width", "-style", "-color"}
	borders := func(sides ...string) (out []string) {
		for _, side := range sides {
			for _, part := range parts {
				out = append(out, "border-"+side+part)
			}
		}
		return out
	}
	image := borderImageParts
	list := []Property{
		{Name: "border", split: splitBorder, join: joinBorder, Sets: borders(sides...), Reset: image, Empty: "none"},
		{Name: "border-width", split: splitSides, Sets: each("border-", sides, "-width")},
		{Name: "border-style", split: splitSides, Sets: each("border-", sides, "-style")},
		{Name: "border-color", split: splitSides, Sets: each("border-", sides, "-color")},
		{Name: "border-image", Sets: image, split: splitBorderImage, join: joinBorderImage},
		{Name: "border-radius", split: splitRadius, join: joinRadius, Sets: each("border-", []string{"top-left", "top-right", "bottom-right", "bottom-left"}, "-radius")},
		{Name: "background", split: splitLayers, join: joinLayers, slash: "background-size", Empty: "none",
			Sets: each("background-", []string{"image", "position", "size", "repeat", "attachment", "origin", "clip", "color"}, "")},
		{Name: "mask", split: splitLayers, join: joinLayers, slash: "mask-size", Empty: "none",
			Sets: each("mask-", []string{"image", "position", "size", "repeat", "origin", "clip", "composite", "mode"}, "")},
		{Name: "font", split: splitFont, join: joinFont, slash: "line-height",
			Sets:  []string{"font-style", "font-variant-caps", "font-weight", "font-width", "font-size", "line-height", "font-family"},
			Reset: each("font-", []string{"kerning", "optical-sizing", "size-adjust", "feature-settings", "variation-settings", "language-override", "variant-ligatures", "variant-numeric", "variant-east-asian", "variant-alternates", "variant-position", "variant-emoji"}, "")},
		{Name: "font-variant", split: splitVariant, join: joinVariant, Empty: "normal", Sets: append(slices.Clone(VariantNames), "font-variant-emoji")},
		{Name: "font-synthesis", split: splitSynthesis, join: joinSynthesis, Sets: each("font-synthesis-", []string{"weight", "style", "small-caps", "position"}, "")},
		{Name: "scroll-timeline", split: splitLayers, join: joinLayers, Empty: "none", Sets: []string{"scroll-timeline-name", "scroll-timeline-axis"}},
		{Name: "view-timeline", split: splitLayers, join: joinLayers, Empty: "none", Sets: []string{"view-timeline-name", "view-timeline-axis", "view-timeline-inset"}},
		{Name: "animation-range", split: splitLayers, join: joinLayers, Empty: "normal", Sets: []string{"animation-range-start", "animation-range-end"}},
		{Name: "animation", split: splitLayers, join: joinLayers, Empty: "none",
			Sets:  each("animation-", []string{"duration", "timing-function", "delay", "iteration-count", "direction", "fill-mode", "play-state", "name"}, ""),
			Reset: each("animation-", []string{"timeline", "range-start", "range-end"}, "")},
		{Name: "transition", split: splitLayers, join: joinLayers, Empty: "all",
			Sets:  each("transition-", []string{"property", "duration", "timing-function", "delay", "behavior"}, ""),
			order: each("transition-", []string{"duration", "timing-function", "delay", "behavior", "property"}, "")},
		{Name: "text-decoration", Empty: "none", Sets: each("text-decoration-", []string{"line", "thickness", "style", "color"}, "")},
		{Name: "list-style", split: splitList, Empty: "outside", Sets: each("list-style-", []string{"position", "image", "type"}, "")},
		{Name: "text-emphasis", Empty: "none", Sets: each("text-emphasis-", []string{"style", "color"}, "")},
		{Name: "outline", Empty: "none", Sets: each("outline", parts, "")},
		{Name: "column-rule", Empty: "none", Sets: each("column-rule", parts, "")},
		{Name: "columns", Empty: "auto", slash: "column-height", Reset: []string{"column-wrap"}, Sets: []string{"column-width", "column-count", "column-height"}},
		{Name: "flex", split: splitFlex, Sets: []string{"flex-grow", "flex-shrink", "flex-basis"}},
		{Name: "flex-flow", Empty: "row", Sets: []string{"flex-direction", "flex-wrap"}},
		{Name: "vertical-align", Empty: "baseline", Sets: []string{"baseline-source", "alignment-baseline", "baseline-shift"}, join: joinVerticalAlign},
		{Name: "text-box", Empty: "normal", split: splitTextBox, join: joinTextBox, Sets: []string{"text-box-trim", "text-box-edge"}},
		{Name: "text-spacing", Empty: "normal", split: splitSpacing, join: joinSpacing, Sets: []string{"text-spacing-trim", "text-autospace"}},
		{Name: "text-wrap", Empty: "wrap", Sets: []string{"text-wrap-mode", "text-wrap-style"}},
		{Name: "grid", split: splitGrid, join: joinGrid, Sets: append(each("grid-template-", []string{"rows", "columns", "areas"}, ""), "grid-auto-rows", "grid-auto-columns", "grid-auto-flow")},
		{Name: "grid-template", split: splitTemplate, join: joinTemplate, Sets: each("grid-template-", []string{"rows", "columns", "areas"}, "")},
		{Name: "grid-lanes", split: splitLanes, join: joinLanes, Sets: append(each("grid-template-", []string{"rows", "columns", "areas"}, ""), "grid-lanes-direction")},
		{Name: "grid-area", split: splitLines, join: joinLines, Sets: []string{"grid-row-start", "grid-column-start", "grid-row-end", "grid-column-end"}},
		{Name: "grid-row", split: splitLines, join: joinLines, Sets: each("grid-row", ends, "")},
		{Name: "grid-column", split: splitLines, join: joinLines, Sets: each("grid-column", ends, "")},
		{Name: "gap", split: splitPair, Sets: []string{"row-gap", "column-gap"}},
		{Name: "contain-intrinsic-size", split: splitPair, Sets: []string{"contain-intrinsic-width", "contain-intrinsic-height"}},
		{Name: "marker", Sets: []string{"marker-start", "marker-mid", "marker-end"}, split: splitMarker, join: joinMarker},
		{Name: "position-try", Sets: []string{"position-try-order", "position-try-fallbacks"}, split: splitTry, join: joinTry},
		{Name: "offset", Sets: []string{"offset-position", "offset-path", "offset-distance", "offset-rotate", "offset-anchor"}, split: splitOffset, join: joinOffset, slash: "offset-anchor"},
		{Name: "overflow", split: splitPair, Sets: []string{"overflow-x", "overflow-y"}},
		{Name: "overscroll-behavior", split: splitPair, Sets: []string{"overscroll-behavior-x", "overscroll-behavior-y"}},
		{Name: "place-content", split: splitPair, Sets: []string{"align-content", "justify-content"}},
		{Name: "place-items", split: splitPair, Sets: []string{"align-items", "justify-items"}},
		{Name: "place-self", split: splitPair, Sets: []string{"align-self", "justify-self"}},
		{Name: "inset", split: splitSides, Sets: sides},
		{Name: "size", split: splitPair, Sets: []string{"width", "height"}, Unwritten: true},
		{Name: "min-size", split: splitPair, Sets: []string{"min-width", "min-height"}, Unwritten: true},
		{Name: "max-size", split: splitPair, Sets: []string{"max-width", "max-height"}, Unwritten: true},
	}
	for _, side := range sides {
		list = append(list, Property{Name: "border-" + side, Sets: borders(side), Empty: "none"})
	}
	for _, name := range []string{"margin", "padding", "scroll-margin", "scroll-padding"} {
		list = append(list, Property{Name: name, split: splitSides, Sets: each(name+"-", sides, "")})
	}
	for _, axis := range axes {
		both := each(axis, ends, "")
		list = append(list, Property{Name: "border-" + axis, split: splitBorder, join: joinBorder, Sets: borders(both...), Empty: "none"})
		for _, part := range parts {
			list = append(list, Property{Name: "border-" + axis + part, split: splitPair, Sets: each("border-", both, part)})
		}
		for _, side := range both {
			list = append(list, Property{Name: "border-" + side, Sets: borders(side), Empty: "none"})
		}
		for _, name := range []string{"margin", "padding", "inset", "scroll-margin", "scroll-padding"} {
			list = append(list, Property{Name: name + "-" + axis, split: splitPair, Sets: each(name+"-", both, "")})
		}
	}
	return list
}

func (s *Property) first(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = s.read.Properties[n].First
	}
	return out
}

func (s *Property) Longhands(value string) ([]parser.Declaration, bool) {
	t, ok := syntax.Tokens(value)
	if !ok || len(t) == 0 {
		return nil, false
	}
	out := make([]parser.Declaration, 0, len(s.Sets)+len(s.Reset))
	if len(t) == 1 && syntax.WideKeyword(t[0].Folded) {
		for _, name := range slices.Concat(s.Sets, s.Reset) {
			out = append(out, parser.Declaration{Name: name, Value: t[0].Folded})
		}
		return out, true
	}
	v, ok := s.Split(t)
	if !ok {
		return nil, false
	}
	for i, value := range v {
		out = append(out, parser.Declaration{Name: s.Sets[i], Value: value})
	}
	for _, name := range s.Reset {
		out = append(out, parser.Declaration{Name: name, Value: s.read.Properties[name].First})
	}
	return out, true
}

func (s *Property) Split(t []syntax.Token) ([]string, bool) {
	if s.split == nil {
		return splitParts(s, t)
	}
	return s.split(s, t)
}
func (s *Property) Join(v []string, all bool) string {
	if s.join == nil {
		return joinParts(s, v, all)
	}
	return s.join(s, v, all)
}
