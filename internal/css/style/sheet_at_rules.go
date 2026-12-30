package style

import (
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// PageSelector reads the pages that follow @page, such as "cover:first".
func PageSelector(src string) (string, bool) {
	if strings.TrimSpace(src) == "" {
		return "", true
	}
	parts := syntax.SelectorList(src)
	for i, part := range parts {
		name, rest := syntax.Identifier(part)
		if strings.HasPrefix(name, "--") {
			return "", false
		}
		text := ""
		if name != "" {
			text = syntax.IdentText(name)
		}
		if part == "" || rest != "" && rest[0] != ':' {
			return "", false
		}
		for rest != "" {
			var pseudo string
			pseudo, rest, _ = strings.Cut(rest[1:], ":")
			if rest != "" {
				rest = ":" + rest
			}
			pseudo = syntax.ASCIILower(pseudo)
			if !slices.Contains([]string{"left", "right", "first", "blank"}, pseudo) {
				return "", false
			}
			text += ":" + pseudo
		}
		parts[i] = text
	}
	return strings.Join(parts, ", "), true
}

var timelineRanges = []string{"cover", "contain", "entry", "exit", "entry-crossing", "exit-crossing", "scroll"}

// sumFunction reports whether a value is a function that gives a number.
func sumFunction(value string) bool {
	name, _, ok := strings.Cut(syntax.ASCIILower(value), "(")
	return ok && cssvalue.IsMathFunction(name)
}

// KeyframeSelector gives the steps of a keyframe as percentages.
func KeyframeSelector(src string) (string, bool) {
	parts := syntax.SelectorList(src)
	for i, part := range parts {
		switch syntax.ASCIILower(part) {
		case "from":
			parts[i] = "0%"
		case "to":
			parts[i] = "100%"
		default:
			// A step can be at a place in a range of scrolling, which nothing here follows.
			span := ""
			if first, rest, two := strings.Cut(part, " "); two && slices.Contains(timelineRanges, syntax.ASCIILower(first)) {
				span, part = syntax.ASCIILower(first)+" ", strings.TrimSpace(rest)
			}
			if strings.HasSuffix(part, ")") && sumFunction(part) {
				sum, ok := cssvalue.ResolveNumbers(part, nil, cssvalue.Numeric{})
				if !ok {
					return "", false
				}
				if strings.HasSuffix(sum, ")") { // not known until it is on an element
					parts[i] = span + sum
					continue
				}
				part = sum
			}
			value, unit, ok := cssvalue.Dimension(part)
			if !ok || unit != "%" || value < 0 || value > 100 {
				return "", false
			}
			parts[i] = span + cssvalue.FormatNumber(value) + "%"
		}
	}
	return strings.Join(parts, ", "), true
}

// KeyframesName reads a name as a string or as an identifier, and gives the
// form that is written back too.
func KeyframesName(src string) (name, text string, ok bool) {
	text, ok = descriptor("@keyframes", "name", src)
	if !ok {
		return "", "", false
	}
	if text[0] == '"' {
		name, _, _ = syntax.Quoted(text)
	} else {
		if name, _ = syntax.Identifier(text); strings.EqualFold(name, "none") {
			return "", "", false
		}
		text = syntax.IdentText(name)
	}
	return name, text, true
}

// CustomName reads a name that starts with two dashes.
func CustomName(src string) (string, bool) {
	name, rest := syntax.Identifier(strings.TrimSpace(src))
	return name, rest == "" && strings.HasPrefix(name, "--")
}

// Identifier writes a name so that it reads back as the same one.
func Identifier(name string) string { return syntax.IdentText(name) }

// QuotedText is the text of a string, and is false for anything else.
func QuotedText(src string) (string, bool) {
	if src == "" || src[0] != '"' && src[0] != '\'' {
		return "", false
	}
	text, rest, ok := syntax.Quoted(src)
	return text, ok && rest == ""
}

// FeatureValue is a name for some glyph features, and their numbers.
type FeatureValue struct {
	Name   string
	Values []int
}

// featureBlocks says how many numbers a name can have in each kind of block.
var featureBlocks = map[string]int{
	"swash": 1, "stylistic": 1, "ornaments": 1, "annotation": 1, "character-variant": 2, "styleset": maxFeatureValues, "historical-forms": 1,
}

const maxFeatureValues = 99

// FeatureFamilies reads the families that follow @font-feature-values.
func FeatureFamilies(src string) (string, bool) {
	for _, name := range syntax.SelectorList(src) {
		if strings.HasPrefix(name, "--") {
			return "", false
		}
	}
	return descriptor("@font-feature-values", "families", src)
}

// ReadFeatureValues reads the blocks of an @font-feature-values rule by
// their names, and its font-display. A name that comes again keeps its place.
func ReadFeatureValues(body string) (blocks map[string][]FeatureValue, display string) {
	blocks = map[string][]FeatureValue{}
	for _, b := range parser.NestedBlocks(body) {
		if !b.Braces {
			if d, _ := ReadRule("@font-feature-values", b.Body).Get("font-display"); d != "" {
				display = d
			}
			continue
		}
		kind := syntax.ASCIILower(strings.TrimPrefix(b.Prelude, "@"))
		limit := featureBlocks[kind]
		if limit == 0 || b.Prelude[0] != '@' {
			continue
		}
		for _, line := range parser.Blocks(b.Body) {
			v, ok := featureValue(line.Prelude, limit)
			if !ok || line.Braces {
				continue
			}
			list := blocks[kind]
			if i := slices.IndexFunc(list, func(o FeatureValue) bool { return o.Name == v.Name }); i >= 0 {
				list[i] = v
			} else {
				blocks[kind] = append(list, v)
			}
		}
	}
	return blocks, display
}

func featureValue(src string, limit int) (FeatureValue, bool) {
	name, rest := syntax.Identifier(src)
	value, ok := strings.CutPrefix(strings.TrimSpace(rest), ":")
	v := FeatureValue{Name: name}
	for word := range strings.FieldsSeq(value) {
		n, err := strconv.ParseUint(word, 10, 31)
		if err != nil {
			return v, false
		}
		v.Values = append(v.Values, int(n))
	}
	return v, ok && name != "" && len(v.Values) > 0 && len(v.Values) <= limit
}
