package style

import (
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/typography"
)

func fontShorthand(name string) bool {
	return name == "font" || name == "font-variant" || name == "font-synthesis"
}

// relativeWeight works out bolder and lighter.
func relativeWeight(v string, parent int) string {
	switch {
	case v == "bolder" && parent < 350, v == "lighter" && parent >= 550 && parent < 750:
		return "400"
	case v == "bolder" && parent < 550, v == "lighter" && parent >= 750:
		return "700"
	case v == "bolder":
		return strconv.Itoa(max(parent, 900))
	case v == "lighter":
		return strconv.Itoa(min(parent, 100))
	}
	return v
}

// fontLonghands splits a font shorthand. It is empty for a value that is
// not valid.
func fontLonghands(name, value string) []parser.Declaration {
	value, ok := Specified(name, strings.TrimSpace(value))
	if !ok {
		return nil
	}
	list, _ := longhands(name, value)
	return list
}

// Relative sizes follow a 1.2 scale, with medium at the initial CSS size.
func fontSize(v string, parent, root float64, viewport int) (float64, bool) {
	switch v {
	case "initial":
		return 16, true
	case "smaller":
		return parent / 1.2, true
	case "larger":
		return parent * 1.2, true
	case "xx-small":
		return 9, true
	case "x-small":
		return 10, true
	case "small":
		return 13, true
	case "medium":
		return 16, true
	case "large":
		return 18, true
	case "x-large":
		return 24, true
	case "xx-large":
		return 32, true
	case "xxx-large":
		return 48, true
	}
	x, ok := length(v, parent, root, viewport)
	return x.CSSPixels(parent), ok
}

var sizeKeywords = []string{"xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large"}

// fixedSizes are the keyword sizes of text in the monospace family alone,
// whose medium is 13px.
var fixedSizes = [...]float64{9, 10, 12, 13, 16, 20, 26, 39}

// fontKeyword numbers a font-size keyword from 1, or gives 0.
func fontKeyword(v string) int8 {
	if v == "initial" {
		v = "medium"
	}
	return int8(slices.Index(sizeKeywords, v) + 1)
}

// settleFontSize gives text whose only family is monospace the smaller size
// that browsers show it at: 13px where other text is 16px. A size the page
// gives as a length such as 20px is kept, and one that an ancestor gave too.
func (c *Computed) settleFontSize(parent *Computed) {
	c.fixedFamily = syntax.ASCIILower(strings.TrimSpace(c.Families)) == "monospace"
	was := parent != nil && parent.fixedFamily
	switch {
	case c.sizeKeyword > 0 && c.fixedFamily:
		c.Size = fixedSizes[c.sizeKeyword-1]
	case c.sizeKeyword > 0 && was:
		c.Size, _ = fontSize(sizeKeywords[c.sizeKeyword-1], 0, 0, 0)
	case c.sizeKeyword == 0 && !c.sizeFixed && c.fixedFamily && !was:
		c.Size *= 13. / 16
	case c.sizeKeyword == 0 && !c.sizeFixed && was && !c.fixedFamily:
		c.Size *= 16. / 13
	}
}

type specifiedFont struct {
	value string
	ok    bool
}

// Reuse the grammar check after substitution and numeric resolution. Keep
// the original case of quoted family names and feature tags in the key.
func (a *resolver) specifiedFont(name, value string) (string, bool) {
	if len(value) > 512 {
		return Specified(name, value)
	}
	key := [2]string{name, value}
	if v, found := a.fontValues[key]; found {
		return v.value, v.ok
	}
	v, ok := Specified(name, value)
	if len(a.fontValues) < 128 {
		if a.fontValues == nil {
			a.fontValues = make(map[[2]string]specifiedFont)
		}
		a.fontValues[key] = specifiedFont{v, ok}
	}
	return v, ok
}

// firstFont is the style with the first available font.
func (a *resolver) firstFont(c *Computed) typography.Style {
	if a.faces == nil {
		a.faces = typography.Faces{}
	}
	// During preparation the resource plan has no faces yet. Measure with
	// the same system fallback it will bind, leaving author fonts to the
	// normal FontMetricsChanged check when they arrive.
	fonts := a.bound
	if fonts == nil && a.useSystem {
		for key := range c.FontKeys {
			if faces := key.SystemFace(); faces != nil {
				fonts = Fonts{key: faces}
				break
			}
		}
	}
	fonts.bind(nil, c, font.SpaceSample) // the first available font has a space
	s := c.Style
	s.LetterSpacing, s.WordSpacing = 0, 0
	return s
}

// Keep the inputs at the point of resolution. A font-size may use the
// parent's font, and root-relative units may use a different family.
type fontMeasure struct {
	unit  string
	font  Inherited
	value float64
}

// Bound storage to one measurement per element. Multiple dependencies
// and font-size-adjust:from-font take the full cascade path.
var remeasureAll = &fontMeasure{}

func (a *resolver) measure(target *Computed, unit string, c, line *Computed) float64 {
	if unit == "lh" {
		if line.Line.Set {
			return line.Line.CSSPixels(line.Size)
		}
		c = line
	}
	value := a.metric(unit, *c)
	// The query container is a temporary copy. A change in its metrics
	// needs to restyle the element matched by the rule.
	if a.queryFor != nil {
		target = a.queryFor
	}
	if target.fontMeasure != nil {
		target.fontMeasure = remeasureAll
	} else {
		target.fontMeasure = &fontMeasure{unit, c.Inherited, value}
	}
	return value
}

// FontMetricsChanged reports whether binding fonts can change resolved lengths.
func (m Map) FontMetricsChanged(fonts Fonts) bool {
	if len(fonts) == 0 {
		return false
	}
	a := resolver{bound: fonts}
	defer func() { a.faces.Close() }()
	for _, c := range m {
		if f := c.fontMeasure; f != nil {
			if f == remeasureAll || a.metric(f.unit, Computed{Inherited: f.font}) != f.value {
				return true
			}
		}
	}
	return false
}

func (a *resolver) metric(unit string, c Computed) float64 {
	s := a.firstFont(&c)
	if c.Sideways && (unit == "ic" || unit == "ch" && c.UprightText && !c.SidewaysMode) {
		r := '0'
		if unit == "ic" {
			r = '水'
		}
		if advance := s.VerticalAdvance(r); advance > 0 {
			return advance * s.Size
		}
		return s.Size
	}
	// A Times digit occupies half an em. The worker may not have the
	// system face that the renderer binds later.
	if unit == "ch" && s.Web == nil && c.Families == "Times New Roman" {
		return s.Size / 2
	}
	if unit == "ic" && s.Web == nil {
		return s.Size // the bundled fonts have no ideographs
	}
	if unit == "lh" {
		above, below := a.faces.Line(c.Style)
		return float64(above + below)
	}
	face := a.faces.Face(s)
	switch unit {
	case "ch", "ic":
		r := '0'
		if unit == "ic" {
			r = '水'
		}
		if s.Web != nil && !s.Web.Has(r) && s.Then != nil && s.Then.Has(r) {
			s.Web, s.Then = s.Then, nil
			face = a.faces.Face(s)
		}
		if advance, ok := face.GlyphAdvance(r); ok && advance >= 0 {
			if advance == 0 {
				return 0
			}
			return a.faces.Advance(s, r) // unrounded, as many may be asked for
		}
	case "cap":
		if m := face.Metrics(); m.CapHeight > 0 {
			return float64(m.CapHeight) / 64
		}
	case "ex":
		return a.faces.XHeight(s)
	}
	size, _ := value.RelativeLength(unit, s.Size, s.Size, 0, 0)
	return size
}
