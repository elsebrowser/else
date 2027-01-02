package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/shape"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/resource"

	"golang.org/x/net/html"
)

// numeric returns the calculation rules for the physical property.
func numeric(name string) cssvalue.Numeric {
	return properties[cascade.PhysicalName(standardName(name))].Numbers
}

// numbers resolves the maths and the lengths in a declaration before any
// property reads its value. It reports false for maths that is not valid.
func (a *resolver) numbers(c, parent *Computed, root float64, name, value string) (string, bool) {
	return a.numbersFor(c, parent, root, name, value, nil)
}
func (a *resolver) numbersFor(c, parent *Computed, root float64, name, value string, sheet *html.Node) (string, bool) {
	if !strings.ContainsAny(value, "0123456789(") {
		return value, true
	}
	if number, ok := strings.CutSuffix(value, "ch"); ok && a.none == 0 && c.Display != None && !(c.Sideways && c.UprightText) && (name == "width" || name == "max-width") && strings.Trim(number, "0123456789.") == "" {
		return value, true // measured in the final font by layout
	}
	// Validate the digit count before simplification loses the token types.
	if name == "text-combine-upright" && strings.Contains(value, "(") {
		if _, ok := Specified(name, value); !ok {
			return "", false
		}
	}
	// Short tokens such as 0 and 1px cost less to scan than to hash.
	key := [2]string{name, value}
	constant := len(value) >= 6 && len(value) <= 256 && len(name) <= 64
	if constant {
		if result, ok := a.constants[key]; ok {
			return result, true
		}
	}
	from := c
	if strings.HasPrefix(name, "font-") {
		from = parent
	}
	if name != "font-size" && a.root == nil {
		root = c.Size // the root element's own size
	}
	units := cssvalue.Units{
		Length: func(unit string) (float64, bool) {
			constant = false
			line := from
			if name == "line-height" {
				line = parent
			}
			return a.relative(unit, c, from, line, root)
		},
		Sibling: func(count bool) int {
			constant = false
			// An exposed part has no visible siblings in the outer tree.
			if sheet != nil && a.scopes[a.element] != nil && a.scopes[sheet] != a.scopes[a.element] {
				return 1
			}
			return a.siblings(a.element, count)
		},
	}
	result, ok := cssvalue.ResolveNumbers(value, &units, numeric(name))
	switch name {
	case "initial-letter":
		// Only the sink is an integer. Round its calculation before the
		// resulting declaration is checked against the property grammar.
		if ok && strings.Contains(value, "(") {
			if parts := syntax.SplitValues(value, false); len(parts) == 2 && strings.Contains(parts[1], "(") {
				if first, _, found := strings.Cut(result, " "); found {
					how := numeric(name)
					how.Integer = true
					sink, valid := cssvalue.ResolveNumbers(parts[1], &units, how)
					return first + " " + sink, valid
				}
			}
		}
	case "text-shadow", "box-shadow":
		// Only math can produce a valid negative blur. Check the authored
		// list before clamping the third length of each computed shadow.
		if ok && strings.Contains(result, "-") && strings.Contains(value, "(") {
			if _, valid := Specified(name, value); valid {
				parts := syntax.SplitValues(result, true)
				for i, part := range parts {
					fields := syntax.SplitValues(part, false)
					lengths := 0
					for j, field := range fields {
						if n, _, isLength := cssvalue.Dimension(field); isLength {
							lengths++
							if lengths == 3 && n < 0 {
								fields[j] = "0px"
								parts[i] = strings.Join(fields, " ")
							}
						}
					}
				}
				result = strings.Join(parts, ", ")
			}
		}
	case "filter", "backdrop-filter":
		if ok && strings.Contains(result, "(-") && result != value {
			if _, valid := Specified(name, value); valid {
				result = clampFilters(result)
			}
		}
	case "clip-path", "shape-outside", "background-image", "mask-image", "background", "mask":
		if ok && strings.Contains(result, "-") && result != value {
			if _, valid := Specified(name, value); valid {
				result = shape.LeastSizes(result)
			}
		}
	}
	// The unit callbacks also record dependencies for later restyles.
	if ok && constant {
		a.constants.Put(key, result, 512)
	}
	return result, ok
}

func (a *resolver) relative(unit string, target, c, line *Computed, root float64) (float64, bool) {
	switch unit {
	case "vi", "vb", "svi", "svb", "lvi", "lvb", "dvi", "dvb":
		if target.Sideways {
			return cssvalue.RelativeLength(unit, c.Size, root, a.height, a.width)
		}
	case "ch", "ic", "cap", "ex", "lh":
		return a.measure(target, unit, c, line), true
	case "rch", "ric", "rcap", "rex", "rlh":
		from := a.root
		if from == nil {
			from = c // on the root element itself
		} else {
			line = from
		}
		return a.measure(target, unit[1:], from, line), true
	case "cqw", "cqi", "cqh", "cqb", "cqmin", "cqmax":
		if a.probe != nil {
			a.probe.add(a.element)
		}
		width, height := a.container()
		// Select each physical axis independently, then use the writing
		// mode of the element that consumes the length.
		if target.Sideways && (unit == "cqi" || unit == "cqb") {
			width, height = height, width
		}
		size := width
		switch unit {
		case "cqh", "cqb":
			size = height
		case "cqmin":
			size = min(width, height)
		case "cqmax":
			size = max(width, height)
		}
		return size / 100, true
	}
	return cssvalue.RelativeLength(unit, c.Size, root, a.width, a.height)
}

// container measures the nearest query container on each axis, or else the
// viewport.
func (a *resolver) container() (width, height float64) {
	width, height = float64(a.width), float64(a.height)
	if a.element == nil || len(a.metrics) == 0 {
		return width, height
	}
	haveX, haveY := false, false
	from := a.element.Parent
	// The originating element is the first ancestor of a pseudo-element.
	if a.part != "" || a.highlight != nil && a.highlight.resolving {
		from = a.element
	}
	for n := from; n != nil; n = n.Parent {
		m, ok := a.metrics[n]
		if !ok || !m.Inline {
			continue
		}
		x, y := m.Width, m.Height
		if !haveX && (!m.Vertical || m.Block) {
			width, haveX = x, true
		}
		if !haveY && (m.Block || m.Vertical) {
			height, haveY = y, true
		}
		if haveX && haveY {
			break
		}
	}
	return width, height
}

// Index each requested sibling group once per cascade. The final child
// holds the total even when it is trailing whitespace or a comment.
func (a *resolver) siblings(n *html.Node, count bool) int {
	a.counted = true
	// Slot assignment changes the layout tree, not the DOM sibling list.
	if n != nil && a.motion != nil {
		if original := a.motion.node(n); original != nil {
			n = original
		}
	}
	if n == nil || n.Parent == nil {
		return 1
	}
	if count {
		n = n.Parent.LastChild
	}
	if index, ok := a.siblingIndex[n]; ok {
		return index
	}
	if a.siblingIndex == nil {
		a.siblingIndex = make(map[*html.Node]int)
	}
	index := 0
	for child := range n.Parent.ChildNodes() {
		if child.Type == html.ElementNode {
			index++
		}
		a.siblingIndex[child] = index
	}
	return a.siblingIndex[n]
}

// fontRelative reports whether a value has a length that depends on the
// element's own font.
func fontRelative(value string, root bool) bool { return relativeMetric(value, root, false) }
func relativeMetric(value string, root, lineOnly bool) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' || i > 0 && (value[i-1] == '-' && i > 1 && value[i-2] == '-' || value[i-1] == '_' || value[i-1]|0x20 >= 'a' && value[i-1]|0x20 <= 'z') {
			continue
		}
		for i < len(value) && (value[i] >= '0' && value[i] <= '9' || value[i] == '.') {
			i++
		}
		end := i
		for end < len(value) && value[end]|0x20 >= 'a' && value[end]|0x20 <= 'z' {
			end++
		}
		unit := syntax.ASCIILower(value[i:end])
		if lineOnly && unit != "lh" && unit != "rlh" {
			i = end - 1
			continue
		}
		switch unit {
		case "em", "ex", "ch", "ic", "cap", "lh":
			return true
		case "rem", "rex", "rch", "ric", "rcap", "rlh":
			if root {
				return true
			}
		}
		i = end - 1
	}
	return false
}

// SVGLength resolves a live SVG geometry attribute in the element's CSS
// context. Unitless SVG numbers already denote user units.
func SVGLength(n *html.Node, c Computed, width, height int, metrics map[*html.Node]ContainerMetrics, raw string, base float64) float64 {
	raw = strings.TrimSpace(raw)
	if v, err := cssvalue.Number(raw); err == nil {
		return v
	}
	a := resolver{element: n, width: width, height: height, metrics: metrics}
	units := cssvalue.Units{Length: func(unit string) (float64, bool) { return a.relative(unit, &c, &c, &c, 16) }}
	v, ok := cssvalue.ResolveNumbers(raw, &units, cssvalue.Numeric{Kinds: []int{cssvalue.KindLength, cssvalue.KindPercent}})
	if !ok {
		return 0
	}
	l, ok := cssvalue.ParseLength(v, c.Size, 16, width)
	if !ok {
		return 0
	}
	return l.Evaluate(base)
}

// A page chooses these values, and each sizes a buffer or a loop when the
// page is laid out or painted. They are held to what a real page uses.
// Numbers with no entry here are read with cssvalue.Number, which holds them to
// what layout can count.
var (
	// FontSizes are in CSS pixels. Larger text is drawn as a picture.
	FontSizes = cssvalue.Range{Low: 0, High: resource.MaxFontSize}
	// LineThicknesses are of underlines and the like, which are a tenth of
	// the text's size when the page sets none.
	LineThicknesses = cssvalue.Range{Low: 1, High: 256}
	// fontAspects are the ratios of font-size-adjust: a small letter's
	// height over the font's size, which is near a half.
	fontAspects  = cssvalue.Range{Low: 0, High: 4}
	columnCounts = cssvalue.Range{Low: 1, High: 1000}
)

type Length = cssvalue.Length

func length(v string, em, root float64, viewport int) (Length, bool) {
	return cssvalue.ParseLength(v, em, root, viewport)
}
func unit(v string, em, root float64, viewport int) (Length, bool) {
	return cssvalue.Unit(v, em, root, viewport)
}
