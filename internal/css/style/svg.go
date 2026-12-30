package style

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// svgLine reads a property of the lines or the fill of an SVG shape. Lengths
// that aren't percentages become numbers.
func (c *Computed) svgLine(name, v string, root float64) (string, bool) {
	size := func(v string) (string, bool) {
		if x, err := cssvalue.Number(v); err == nil {
			return cssvalue.FormatNumber(x), x >= 0 || name == "stroke-dashoffset"
		}
		negative, minus := strings.CutPrefix(v, "-")
		l, ok := length(negative, c.Size, root, c.viewport)
		switch {
		case !ok || minus && name != "stroke-dashoffset":
			return "", false
		case l.DependsOnBase():
			return v, true
		}
		x := l.Evaluate(0)
		if minus {
			x = -x
		}
		return cssvalue.FormatNumber(x), true
	}
	switch name {
	case "zoom":
		if v == "normal" {
			return "1", true
		}
		z, ok := cssvalue.Ratio(v)
		if ok && z == 0 {
			return "1", true
		}
		return cssvalue.FormatNumber(z), ok && z > 0
	case "mask-type":
		return v, v == "alpha" || v == "luminance"
	case "x", "y":
		raw, minus := strings.CutPrefix(v, "-")
		l, ok := length(raw, c.Size, root, c.viewport)
		if minus {
			l.Value = -l.Value
		}
		return l.CSS(), ok && !l.Auto
	case "stroke-linecap":
		return v, slices.Contains([]string{"butt", "round", "square"}, v)
	case "vector-effect":
		return v, v == "none" || v == "non-scaling-stroke"
	case "stroke-linejoin":
		return v, slices.Contains([]string{"miter", "miter-clip", "round", "bevel", "arcs"}, v)
	case "stroke-opacity", "fill-opacity":
		x, ok := transform.ScaleFactor(v)
		return cssvalue.FormatNumber(max(0, min(1, x))), ok
	case "stroke-miterlimit":
		x, err := cssvalue.Number(v)
		return cssvalue.FormatNumber(x), err == nil && x >= 0
	case "stroke-dasharray":
		if v == "none" {
			return v, true
		}
		var out []string
		for _, part := range syntax.SplitValues(v, true) {
			for _, raw := range syntax.SplitValues(part, false) {
				one, ok := size(raw)
				if !ok {
					return "", false
				}
				out = append(out, one)
			}
		}
		return strings.Join(out, ","), len(out) > 0
	}
	return size(v)
}

// localPaint accepts a paint server in this drawing and its optional
// fallback colour. External paint servers are not loaded.
func localPaint(raw string) bool {
	args, rest, ok := syntax.FunctionArgs(raw[3:])
	if !ok || !strings.HasPrefix(strings.Trim(args, "'\""), "#") {
		return false
	}
	rest = strings.TrimSpace(rest)
	if rest == "" || rest == "none" || strings.EqualFold(rest, "currentColor") {
		return true
	}
	_, ok = Colour(rest)
	return ok
}

// presentation keeps the SVG spellings for properties shared with CSS.
// An omitted paint or filter attribute can leave the choice to the drawing.
func (c Computed) presentation(name string) (string, bool) {
	switch name {
	case "stroke":
		return c.SVGStroke, true
	case "pointer-events":
		switch c.declared.value(name, true) {
		case "", "auto", "visiblepainted":
			return "visiblePainted", true
		case "visiblefill":
			return "visibleFill", true
		case "visiblestroke":
			return "visibleStroke", true
		}
	case "writing-mode":
		if c.declared.value(name, true) == "" {
			return "lr-tb", true
		}
	case "color-interpolation-filters":
		switch v := c.declared.value(name, true); v {
		case "srgb":
			return "sRGB", true
		case "linearrgb":
			return "linearRGB", true
		default:
			return v, true
		}
	case "flood-color", "lighting-color", "stop-color":
		v := c.declared.value(name, false)
		if v == "currentcolor" {
			v = "currentColor"
		}
		return v, true
	}
	return "", false
}

// drawn returns what the animate and set elements in an SVG element give its
// properties, as a page at rest shows them. As with an animation of a style
// rule, one that ends soon has ended, and any other is where it starts.
func (a *resolver) drawn() (out []cascade.Declaration) {
	if a.element == nil || a.element.Namespace != "svg" || a.part != "" {
		return nil
	}
	for n := a.element.FirstChild; n != nil; n = n.NextSibling {
		if n.Type != html.ElementNode || n.Namespace != "svg" || n.Data != "animate" && n.Data != "set" {
			continue
		}
		name, _ := state.Attr(n, "attributeName")
		switch name = strings.TrimSpace(name); name {
		case "fill", "stroke", "color", "opacity", "fill-opacity", "stroke-opacity", "stroke-width", "stroke-dasharray", "stroke-dashoffset", "visibility", "display":
		default:
			continue
		}
		if value := a.resting(n, name); value != "" {
			out = append(out, cascade.Declaration{Declaration: parser.Declaration{Name: name, Value: value}})
		}
	}
	return out
}

// resting returns the value that an animate or set element gives a property at
// rest, or at the time that its page was stopped, or nothing if it leaves what
// is under it.
func (a *resolver) resting(n *html.Node, name string) string {
	get := func(name string) string {
		v, _ := state.Attr(n, name)
		return strings.TrimSpace(v)
	}
	list := []string{get("from"), get("to")}
	if n.Data == "set" {
		list = list[1:]
	} else if values := strings.Split(strings.Trim(get("values"), "; \t\r\n"), ";"); values[0] != "" {
		list = values
	}
	last := strings.TrimSpace(list[len(list)-1])
	begin, ok := clock(get("begin"))
	if get("begin") != "" && !ok { // it waits for an event or a script
		return ""
	}
	end := math.Inf(1)
	length, timed := clock(get("dur"))
	if timed = timed && length > 0; timed {
		turns, known := 1.0, true
		if count := get("repeatCount"); count == "indefinite" {
			turns = math.Inf(1)
		} else if count != "" {
			var err error
			turns, err = cssvalue.Number(count)
			known = err == nil
		}
		if whole := get("repeatDur"); known && whole == "indefinite" {
			turns = math.Inf(1)
		}
		if known {
			end = begin + length*turns
		}
	} else if n.Data == "animate" {
		return "" // without a length there is nothing to go through
	}
	now, held := clock(get("data-else-animation"))
	if !held && end <= anim.RestSeconds {
		now = end
	}
	switch {
	case now < begin:
		return ""
	case now >= end:
		if get("fill") == "freeze" {
			return last
		}
		return ""
	case !timed || len(list) == 1:
		return strings.TrimSpace(list[0])
	}
	part := math.Mod(now-begin, length) / length
	if get("calcMode") == "discrete" {
		return strings.TrimSpace(list[int(part*float64(len(list)))])
	}
	at, part := math.Modf(part * float64(len(list)-1))
	from, to := strings.TrimSpace(list[int(at)]), strings.TrimSpace(list[int(at)+1])
	if from == "" || part == 0 {
		return from
	}
	return a.mix(name, from, to, part)
}

// clock reads a time as SVG writes them: a number of seconds, one with a unit,
// or hours, minutes and seconds with colons between them.
func clock(s string) (float64, bool) {
	s = syntax.ASCIILower(strings.TrimSpace(s))
	if strings.Contains(s, ":") {
		total := 0.0
		for part := range strings.SplitSeq(s, ":") {
			v, err := cssvalue.Number(part)
			if err != nil || v < 0 {
				return 0, false
			}
			total = total*60 + v
		}
		return total, true
	}
	v, unit, ok := cssvalue.Dimension(s)
	switch unit {
	case "", "s":
		return v, ok
	case "ms":
		return v * .001, ok
	case "min":
		return v * 60, ok
	case "h":
		return v * 3600, ok
	}
	return 0, false
}

// holdsShapes reports whether an element is, or has in it, a part of an SVG
// that others can refer to by its id. What is in a template is no part of the
// page.
func (a *resolver) holdsShapes(n *html.Node) bool {
	if a.shapes == nil {
		a.shapes = map[*html.Node]bool{}
		top := n
		for top.Parent != nil {
			top = top.Parent
		}
		var mark func(n *html.Node) bool
		mark = func(n *html.Node) bool {
			if n.DataAtom == atom.Template {
				return false
			}
			id := ""
			if n.Namespace == "svg" {
				id, _ = state.Attr(n, "id")
			}
			holds := id != ""
			for child := range n.ChildNodes() {
				if child.Type == html.ElementNode && mark(child) {
					holds = true
				}
			}
			if holds {
				a.shapes[n] = true
			}
			return holds
		}
		mark(top)
	}
	return a.shapes[n]
}
