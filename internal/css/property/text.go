package property

import g "github.com/elsebrowser/else/internal/css/grammar"

func (r *grammarRules) fontRules() {
	r.fontFeatures = g.Choice(
		r.normal,
		g.CommaList(
			g.Sequence(
				r.tag,
				g.Optional(g.Choice(g.Omit(g.Keywords("1", "on")), g.WriteAs(g.Keyword("off"), "0"), r.nonnegativeInteger)),
			),
		),
	)
	r.fontVariations = g.Choice(r.normal, g.CommaList(g.Sequence(r.tag, r.number)))
	r.familyListName = g.Choice(r.quotedString, r.familyName)

	// Each side of a mix can be a mix itself, up to a fixed depth.
	palette := g.Choice(r.normal, g.Keyword("light"), g.Keyword("dark"), r.dashedIdent)
	for range 8 {
		side := g.AllOf(palette, g.Optional(r.boundedPercent))
		r.paletteMix = g.Function("palette-mix", r.interpolation, r.comma, side, r.comma, side)
		palette = g.Choice(palette, r.paletteMix)
	}

	r.family = g.Choice(
		g.Keyword("serif"), g.Keyword("sans-serif"), g.Keyword("cursive"), g.Keyword("fantasy"),
		g.Keyword("monospace"), g.Keyword("system-ui"), g.Keyword("ui-serif"), g.Keyword("ui-sans-serif"),
		g.Keyword("ui-monospace"), g.Keyword("ui-rounded"), g.Keyword("math"), g.Keyword("emoji"),
		g.Keyword("fangsong"), g.Function("generic", r.customIdent), r.familyString,
		r.familyName,
	)
	r.fontSize = g.Choice(
		g.Keyword("xx-small"), g.Keyword("x-small"), g.Keyword("small"), g.Keyword("medium"),
		g.Keyword("large"), g.Keyword("x-large"), g.Keyword("xx-large"), g.Keyword("xxx-large"),
		g.Keyword("smaller"), g.Keyword("larger"), g.Keyword("math"), r.size,
	)
	r.faceWeight = g.Choice(r.normal, g.Keyword("bold"), r.weightNumber)
	r.fontFormat = g.Choice(
		g.Keyword("collection"), g.Keyword("embedded-opentype"), g.Keyword("opentype"),
		g.Keyword("svg"), g.Keyword("truetype"), g.Keyword("woff"), g.Keyword("woff2"),
		r.quotedString,
	)
	r.fontTech = g.Keywords(
		"features-opentype", "features-aat", "features-graphite", "color-colrv0", "color-colrv1", "color-svg",
		"color-sbix", "color-cbdt", "variations", "palettes", "incremental", "variations-avarv2",
	)
	r.fontWeight = g.Choice(r.normal, g.Keyword("bold"), g.Keyword("bolder"), g.Keyword("lighter"), r.weightNumber)
	r.lineHeight = g.Choice(r.normal, r.nonnegativeNumber, r.size)
	r.caps = g.Keywords("small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps")
	r.ligatures = g.AnyOf(
		g.Keywords("common-ligatures", "no-common-ligatures"),
		g.Keywords("discretionary-ligatures", "no-discretionary-ligatures"),
		g.Keywords("historical-ligatures", "no-historical-ligatures"), g.Keywords("contextual", "no-contextual"),
	)
	r.numerals = g.AnyOf(
		g.Keywords("lining-nums", "oldstyle-nums"),
		g.Keywords("proportional-nums", "tabular-nums"),
		g.Keywords("diagonal-fractions", "stacked-fractions"), g.Keyword("ordinal"),
		g.Keyword("slashed-zero"),
	)
	r.eastAsian = g.AnyOf(
		g.Keywords("jis78", "jis83", "jis90", "jis04", "simplified", "traditional"),
		g.Keywords("full-width", "proportional-width"), g.Keyword("ruby"),
	)
	r.alternates = g.AnyOf(
		g.Function("stylistic", r.customIdent), g.Keyword("historical-forms"),
		g.Function("styleset", g.CommaList(r.customIdent)),
		g.Function("character-variant", g.CommaList(r.customIdent)), g.Function("swash", r.customIdent),
		g.Function("ornaments", r.customIdent), g.Function("annotation", r.customIdent),
	)
}

func (r *grammarRules) textRules() {
	r.emphasisStyle = g.Choice(
		r.none,
		g.AnyOf(g.Keywords("filled", "open"), g.Keywords("dot", "circle", "double-circle", "triangle", "sesame")),
		r.quotedString,
	)

	r.autoSpacing = g.AnyOf(
		g.AnyOf(g.Keyword("ideograph-alpha"), g.Keyword("ideograph-numeric"), g.Keyword("punctuation")),
		g.Keywords("insert", "replace"),
	)

	r.decoration = g.AnyOf(g.Keyword("underline"), g.Keyword("overline"), g.Keyword("line-through"), g.Keyword("blink"))
	r.thickness = g.Choice(g.Keyword("from-font"), r.lengthPercentage)
	r.overflow = g.Choice(
		g.Keyword("visible"), g.Keyword("hidden"), g.Keyword("clip"), g.Keyword("scroll"),
		r.auto, g.WriteAs(g.Keyword("overlay"), "auto"),
	)

	r.spacingTrim = g.Keywords("space-all", "space-first", "trim-start", "trim-both", "trim-all")
	r.touchPan = g.AnyOf(g.Keywords("pan-x", "pan-left", "pan-right"), g.Keywords("pan-y", "pan-up", "pan-down"), g.Keyword("pinch-zoom"))
	r.textEdge = g.Choice(
		g.Sequence(g.Keywords("text", "cap", "ex"), g.Omit(g.Keyword("text"))),
		g.Sequence(g.Omit(g.Keyword("text")), g.Keyword("alphabetic")),
		g.Sequence(g.Keyword("ideographic"), g.Omit(g.Keyword("ideographic"))),
		g.Sequence(g.Keyword("ideographic-ink"), g.Omit(g.Keyword("ideographic-ink"))),
		g.Sequence(
			g.Keywords("text", "cap", "ex", "ideographic", "ideographic-ink"),
			g.Optional(g.Keywords("text", "alphabetic", "ideographic", "ideographic-ink")),
		),
		g.Keyword("alphabetic"),
	)
	r.blend = g.Keywords(
		"normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn",
		"hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity",
	)
}

func (r *grammarRules) listRules() {
	counterMarker := g.Choice(
		g.Function("symbols", g.Optional(g.Omit(g.Keyword("symbolic"))), g.OneOrMore(r.quotedString)),
		g.Function("symbols", g.Keywords("cyclic", "fixed"), g.OneOrMore(r.quotedString)),
		g.Function("symbols", g.Keywords("numeric", "alphabetic"), g.Repeated(r.quotedString, 2, 99)),
		r.counterStyle,
	)

	marker := g.Choice(counterMarker, r.quotedString)

	r.listType = g.Choice(r.none, marker)
	r.symbol = g.Choice(r.quotedString, r.customIdent, r.image)
	r.counter = g.Choice(
		g.Function("counter", r.customIdent, g.Optional(g.Omit(g.Sequence(r.comma, g.Keyword("decimal"))))),
		g.Function("counter", r.customIdent, r.comma, counterMarker),
		g.Function(
			"counters", r.customIdent, r.comma, r.quotedString,
			g.Optional(g.Omit(g.Sequence(r.comma, g.Keyword("decimal")))),
		),
		g.Function("counters", r.customIdent, r.comma, r.quotedString, r.comma, counterMarker),
	)
	r.contentItem = g.Choice(
		r.quotedString, r.counter, r.image, g.Keyword("open-quote"), g.Keyword("close-quote"),
		g.Keyword("no-open-quote"), g.Keyword("no-close-quote"),
	)
}
