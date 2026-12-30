package style

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/font"
	short "github.com/elsebrowser/else/internal/css/style/shorthand"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/typography"
)

// variantFeatures gives the features that each value turns on. A name starting
// with a minus sign is turned off.
var variantFeatures = map[string][]string{
	"common-ligatures": {"liga", "clig"}, "no-common-ligatures": {"-liga", "-clig"},
	"discretionary-ligatures": {"dlig"}, "no-discretionary-ligatures": {"-dlig"},
	"historical-ligatures": {"hlig"}, "no-historical-ligatures": {"-hlig"},
	"contextual": {"calt"}, "no-contextual": {"-calt"},
	"lining-nums": {"lnum"}, "oldstyle-nums": {"onum"}, "proportional-nums": {"pnum"}, "tabular-nums": {"tnum"},
	"diagonal-fractions": {"frac"}, "stacked-fractions": {"afrc"}, "ordinal": {"ordn"}, "slashed-zero": {"zero"},
	"jis78": {"jp78"}, "jis83": {"jp83"}, "jis90": {"jp90"}, "jis04": {"jp04"}, "simplified": {"smpl"}, "traditional": {"trad"},
	"full-width": {"fwid"}, "proportional-width": {"pwid"}, "ruby": {"ruby"},
	"historical-forms": {"hist"},
}

// chooseGlyphs works out the features that a style asks of its font. The more
// general properties give way to font-feature-settings.
func (c *Computed) chooseGlyphs(a *resolver, parent *Computed) {
	// The family selects named alternates. Spacing only affects whether
	// common ligatures are disabled, regardless of its magnitude.
	if parent != nil && c.featureText == parent.featureText && c.variants == parent.variants &&
		(c.LetterSpacing == 0) == (parent.LetterSpacing == 0) &&
		(c.Families == parent.Families || len(a.sheetState.FeatureValues) == 0) {
		c.Caps, c.Raised, c.Features = parent.Caps, parent.Raised, parent.Features
		return
	}
	c.Caps, c.Raised = "", ""
	c.Features = ""
	if c.variants == [len(c.variants)]string{} && c.featureText == "" && c.LetterSpacing == 0 {
		return
	}
	on := typography.Features{}
	if c.LetterSpacing != 0 {
		on["liga"], on["clig"] = 0, 0
	}
	for i, value := range c.variants {
		if short.VariantNames[i] == "font-variant-caps" {
			c.Caps = value
			continue
		}
		if short.VariantNames[i] == "font-variant-position" {
			c.Raised = value
			continue
		}
		if value == "none" { // of ligatures
			value = "no-common-ligatures no-discretionary-ligatures no-historical-ligatures no-contextual"
		}
		t, _ := syntax.Tokens(value)
		for _, t := range t {
			if t.Function {
				a.alternates(c, t, on)
			}
			for _, tag := range variantFeatures[t.Folded] {
				if name, off := strings.CutPrefix(tag, "-"); off {
					on[name] = 0
				} else {
					on[tag] = 1
				}
			}
		}
	}
	set, _ := typography.FeatureSettings(c.featureText)
	maps.Copy(on, set)
	c.Features = on.String()
}

// alternates looks up the names in a function such as styleset() in the
// @font-feature-values rules of the font.
func (a *resolver) alternates(c *Computed, f syntax.Token, on typography.Features) {
	for _, name := range f.Args {
		values := a.featureValues(c, f.Folded, name.Text)
		if len(values) == 0 {
			continue
		}
		switch f.Folded {
		case "stylistic":
			on["salt"] = values[0]
		case "styleset":
			for _, n := range values {
				if n >= 1 && n <= 20 {
					on[numbered("ss", n)] = 1
				}
			}
		case "character-variant":
			if n := values[0]; n >= 1 && n <= 99 {
				on[numbered("cv", n)] = 1
				if len(values) > 1 {
					on[numbered("cv", n)] = values[1]
				}
			}
		case "swash":
			on["swsh"], on["cswh"] = values[0], values[0]
		case "ornaments":
			on["ornm"] = values[0]
		case "annotation":
			on["nalt"] = values[0]
		}
	}
}

func numbered(tag string, n int) string {
	return tag + strconv.Itoa(n/10) + strconv.Itoa(n%10)
}

func (a *resolver) featureValues(c *Computed, kind, name string) []int {
	for family := range strings.SplitSeq(syntax.ASCIILower(c.Families), ",") {
		family = strings.Trim(strings.TrimSpace(family), "'\"")
		if v := a.sheetState.FeatureValues[parser.FeatureName{Family: family, Kind: kind, Name: name}].Values; v != nil {
			return v
		}
	}
	return nil
}

// setGlyphs applies a property that chooses glyphs, or how to make those that
// a font does not have. It is false for any other property.
func (c *Computed) setGlyphs(a *resolver, name, value string) bool {
	i := slices.Index(short.VariantNames, name)
	switch name {
	case "font-feature-settings", "font-synthesis-weight", "font-synthesis-style", "font-synthesis-small-caps", "font-synthesis-position", "font-size-adjust", "font-width", "font-optical-sizing", "font-palette":
	default:
		if i < 0 {
			return false
		}
	}
	value, ok := a.specifiedFont(name, value)
	if !ok {
		return true
	}
	if syntax.WideKeyword(value) {
		c.copyGlyphs(name, &Computed{})
		return true
	}
	switch name {
	case "font-feature-settings":
		if _, valid := typography.FeatureSettings(value); valid {
			c.featureText = strings.TrimPrefix(value, "normal")
		}
	case "font-palette":
		c.paletteName = strings.TrimPrefix(value, "normal")
	case "font-synthesis-weight":
		c.PlainWeight = value == "none"
	case "font-synthesis-position":
		c.PlainPosition = value == "none"
	case "font-synthesis-small-caps":
		c.PlainCaps = value == "none"
	case "font-synthesis-style":
		c.synthesisStyle = strings.TrimPrefix(value, "auto")
	case "font-optical-sizing":
		c.plainOptical = value == "none"
	case "font-width":
		c.Stretch = font.Stretch(value)
	case "font-size-adjust":
		c.Adjust = a.sizeAdjust(*c, value)
		if strings.HasSuffix(value, "from-font") {
			c.fontMeasure = remeasureAll
		}
	default:
		c.variants[i] = strings.TrimPrefix(value, "normal")
	}
	return true
}

// copyGlyphs takes the value of a property of setGlyphs from another style.
func (c *Computed) copyGlyphs(name string, from *Computed) bool {
	switch name {
	case "font-feature-settings":
		c.featureText = from.featureText
	case "font-palette":
		c.paletteName = from.paletteName
	case "font-synthesis-weight":
		c.PlainWeight = from.PlainWeight
	case "font-synthesis-position":
		c.PlainPosition = from.PlainPosition
	case "font-synthesis-small-caps":
		c.PlainCaps = from.PlainCaps
	case "font-synthesis-style":
		c.synthesisStyle = from.synthesisStyle
	case "font-optical-sizing":
		c.plainOptical = from.plainOptical
	case "font-width":
		c.Stretch = from.Stretch
	case "font-size-adjust":
		c.Adjust = from.Adjust
	default:
		i := slices.Index(short.VariantNames, name)
		if i < 0 {
			return false
		}
		c.variants[i] = from.variants[i]
	}
	return true
}

func (a *resolver) sizeAdjust(c Computed, value string) (adjust typography.SizeAdjust) {
	if value == "none" {
		return adjust
	}
	metric, size, both := strings.Cut(value, " ")
	if both {
		adjust.Metric = metric
	} else {
		size = metric
	}
	adjust.Set = true
	if size != "from-font" {
		var err error
		adjust.Value, err = fontAspects.Number(size)
		adjust.Set = err == nil
		return adjust
	}
	c.Adjust = typography.SizeAdjust{}
	s := a.firstFont(&c)
	if adjust.Value = adjust.Measure(a.faces, s); adjust.Value == 0 {
		adjust.Value = 1
	}
	return adjust
}

func computedAdjust(c *Computed, value string) string {
	// The font rasterizer bounds the adjustment, but CSSOM exposes the
	// requested ratio. Only from-font needs the measured aspect.
	if !strings.HasSuffix(value, "from-font") {
		return value
	}
	if !c.Adjust.Set {
		return "none"
	}
	return strings.TrimSpace(c.Adjust.Metric + " " + cssvalue.FormatNumber(c.Adjust.Value))
}

func computedStretch(c *Computed, _ string) string {
	switch {
	case c.Stretch == 0:
		return "100%"
	case c.Stretch < 0.01:
		return "0%"
	}
	return cssvalue.FormatNumber(c.Stretch) + "%"
}

// computedSettings keeps the last value of each feature or axis, in the order
// of their tags.
func computedSettings(_ *Computed, value string) string {
	if value == "normal" {
		return value
	}
	last := map[string]string{}
	for _, setting := range syntax.SplitValues(value, true) {
		tag, _, _ := strings.Cut(setting[1:], setting[:1])
		last[tag] = setting
	}
	var out []string
	for _, tag := range slices.Sorted(maps.Keys(last)) {
		out = append(out, last[tag])
	}
	return strings.Join(out, ", ")
}
