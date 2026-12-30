package property

import (
	"strings"

	g "github.com/elsebrowser/else/internal/css/grammar"
)

func (r *grammarRules) descriptors() map[string]*g.Rule {
	groups := map[string]*g.Rule{
		"@font-face/font-family": r.familyListName,
		"@font-face/font-style": g.Choice(
			r.auto, r.normal, g.Keyword("italic"), g.Keyword("left"), g.Keyword("right"),
			g.WriteAs(g.Sequence(g.Keyword("oblique"), g.ShortList(r.zeroAngle, 2)), "normal"),
			g.Sequence(g.Keyword("oblique"), g.ShortRange(r.tiltAngle, 0, 2)),
		),
		"@font-face/font-weight":             g.Choice(r.auto, g.ShortList(r.faceWeight, 2)),
		"@font-face/font-width":              g.Choice(r.auto, g.ShortList(g.FontWidth, 2)),
		"@font-face/font-display":            g.Keywords("auto", "block", "swap", "fallback", "optional"),
		"@font-face/font-feature-settings":   r.fontFeatures,
		"@font-face/font-variation-settings": r.fontVariations,
		"@font-face/font-language-override":  g.Choice(r.normal, r.quotedString),
		"@font-face/size-adjust":             r.nonnegativePercentage,
		"@font-face/ascent-override @font-face/descent-override @font-face/line-gap-override": g.Choice(r.normal, r.nonnegativePercentage),
		"@font-face/source": g.Choice(
			g.Sequence(
				r.url, g.Optional(g.Function("format", r.fontFormat)),
				g.Optional(g.Function("tech", g.CommaList(r.fontTech))),
			),
			g.Function("local", r.familyListName),
		),
		"@font-palette-values/font-family":     g.CommaList(r.familyListName),
		"@font-palette-values/base-palette":    g.Choice(g.Keyword("light"), g.Keyword("dark"), r.nonnegativeInteger),
		"@font-palette-values/override-colors": g.CommaList(g.Sequence(r.nonnegativeInteger, r.color)),
		"@font-feature-values/font-display":    g.Keywords("auto", "block", "swap", "fallback", "optional"),
		"@font-feature-values/families":        g.CommaList(r.familyListName),
		"@page/size":                           g.Choice(r.auto, g.ShortList(r.nonnegativeLength, 2), g.AnyOf(r.pageSize, g.Keywords("portrait", "landscape"))),
		"@page/page-orientation":               g.Keywords("upright", "rotate-left", "rotate-right"),
		"@counter-style/system": g.Choice(
			g.Keyword("cyclic"), g.Keyword("numeric"), g.Keyword("alphabetic"), g.Keyword("symbolic"),
			g.Keyword("additive"),
			g.Sequence(g.Keyword("fixed"), g.Optional(r.integer)),
			g.Sequence(g.Keyword("extends"), r.counterStyle),
		),
		"@counter-style/symbols":                      g.OneOrMore(r.symbol),
		"@counter-style/negative":                     g.Repeated(r.symbol, 1, 2),
		"@counter-style/prefix @counter-style/suffix": r.symbol,
		"@counter-style/range":                        g.Choice(r.auto, g.CommaList(g.Repeated(g.Choice(r.integer, g.Keyword("infinite")), 2, 2))),
		"@counter-style/weighted":                     g.AllOf(r.nonnegativeInteger, r.symbol),
		"@counter-style/fallback":                     r.counterStyle,
		"@counter-style/speak-as":                     g.Choice(r.auto, g.Keyword("bullets"), g.Keyword("numbers"), g.Keyword("words"), g.Keyword("spell-out"), r.counterStyle),
		"@keyframes/name":                             r.keyframes,
	}
	out := make(map[string]*g.Rule, len(groups))
	for names, g := range groups {
		for name := range strings.FieldsSeq(names) {
			out[name] = g
		}
	}
	return out
}
