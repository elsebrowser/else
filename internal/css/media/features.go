package media

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

func mediaKeyword(name string) ([]string, bool) {
	if name == "scripting" {
		if scripted.Load() {
			return []string{"enabled"}, true
		}
		return []string{"none"}, true
	}
	if name == "prefers-reduced-motion" {
		if lessMotion.Load() {
			return []string{"reduce"}, true
		}
		return []string{"no-preference"}, true
	}
	list, ok := mediaKeywords[name]
	return list, ok
}

var mediaKeywords = map[string][]string{
	"orientation":          nil,
	"pointer":              {"fine"},
	"any-pointer":          {"fine"},
	"hover":                {"hover"},
	"any-hover":            {"hover"},
	"color-gamut":          {"srgb"},
	"prefers-color-scheme": {"light"},
	"prefers-contrast":     {"no-preference"},
	"forced-colors":        {"none"},
	"inverted-colors":      {"none"},
	"dynamic-range":        {"standard"},
	"video-dynamic-range":  {"standard"},
	"update":               {"fast"},
	"overflow-block":       {"scroll"},
	"overflow-inline":      {"scroll"},
	"display-mode":         {"browser"},
}

var mediaValues = map[string][]string{
	"orientation":            {"portrait", "landscape"},
	"pointer":                {"none", "coarse", "fine"},
	"any-pointer":            {"none", "coarse", "fine"},
	"hover":                  {"none", "hover"},
	"any-hover":              {"none", "hover"},
	"color-gamut":            {"srgb", "p3", "rec2020"},
	"prefers-color-scheme":   {"light", "dark"},
	"prefers-reduced-motion": {"no-preference", "reduce"},
	"prefers-contrast":       {"no-preference", "less", "more", "custom"},
	"forced-colors":          {"none", "active"},
	"inverted-colors":        {"none", "inverted"},
	"dynamic-range":          {"standard", "high"},
	"video-dynamic-range":    {"standard", "high"},
	"update":                 {"none", "slow", "fast"},
	"overflow-block":         {"none", "scroll", "paged"},
	"overflow-inline":        {"none", "scroll"},
	"display-mode":           {"fullscreen", "standalone", "minimal-ui", "browser", "picture-in-picture"},
	"scripting":              {"none", "initial-only", "enabled"},
}

// range features and the kind of value each compares: a length, a number,
// an integer, a resolution or a ratio.
var mediaRanges = map[string]int{
	"width": cssvalue.KindLength, "height": cssvalue.KindLength, "device-width": cssvalue.KindLength, "device-height": cssvalue.KindLength,
	"aspect-ratio": '/', "device-aspect-ratio": '/',
	"color": 'i', "color-index": 'i', "monochrome": 'i', "resolution": cssvalue.KindResolution, "grid": 'g',
}

func (m media) measure(name string) (value float64, sized bool) {
	switch name {
	case "width", "device-width":
		return m.width, true
	case "height", "device-height":
		return m.height, true
	case "aspect-ratio", "device-aspect-ratio":
		return m.width / m.height, true
	case "color":
		return 8, false
	case "resolution":
		return 1, false
	}
	return 0, false
}

func (m media) feature(s string) int {
	name, rest := syntax.ConditionName(s)
	rest = strings.TrimSpace(rest)
	if name != "" && rest == "" {
		// A feature alone is true unless its value is zero or none.
		if _, ok := mediaRanges[name]; ok {
			v, sized := m.measure(name)
			if sized && m.unsized {
				return mediaMaybe
			}
			return truth(v != 0)
		}
		if current, ok := mediaKeyword(name); ok {
			return truth(name == "orientation" || current[0] != "none" && current[0] != "no-preference")
		}
		return mediaUnknown
	}
	if name != "" && rest[0] == ':' {
		value := strings.TrimSpace(rest[1:])
		if allowed, ok := mediaValues[name]; ok {
			for _, v := range allowed {
				if v == value {
					if name == "orientation" {
						if m.unsized {
							return mediaMaybe
						}
						return truth((value == "landscape") == (m.width > m.height))
					}
					if name == "prefers-color-scheme" && m.dark {
						return truth(value == "dark")
					}
					current, _ := mediaKeyword(name)
					return truth(current[0] == value)
				}
			}
			return mediaUnknown
		}
		op := "="
		if base, ok := strings.CutPrefix(name, "min-"); ok {
			name, op = base, ">="
		} else if base, ok := strings.CutPrefix(name, "max-"); ok {
			name, op = base, "<="
		}
		if op != "=" && name == "grid" {
			return mediaUnknown
		}
		return m.compare(name, op, value)
	}
	// A range has the feature on either side, or between two bounds.
	var parts, ops []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && (c == '<' || c == '>' || c == '='):
			op := s[i : i+1]
			if c != '=' && i+1 < len(s) && s[i+1] == '=' {
				op = s[i : i+2]
			}
			parts, ops = append(parts, strings.TrimSpace(s[start:i])), append(ops, op)
			i += len(op) - 1
			start = i + 1
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	flip := strings.NewReplacer("<", ">", ">", "<")
	_, first := mediaRanges[parts[0]]
	switch {
	case len(ops) == 1 && first:
		return m.compare(parts[0], ops[0], parts[1])
	case len(ops) == 1:
		return m.compare(parts[1], flip.Replace(ops[0]), parts[0])
	case len(ops) == 2 && ops[0][0] == ops[1][0] && ops[0][0] != '=':
		a, b := m.compare(parts[1], flip.Replace(ops[0]), parts[0]), m.compare(parts[1], ops[1], parts[2])
		return min(a, b)
	}
	return mediaUnknown
}

func truth(v bool) int {
	if v {
		return mediaTrue
	}
	return mediaFalse
}

func (m media) compare(name, op, value string) int {
	kind, ok := mediaRanges[name]
	if !ok {
		return mediaUnknown
	}
	units := &cssvalue.Units{Length: m.length}
	var bound float64
	if kind == '/' {
		top, bottom, ratio := cutTop(value, '/')
		a, ka, ok := cssvalue.ResolveDimension(top, units)
		b, kb := 1.0, cssvalue.KindNumber
		if ratio {
			var valid bool
			b, kb, valid = cssvalue.ResolveDimension(bottom, units)
			ok = ok && valid
		}
		// Calculations clamp to the non-negative range of each ratio
		// component at computed-value time. Negative literals are invalid.
		if strings.Contains(top, "(") {
			a = max(0, a)
		}
		if strings.Contains(bottom, "(") {
			b = max(0, b)
		}
		if !ok || ka != cssvalue.KindNumber || kb != cssvalue.KindNumber || a < 0 || b < 0 {
			return mediaUnknown
		}
		// A ratio of nothing to nothing is unbounded.
		if bound = a / b; math.IsNaN(bound) {
			bound = math.Inf(1)
		}
	} else {
		v, got, ok := cssvalue.ResolveDimension(value, units)
		want := kind
		if kind == 'i' || kind == 'g' {
			want = cssvalue.KindNumber
			ok = ok && v == math.Trunc(v)
		}
		if !ok || got != want && !(want == cssvalue.KindLength && got == cssvalue.KindNumber && v == 0) {
			return mediaUnknown
		}
		if bound = v; kind == 'g' && v != 0 && v != 1 {
			return mediaUnknown
		}
	}
	current, sized := m.measure(name)
	if sized && m.unsized {
		return mediaMaybe
	}
	return truth(op == "<" && current < bound || op == "<=" && current <= bound || op == ">" && current > bound || op == ">=" && current >= bound || op == "=" && current == bound)
}

// cutTop splits at a separator outside parentheses.
func cutTop(s string, sep byte) (string, string, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return s, "", false
}

// ContainerFeature evaluates a test of the size of a query container.
func ContainerFeature(s string, width, height float64, vertical bool, length func(unit string) (float64, bool)) (match, known bool) {
	s = syntax.ASCIILower(s)
	for name := range strings.FieldsFuncSeq(s, notIdent) {
		if strings.Contains(name, "device-") {
			return false, false
		}
	}
	inline, block := "width", "height"
	if vertical {
		inline, block = block, inline
	}
	s = strings.NewReplacer("inline-size", inline, "block-size", block).Replace(s)
	v := media{width: width, height: height, length: length}.feature(s)
	return v == mediaTrue, v == mediaTrue || v == mediaFalse
}

// ContainerAxes keeps physical and logical dimensions separate until
// the writing mode of each candidate container is known.
func ContainerAxes(s string) (width, height, inline, block bool) {
	for name := range strings.FieldsFuncSeq(syntax.ASCIILower(s), notIdent) {
		name = strings.TrimPrefix(strings.TrimPrefix(name, "min-"), "max-")
		switch name {
		case "width":
			width = true
		case "height":
			height = true
		case "inline-size":
			inline = true
		case "block-size", "aspect-ratio", "orientation":
			block = true
		}
	}
	return width, height, inline, block
}

func notIdent(r rune) bool { return r != '-' && r != '_' && (r < 'a' || r > 'z') && r < 128 }
