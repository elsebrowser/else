package cascade

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Stage puts properties before the declarations that depend on them.
func Stage(name string) int {
	switch name {
	case "font-size":
		return 0
	case "font-family", "font-weight", "font-style", "font-width", "font-variation-settings":
		return 1
	case "line-height", "writing-mode", "text-orientation":
		return 2
	case "color":
		return 3 // for currentcolor
	}
	return 4
}

func PhysicalName(name string) string {
	// The renderer uses horizontal writing mode.
	switch name {
	case "contain-intrinsic-inline-size":
		name = "contain-intrinsic-width"
	case "contain-intrinsic-block-size":
		name = "contain-intrinsic-height"
	case "inline-size", "min-inline-size", "max-inline-size":
		name = strings.TrimSuffix(name, "inline-size") + "width"
	case "block-size", "min-block-size", "max-block-size":
		name = strings.TrimSuffix(name, "block-size") + "height"
	case "border-start-start-radius":
		name = "border-top-left-radius"
	case "border-start-end-radius":
		name = "border-top-right-radius"
	case "border-end-start-radius":
		name = "border-bottom-left-radius"
	case "border-end-end-radius":
		name = "border-bottom-right-radius"
	}
	return name
}

// Restrict declarations and sampled keyframes to the properties that
// apply to the pseudo-element.
func PseudoProperty(part, name string) bool {
	switch part {
	case "::placeholder":
		return name != "writing-mode" && name != "direction" && name != "text-orientation"
	case "::marker":
		return strings.HasPrefix(name, "animation") || strings.HasPrefix(name, "transition") ||
			slices.Contains(markerProperties, name) || strings.HasPrefix(name, "font") ||
			strings.HasPrefix(name, "counter-") || strings.HasPrefix(name, "--")
	case "::first-letter", "::first-line":
		if part == "::first-letter" && (name == "initial-letter" || name == "float" || strings.HasPrefix(name, "border") || strings.HasPrefix(name, "padding") || strings.HasPrefix(name, "margin")) {
			return true
		}
		switch name {
		case "color", "letter-spacing", "word-spacing", "line-height", "vertical-align", "opacity", "box-shadow", "visibility":
			return true
		}
		return strings.HasPrefix(name, "font") || strings.HasPrefix(name, "background") ||
			strings.HasPrefix(name, "text-") || strings.HasPrefix(name, "-webkit-text-") ||
			strings.HasPrefix(name, "animation") || strings.HasPrefix(name, "--")
	}
	return true
}

// Properties that apply to a marker, besides fonts, counters and variables.
var markerProperties = []string{"color", "content", "white-space", "white-space-collapse", "text-wrap", "text-wrap-mode", "text-combine-upright", "text-orientation", "unicode-bidi", "direction", "line-height", "text-transform", "letter-spacing", "word-spacing", "tab-size", "line-break", "word-break", "overflow-wrap", "word-wrap", "hyphens", "cursor", "quotes", "text-shadow", "text-decoration-skip-ink", "text-emphasis", "text-emphasis-color", "text-emphasis-style", "text-emphasis-position", "-webkit-text-fill-color"}

// Resets such as *::before { box-sizing: border-box } match every
// element but create no pseudo-element. Keep counter side effects.
func GeneratesContent(group []Rule) bool {
	for _, rule := range group {
		for _, d := range rule.Declarations {
			if d.Name == "content" || strings.HasPrefix(d.Name, "counter-") {
				return true
			}
		}
	}
	return false
}

// UsesCurrent is whether a value works a colour out from currentcolor inside
// a function, for a property that does not keep such a colour itself.
func UsesCurrent(name, value string) bool {
	if name == "color" || strings.HasPrefix(name, "background") || strings.HasPrefix(name, "--") || len(value) < len("currentcolor")+2 {
		return false
	}
	return WithCurrent(value, "") != value
}

// WithCurrent writes a colour in place of each currentcolor inside a function.
func WithCurrent(value, ink string) string {
	low := syntax.ASCIILower(value)
	if !strings.Contains(low, "currentcolor") {
		return value
	}
	var out strings.Builder
	depth, last := 0, 0
	for i := 0; i < len(low); i++ {
		switch low[i] {
		case '(':
			depth++
		case ')':
			depth--
		case 'c':
			if depth > 0 && strings.HasPrefix(low[i:], "currentcolor") {
				out.WriteString(value[last:i])
				out.WriteString(ink)
				i += len("currentcolor") - 1
				last = i + 1
			}
		}
	}
	if last == 0 {
		return value
	}
	out.WriteString(value[last:])
	return out.String()
}
