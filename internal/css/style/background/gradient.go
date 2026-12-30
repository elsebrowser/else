package background

import (
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

func IsGradient(v string) bool {
	name, _, ok := strings.Cut(strings.TrimPrefix(v, "repeating-"), "(")
	return ok && (name == "linear-gradient" || name == "radial-gradient" || name == "conic-gradient")
}

// Context resolves gradient stops and coordinates against the element.
type Context struct {
	StopColour func(string) (color.RGBA, colour.Colour, bool)
	Extent     func(string) (paint.Extent, bool)
	Centre     func(*[2]paint.Extent, []string) ([]string, bool)
}

// Gradient reads a gradient in lower case. It returns nil if it is invalid.
func (c Context) Gradient(value string) *paint.Gradient {
	name, body, _ := strings.Cut(value, "(")
	if !IsGradient(value) || !strings.HasSuffix(body, ")") {
		return nil
	}
	parts := syntax.SplitValues(body[:len(body)-1], true)
	if len(parts) == 0 {
		return nil
	}
	g := &paint.Gradient{}
	name, g.Repeat = strings.CutPrefix(name, "repeating-")
	start := c.linear
	switch name {
	case "radial-gradient":
		g.Kind, start = paint.Radial, c.radial
	case "conic-gradient":
		g.Kind, start = paint.Conic, c.conic
	}
	// The interpolation method can precede or follow the geometry.
	fields := syntax.SplitValues(parts[0], false)
	if at := slices.Index(fields, "in"); at >= 0 {
		end := at + 2
		if end+2 <= len(fields) && fields[end+1] == "hue" {
			end += 2
		}
		if end > len(fields) {
			return nil
		}
		var ok bool
		g.Space, g.Hue, ok = colour.InterpolationMethod(strings.Join(fields[at:end], " "))
		if !ok {
			return nil
		}
		fields = slices.Delete(fields, at, end)
		if len(fields) == 0 {
			parts = parts[1:]
			if len(parts) == 0 {
				return nil
			}
		} else {
			parts[0] = strings.Join(fields, " ")
		}
	}
	given, ok := start(g, parts[0])
	if !ok {
		return nil
	}
	if given {
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return nil
	}
	deferred := false
	for i, part := range parts {
		fields := syntax.SplitValues(part, false)
		if len(fields) < 1 || len(fields) > 3 {
			return nil
		}
		ink, written, valid := c.StopColour(fields[0])
		if valid && g.Space == "" {
			if fn, _, ok := strings.Cut(fields[0], "("); !written.Legacy || ok && grammar.ModernStop(fn) {
				g.Space, g.Hue = "oklab", "shorter"
			}
		}
		hint := !valid && len(fields) == 1 && i > 0 && i < len(parts)-1
		if hint {
			fields = []string{"", fields[0]} // a place alone
		} else if !valid {
			return nil
		}
		if len(fields) == 1 {
			stop := paint.ColourStop{Current: fields[0] == "currentcolor", Colour: ink, Written: written}
			if i > 0 && i == len(parts)-1 {
				stop.Position = 1
			} else {
				stop.Auto = i > 0
			}
			g.Stops = append(g.Stops, stop)
		}
		// Two positions are the ends of a band of the colour.
		for _, field := range fields[1:] {
			stop := paint.ColourStop{Current: fields[0] == "currentcolor", Colour: ink, Written: written, Hint: hint}
			// Resolve remaining percentage comparisons only at a stop.
			// Percentages in the gradient centre are lengths.
			if g.Kind == paint.Conic && strings.Contains(field, "(") {
				var ok bool
				field, ok = cssvalue.AnglePercentage(field, false)
				if !ok {
					return nil
				}
			}
			if turn, ok := cssvalue.Radians(field); ok && g.Kind == paint.Conic {
				stop.Position = turn / (2 * math.Pi)
			} else {
				// calc() may add a distance to a share of the line.
				at, ok := c.Extent(field)
				if !ok || g.Kind == paint.Conic && at.Pixels != 0 {
					return nil
				}
				stop.Position, stop.Pixels = at.Share, at.Pixels
			}
			deferred = deferred || stop.Pixels != 0
			g.Stops = append(g.Stops, stop)
		}
	}
	if len(g.Stops) == 1 {
		g.Stops = append(g.Stops, g.Stops[0])
	}
	if !deferred {
		g.ResolveStops(1)
	}
	return g
}

// linear reads the direction of a linear gradient, if v is one.
func (c Context) linear(g *paint.Gradient, v string) (given, ok bool) {
	g.Y = 1
	if turn, ok := cssvalue.Radians(v); ok {
		g.X, g.Y = math.Sincos(math.Mod(turn, 2*math.Pi))
		g.Y = -g.Y
		return true, true
	}
	to, given := strings.CutPrefix(v, "to ")
	if !given {
		return false, true
	}
	sides := strings.Fields(to)
	g.Y = 0
	for _, side := range sides {
		switch {
		case side == "left" && g.X == 0:
			g.X = -1
		case side == "right" && g.X == 0:
			g.X = 1
		case side == "top" && g.Y == 0:
			g.Y = -1
		case side == "bottom" && g.Y == 0:
			g.Y = 1
		default:
			return true, false
		}
	}
	g.Corner = len(sides) == 2
	return true, len(sides) == 1 || len(sides) == 2
}

// radial reads the shape, size and centre of a radial gradient.
func (c Context) radial(g *paint.Gradient, v string) (given, ok bool) {
	fields := syntax.SplitValues(v, false)
	n := len(fields)
	if n == 0 {
		return true, false // nothing before the first comma
	}
	shape, ok := c.Centre(&g.Centre, fields)
	if !ok {
		return true, false
	}
	g.Reach = "farthest-corner"
	if len(shape) == n {
		if _, _, colour := c.StopColour(fields[0]); colour {
			return false, true
		}
		if _, _, colour := c.StopColour(fields[n-1]); colour {
			return false, true
		}
	}
	var ellipse bool
	var sizes []paint.Extent
	reach := false
	for _, field := range shape {
		switch field {
		case "circle", "ellipse":
			if g.Circle || ellipse {
				return true, false
			}
			g.Circle, ellipse = field == "circle", field == "ellipse"
		case "closest-side", "closest-corner", "farthest-side", "farthest-corner":
			if reach {
				return true, false
			}
			g.Reach, reach = field, true
		default:
			e, ok := c.Extent(field)
			if !ok || e.Share < 0 {
				return true, false
			}
			if e.Share == 0 {
				e.Pixels = max(e.Pixels, 0) // a sum that came to less
			}
			sizes = append(sizes, e)
		}
	}
	switch {
	case len(sizes) == 0:
		return true, true
	case reach || len(sizes) > 2 || g.Circle != (len(sizes) == 1) && (g.Circle || ellipse):
		return true, false
	case len(sizes) == 1:
		if sizes[0].Share != 0 {
			return true, false
		}
		g.Circle = true
		sizes = append(sizes, sizes[0])
	}
	g.Reach, g.Radii = "", [2]paint.Extent(sizes)
	return true, true
}

// conic reads the angle and centre of a conic gradient.
func (c Context) conic(g *paint.Gradient, v string) (given, ok bool) {
	fields := syntax.SplitValues(v, false)
	given = len(fields) > 0 && (fields[0] == "from" || fields[0] == "at")
	rest, ok := c.Centre(&g.Centre, fields)
	if !given {
		return false, true
	}
	if len(rest) == 0 {
		return true, ok
	}
	if len(rest) != 2 {
		return true, false
	}
	turn, valid := cssvalue.Radians(rest[1])
	g.From = turn / (2 * math.Pi)
	return true, ok && valid
}
