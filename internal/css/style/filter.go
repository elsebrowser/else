package style

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

// filters reads the filter property in lower case. The list is nil for none,
// and leaves out any that change nothing.
func (c *Computed) filters(v string, root float64) ([]paint.Filter, bool) {
	if v == "none" || v == "initial" || v == "unset" {
		return nil, true
	}
	list := []paint.Filter{}
	for v != "" {
		i := strings.IndexByte(v, '(')
		if i < 1 {
			return nil, false
		}
		name := v[:i]
		body, rest, ok := syntax.FunctionArgs(v[i:])
		if !ok {
			return nil, false
		}
		body, v = strings.TrimSpace(body), strings.TrimSpace(rest)
		var f paint.Filter
		switch name {
		case "blur":
			if body == "" {
				continue
			}
			d, ok := length(body, c.Size, root, c.viewport)
			if !ok || d.Percent || d.Evaluate(0) < 0 {
				return nil, false
			}
			if f.Blur = d.Evaluate(0); f.Blur == 0 {
				continue
			}
		case "drop-shadow":
			shadow, current, ok := c.dropShadow(body, root)
			f.Current = current
			if !ok {
				return nil, false
			}
			f.Shadow, f.Blur = shadow, shadow.Blur
		default:
			var amount float64
			switch {
			case name == "hue-rotate":
				amount, ok = value.Radians(body)
				ok = ok || body == ""
			case body == "":
				amount = 1
			default:
				amount, ok = transform.ScaleFactor(body)
				ok = ok && amount >= 0
			}
			if !ok {
				return nil, false
			}
			f.Colours = colourFilter(name, amount)
			if f.Colours == nil {
				return nil, false
			}
			if *f.Colours == ([4][5]float64{{1}, {0, 1}, {0, 0, 1}, {0, 0, 0, 1}}) {
				continue
			}
		}
		list = append(list, f)
	}
	return list, true
}

func (c *Computed) dropShadow(v string, root float64) (*paint.Shadow, bool, bool) {
	read := *c
	read.TextShadows = nil
	read.shadows(v, root, true)
	if len(read.TextShadows) != 1 || v == "none" {
		return nil, false, false
	}
	sh := read.TextShadows[0]
	if sh.Current {
		sh.Colour = c.Colour
	}
	return &paint.Shadow{Offset: image.Pt(sh.X, sh.Y), Blur: sh.Blur, Colour: sh.Colour}, sh.Current, true
}

// colourFilter returns the matrix of a filter, or nil if there is none of that
// name. See https://drafts.fxtf.org/filter-effects/#ShorthandEquivalents.
func colourFilter(name string, x float64) *[4][5]float64 {
	m := [4][5]float64{3: {3: 1}}
	// mix goes from the first matrix to the second.
	mix := func(from, to [3][3]float64, x float64) {
		for i := range from {
			for j := range from[i] {
				m[i][j] = from[i][j]*(1-x) + to[i][j]*x
			}
		}
	}
	same := [3][3]float64{{1}, {0, 1}, {0, 0, 1}}
	grey := [3]float64{.2126, .7152, .0722}
	short := [3]float64{.213, .715, .072}
	switch name {
	case "brightness":
		mix([3][3]float64{}, same, x)
	case "contrast":
		mix([3][3]float64{}, same, x)
		for i := range 3 {
			m[i][4] = .5 - .5*x
		}
	case "invert":
		x = min(1, x)
		mix(same, [3][3]float64{{-1}, {0, -1}, {0, 0, -1}}, x)
		for i := range 3 {
			m[i][4] = x
		}
	case "opacity":
		mix([3][3]float64{}, same, 1)
		m[3][3] = min(1, x)
	case "grayscale":
		mix(same, [3][3]float64{grey, grey, grey}, min(1, x))
	case "sepia":
		mix(same, [3][3]float64{{.393, .769, .189}, {.349, .686, .168}, {.272, .534, .131}}, min(1, x))
	case "saturate":
		mix([3][3]float64{short, short, short}, same, x)
	case "hue-rotate":
		sin, cos := math.Sincos(x)
		turn := [3][3]float64{{-.213, -.715, .928}, {.143, .140, -.283}, {-.787, .715, .072}}
		mix([3][3]float64{short, short, short}, same, cos)
		for i := range 3 {
			for j := range 3 {
				m[i][j] += turn[i][j] * sin
			}
		}
	default:
		return nil
	}
	return &m
}

// A missing shadow colour tracks the element's current colour, including
// while that colour is animated. Supply all three lengths before pairing.
func (a *resolver) filterEndpoints(c, parent *Computed, name, text string) string {
	if parent != nil {
		root := parent.Size
		if a.root != nil {
			root = a.root.Size
		}
		if v, ok := a.numbers(c, parent, root, name, text); ok {
			text = v
		}
	}
	if v, ok := Specified(name, text); ok {
		text = v
	}
	return anim.FilterShadows(text)
}

func filterList(name string) bool { return name == "filter" || name == "backdrop-filter" }

func computedFilter(c *Computed, text string) string {
	list, ok := syntax.Tokens(text)
	if !ok {
		return text
	}
	for i, t := range list {
		if !t.Function || t.Folded == "url" {
			continue
		}
		arg := grammar.TokenText(t.Args)
		switch t.Folded {
		case "blur":
			if arg == "" {
				arg = "0px"
			}
		case "hue-rotate":
			if arg == "" {
				arg = "0deg"
			}
		case "drop-shadow":
			if c != nil {
				arg = strings.TrimSuffix(computedShadow(c, arg), " 0px")
			}
		default:
			if arg == "" {
				arg = "1"
			} else if amount, ok := transform.ScaleFactor(arg); ok {
				arg = value.Plain(amount)
			}
		}
		list[i].Text = t.Folded + "(" + arg + ")"
	}
	return grammar.TokenText(list)
}

// Clamp negative computed amounts without clipping signed shadow offsets or angles.
func clampFilters(text string) string {
	list, ok := syntax.Tokens(text)
	if !ok {
		return text
	}
	for i, t := range list {
		if t.Folded == "drop-shadow" && len(t.Args) == 4 {
			if n, u, ok := value.Dimension(t.Args[3].Text); ok && n < 0 {
				t.Args[3].Text = "0" + u
				list[i].Text = "drop-shadow(" + grammar.TokenText(t.Args) + ")"
			}
		}
		if t.Folded == "hue-rotate" || t.Folded == "url" {
			continue
		}
		if len(t.Args) == 1 {
			if v, u, ok := value.Dimension(t.Args[0].Text); ok && v < 0 {
				list[i].Text = t.Folded + "(0" + u + ")"
			}
		}
	}
	return grammar.TokenText(list)
}

// SVGColourMatrix parses colour matrices that preserve transparent black and
// can be composed using the same raster operations as CSS filters.
func SVGColourMatrix(kind, values string) *[4][5]float64 {
	fields := strings.Fields(strings.ReplaceAll(values, ",", " "))
	var m [4][5]float64
	for i, field := range fields {
		v, err := strconv.ParseFloat(field, 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) || i >= 20 {
			return nil
		}
		m[i/5][i%5] = v
	}
	switch kind {
	case "", "matrix":
		if len(fields) == 20 && m[3][4] == 0 {
			return &m
		}
	case "hueRotate":
		if len(fields) == 1 {
			return colourFilter("hue-rotate", m[0][0]*math.Pi/180)
		}
	case "saturate":
		if len(fields) == 1 {
			return colourFilter("saturate", m[0][0])
		}
	case "luminanceToAlpha":
		return &[4][5]float64{3: {.2125, .7154, .0721}}
	}
	return nil
}
