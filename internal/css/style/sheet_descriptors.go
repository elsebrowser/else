package style

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// descriptor checks one descriptor of an at-rule, as Specified does for a
// property.
func descriptor(rule, name, value string) (string, bool) {
	value = Closed(value)
	if value == "" || syntax.WideKeyword(value) {
		return "", false
	}
	folded := syntax.ASCIILower(value)
	if strings.Contains(folded, "sibling-index(") || strings.Contains(folded, "sibling-count(") {
		return "", false // a rule has no element to count
	}
	if rule == "@font-palette-values" && name == "override-colors" && !fixedColours(value) {
		return "", false
	}
	if rule == "@font-face" {
		switch name {
		case "src":
			return fontSources(value)
		case "unicode-range":
			ranges := ParseUnicodeRanges(value)
			return unicodeRangeText(value), len(ranges) > 0
		case "font-variant":
			return Specified(name, value)
		}
	}
	if rule == "@counter-style" && name == "pad" {
		name = "weighted"
	}
	if rule == "@counter-style" && name == "additive-symbols" {
		var pairs []string
		last := math.MaxInt
		for _, part := range syntax.SelectorList(value) {
			text, ok := descriptor(rule, "pad", part)
			if !ok {
				return "", false
			}
			v, ok := wholeNumber(syntax.SplitValues(text, false)[0])
			if !ok || v >= last {
				return "", false
			}
			last = v
			pairs = append(pairs, text)
		}
		return strings.Join(pairs, ", "), pairs != nil
	}
	text, ok, known := standardValue(rule+"/"+name, value)
	if rule == "@counter-style" && name == "range" && ok && text != "auto" {
		for _, part := range syntax.SelectorList(text) {
			ends := syntax.SplitValues(part, false)
			from, low := wholeNumber(ends[0])
			to, high := wholeNumber(ends[len(ends)-1])
			ok = ok && (!low || !high || from <= to)
		}
	}
	return text, ok && known
}

// fontSources leaves out the sources that are not valid. Every one being so
// makes the whole descriptor invalid.
func fontSources(value string) (string, bool) {
	var out []string
	for _, part := range syntax.SelectorList(value) {
		if text, ok, _ := standardValue("@font-face/source", part); ok {
			if name, local := strings.CutPrefix(text, "local("); local && name[0] != '"' {
				text = "local(" + syntax.StringText(familyText(strings.TrimSuffix(name, ")"))) + ")"
			}
			out = append(out, text)
		}
	}
	return strings.Join(out, ", "), len(out) > 0
}

// familyText is a family name that is written as identifiers, without escapes.
func familyText(name string) string {
	words := syntax.SplitValues(name, false)
	for i, word := range words {
		words[i], _ = syntax.Identifier(word)
	}
	return strings.Join(words, " ")
}

// fixedColours reports whether every colour of a list of entries is the same
// for any element, whatever its text colour or scheme.
func fixedColours(value string) bool {
	t, ok := syntax.Tokens(value)
	return ok && !slices.ContainsFunc(t, contextual)
}

func contextual(t syntax.Token) bool {
	_, system := colour.System(t.Folded, false)
	return system || t.Folded == "currentcolor" || t.Folded == "light-dark" || slices.ContainsFunc(t.Args, contextual)
}

func unicodeRangeText(value string) string {
	parts := strings.Split(strings.ToUpper(value), ",")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if first, _, wild := strings.Cut(part, "?"); wild {
			digits := strings.TrimPrefix(first, "U+")
			n := strings.Count(part, "?")
			part = "U+" + digits + strings.Repeat("0", n) + "-" + digits + strings.Repeat("F", n)
		}
		low, high, both := strings.Cut(strings.TrimPrefix(part, "U+"), "-")
		trim := func(s string) string {
			if s = strings.TrimLeft(s, "0"); s == "" {
				return "0"
			}
			return s
		}
		if low, high = trim(low), trim(high); both && low != high {
			low += "-" + high
		}
		parts[i] = "U+" + low
	}
	return strings.Join(parts, ", ")
}

// readDeclaration checks a declaration in a rule and splits a shorthand. The
// name of a style rule is empty, and a keyframe takes most of the same
// properties.
func readDeclaration(rule, name, value string, important, stored bool) ([]parser.Declaration, bool) {
	name = standardName(name)
	switch rule {
	case "@position-try":
		if important || !tryProperty(name) {
			return nil, false
		}
	case "@keyframes":
		if important || strings.HasPrefix(name, "animation") && name != "animation-timing-function" && name != "animation-composition" {
			return nil, false
		}
	case "@page":
		if name == "size" || name == "page-orientation" {
			value, ok := descriptor(rule, name, value)
			if name == "size" {
				value = strings.TrimSuffix(value, " portrait")
			}
			return []parser.Declaration{{Name: name, Value: value, Important: important}}, ok
		}
		if !PageProperty(name) && !knownProperty(name) {
			return nil, false
		}
	case "":
	default:
		value, ok := descriptor(rule, name, value)
		return []parser.Declaration{{Name: name, Value: value}}, ok && !important
	}
	raw := value
	value, ok := Specified(name, value)
	// Keep the specified operands and explicit defaults for attributeStyleMap.
	if ok && stored {
		switch name {
		case "column-count", "widows", "orphans":
			if strings.HasPrefix(syntax.ASCIILower(raw), "calc(") {
				value = Closed(raw)
			}
		case "scroll-snap-type":
			if strings.HasSuffix(syntax.ASCIILower(raw), " proximity") {
				value = syntax.ASCIILower(raw)
			}
		}
	}
	if ok && stored && (name == "animation-timing-function" || name == "transition-timing-function") {
		if key := syntax.ASCIILower(raw); key == "step-start" || key == "step-end" {
			value = key
		}
	}
	if ok && stored {
		switch name {
		case "opacity", "fill-opacity", "stroke-opacity", "flood-opacity", "stop-opacity", "shape-image-threshold":
			if n, unit, ok := cssvalue.Dimension(raw); ok && unit == "%" {
				value = cssvalue.FormatNumber(n) + "%"
			}
		}
	}
	if !knownProperty(name) {
		return nil, false
	}
	if _, rest := syntax.Identifier(name); !ok || rest != "" {
		return nil, false
	}
	return split(name, value, important), true
}

// PageProperty is whether a property applies to the page itself.
func PageProperty(name string) bool {
	if name == "" || strings.HasPrefix(name, "--") {
		return name != ""
	}
	first, _, _ := strings.Cut(name, "-")
	return slices.Contains([]string{"margin", "padding", "border", "background", "font", "color", "width", "height", "min", "max", "line", "outline", "text", "letter", "word", "visibility", "direction", "counter", "quotes"}, first)
}

// Descriptors lists the names that the style of a rule has for scripts.
func Descriptors(rule string) []string {
	if rule == "@position-try" {
		return slices.Clone(tryProperties)
	}
	var out []string
	if rule == "@page" {
		out = []string{"margin", "margin-top", "margin-right", "margin-bottom", "margin-left", "padding", "padding-top", "padding-right", "padding-bottom", "padding-left"}
	}
	if rule == "@font-face" {
		out = []string{"src", "unicode-range", "font-variant", "font-stretch"}
	}
	for key := range descriptorGrammars {
		if of, name, _ := strings.Cut(key, "/"); of == rule && name != "source" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// wholeNumber reads an integer descriptor. A calculation takes the size of
// text that nothing has set.
func wholeNumber(text string) (int, bool) {
	if v, err := cssvalue.WholeNumber(text); err == nil {
		return v, true
	}
	v, ok := cssvalue.CalculatedNumber(text)
	return int(math.Floor(v + .5)), ok
}
