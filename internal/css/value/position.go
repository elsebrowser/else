package value

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// PositionText changes the lengths of a position, once its names are shares of the box.
func PositionText(text string, change func(string) string) string {
	fields := syntax.SplitValues(text, false)
	if len(fields) == 4 { // left 10px top 20px
		for i := range 2 {
			at := fields[2*i+1]
			if side := fields[2*i]; side == "right" || side == "bottom" {
				at = "calc(100% - " + at + ")"
			}
			fields[i] = at
		}
		fields = fields[:2]
	}
	for i, field := range fields {
		switch field {
		case "left", "top", "x-start", "y-start":
			field = "0%"
		case "center":
			field = "50%"
		case "right", "bottom", "x-end", "y-end":
			field = "100%"
		}
		fields[i] = change(field)
	}
	return strings.Join(fields, " ")
}

// Position is resolved against the space left after fitting the image.
// For cover this space can be negative.
type Position [2]Length

func (p Position) Offset(axis, space int) int {
	d := p[axis]
	if !d.Set {
		return space / 2
	}
	return int(math.Round(d.Evaluate(float64(space))))
}

// Exact is the offset before it is rounded to a whole pixel.
func (p Position) Exact(axis int, space float64) float64 {
	if d := p[axis]; d.Set {
		return d.Evaluate(space)
	}
	return space / 2
}

// FromEdges turns a position that is measured from named edges, such as
// "right 8px center", into its distances from the left and the top. It
// returns nil for one that isn't valid.
func FromEdges(parts []string) []string {
	var out []string
	var axes []int // 0 across, 1 down, or 2 for either
	for i := 0; i < len(parts); i++ {
		edge := parts[i]
		axis := map[string]int{"left": 0, "right": 0, "top": 1, "bottom": 1, "center": 2}
		at, ok := axis[edge]
		if !ok {
			return nil
		}
		if i+1 < len(parts) && at != 2 {
			if _, named := axis[parts[i+1]]; !named {
				i++
				if edge == "left" || edge == "top" {
					edge = parts[i]
				} else {
					edge = "calc(100% - " + parts[i] + ")"
				}
			}
		}
		out, axes = append(out, edge), append(axes, at)
	}
	if len(out) != 2 || axes[0] == axes[1] && axes[0] != 2 {
		return nil
	}
	if axes[0] == 1 || axes[1] == 0 {
		out[0], out[1] = out[1], out[0]
	}
	return out
}

func ParsePosition(v string, em, root float64, viewport int) (Position, bool) {
	parts := syntax.SplitValues(v, false)
	if len(parts) == 1 {
		parts = append(parts, "center")
	}
	if len(parts) == 4 {
		parts = FromEdges(parts)
	}
	if len(parts) != 2 {
		return Position{}, false
	}
	if parts[0] == "top" || parts[0] == "bottom" || parts[1] == "left" || parts[1] == "right" {
		// Only keywords can come in the other order.
		for _, s := range parts {
			if strings.ContainsAny(s, "0123456789") {
				return Position{}, false
			}
		}
		parts[0], parts[1] = parts[1], parts[0]
	}
	var pos Position
	for k, s := range parts {
		switch s {
		case "center":
			s = "50%"
		case "left", "right":
			if k != 0 {
				return Position{}, false
			}
			if s == "left" {
				s = "0%"
			} else {
				s = "100%"
			}
		case "top", "bottom":
			if k != 1 {
				return Position{}, false
			}
			if s == "top" {
				s = "0%"
			} else {
				s = "100%"
			}
		}
		s, negative := strings.CutPrefix(s, "-")
		d, ok := ParseLength(s, em, root, viewport)
		if !ok {
			return Position{}, false
		}
		if negative {
			d.Value = -d.Value
		}
		pos[k] = d
	}
	return pos, true
}

func (p Position) CSS() string {
	var parts [2]string
	for i, l := range p {
		if parts[i] = l.CSS(); parts[i] == "" {
			parts[i] = "50%"
		}
	}
	return parts[0] + " " + parts[1]
}
