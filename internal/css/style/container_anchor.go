package style

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/style/anchor"
	"github.com/elsebrowser/else/internal/css/syntax"
)

func fallbackText(raw string) string {
	_, value, given := strings.Cut(raw, ":")
	if !given {
		return "fallback"
	}
	parts := strings.Fields(value)
	for i, s := range parts {
		if !strings.HasPrefix(s, "--") {
			parts[i] = syntax.ASCIILower(s)
		}
	}
	return "fallback: " + strings.Join(parts, " ")
}

// anchored evaluates the inner boolean condition. Invalid fallback values
// stay unknown, even under negation.
func (m ContainerMetrics) anchored(arg string, c *Computed) (bool, bool) {
	valid := true
	if !strings.HasPrefix(arg, "(") && !strings.HasPrefix(syntax.ASCIILower(arg), "not ") {
		arg = "(" + arg + ")"
	}
	matched, ok := media.Condition(arg, func(fn, feature string) (bool, bool) {
		name, _, given := strings.Cut(feature, ":")
		if fn != "" || !strings.EqualFold(strings.TrimSpace(name), "fallback") {
			valid = false
			return false, false
		}
		if !given {
			return m.Fallback > 0, true
		}
		raw := strings.TrimPrefix(fallbackText(feature), "fallback: ")
		if raw == "none" {
			return m.Fallback == 0, true
		}
		var selected PositionTry
		if c != nil && c.Anchor != nil && m.Fallback > 0 && m.Fallback <= len(c.Anchor.Tries) {
			selected = c.Anchor.Tries[m.Fallback-1]
		}
		if area, ok := anchor.ParseQuery(raw); ok {
			if selected.area[0] == "" {
				return false, true
			}
			self := c.AnchorAxes()
			want, got := m.AnchorAxes.Query(area, self), m.AnchorAxes.Query(selected.area, self)
			return (want[0] == "any" || want[0] == got[0]) && (want[1] == "any" || want[1] == got[1]), true
		}
		var id string
		var flips []string
		for _, part := range strings.Fields(raw) {
			switch part {
			case "flip-block", "flip-inline", "flip-start", "flip-x", "flip-y":
				if slices.Contains(flips, part) {
					valid = false
				}
				flips = append(flips, part)
			default:
				if _, ok := anchorNames(part, false); !ok || id != "" {
					valid = false
				}
				id = part
			}
		}
		valid = valid && raw != ""
		return m.Fallback > 0 && selected.name == id && slices.Equal(flips, selected.flips), valid
	})
	return matched, ok && valid
}
