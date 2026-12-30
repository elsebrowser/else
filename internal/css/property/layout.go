package property

import g "github.com/elsebrowser/else/internal/css/grammar"

func displayPair(outside, inside, text string) *g.Rule {
	return g.WriteAs(g.AllOf(g.Keyword(outside), g.Keyword(inside)), text)
}

func (r *grammarRules) displayRule() *g.Rule {
	return g.Choice(
		r.none, g.Keyword("contents"), displayPair("block", "flow", "block"),
		displayPair("inline", "flow", "inline"),
		displayPair("block", "flow-root", "flow-root"),
		displayPair("inline", "flow-root", "inline-block"), displayPair("block", "flex", "flex"),
		displayPair("inline", "flex", "inline-flex"), displayPair("block", "grid", "grid"),
		displayPair("inline", "grid", "inline-grid"),
		displayPair("block", "grid-lanes", "grid-lanes"),
		displayPair("inline", "grid-lanes", "inline grid-lanes"), displayPair("block", "table", "table"),
		displayPair("inline", "table", "inline-table"),
		g.WriteAs(g.AllOf(g.Optional(g.Keyword("block")), g.Optional(g.Keyword("flow")), g.Keyword("list-item")), "list-item"),
		g.WriteAs(
			g.AllOf(g.Optional(g.Keyword("block")), g.Keyword("flow-root"), g.Keyword("list-item")),
			"flow-root list-item",
		),
		g.WriteAs(g.AllOf(g.Keyword("inline"), g.Optional(g.Keyword("flow")), g.Keyword("list-item")), "inline list-item"),
		g.WriteAs(g.AllOf(g.Keyword("inline"), g.Keyword("flow-root"), g.Keyword("list-item")), "inline flow-root list-item"),
		displayPair("inline", "ruby", "ruby"), displayPair("block", "ruby", "block ruby"),
		displayPair("run-in", "flow", "run-in"),
		displayPair("run-in", "flow-root", "run-in flow-root"),
		displayPair("run-in", "flex", "run-in flex"),
		displayPair("run-in", "grid", "run-in grid"),
		displayPair("run-in", "table", "run-in table"),
		displayPair("run-in", "ruby", "run-in ruby"),
		g.WriteAs(g.AllOf(g.Keyword("run-in"), g.Optional(g.Keyword("flow")), g.Keyword("list-item")), "run-in list-item"),
		g.WriteAs(g.AllOf(g.Keyword("run-in"), g.Keyword("flow-root"), g.Keyword("list-item")), "run-in flow-root list-item"),
		g.Keyword("run-in"), displayPair("block", "math", "block math"),
		displayPair("inline", "math", "math"), g.WriteAs(g.Keyword("flow"), "block"),
		g.Keyword("block"), g.Keyword("inline"), g.Keyword("flow-root"), g.Keyword("inline-block"),
		g.Keyword("flex"), g.Keyword("inline-flex"), g.Keyword("grid"), g.Keyword("inline-grid"),
		g.Keyword("grid-lanes"), g.Keyword("inline-grid-lanes"), g.Keyword("table"),
		g.Keyword("inline-table"), g.Keyword("table-row-group"), g.Keyword("table-header-group"),
		g.Keyword("table-footer-group"), g.Keyword("table-row"), g.Keyword("table-cell"),
		g.Keyword("table-column-group"), g.Keyword("table-column"), g.Keyword("table-caption"),
		g.Keyword("ruby"), g.Keyword("ruby-base"), g.Keyword("ruby-text"), g.Keyword("ruby-base-container"),
		g.Keyword("ruby-text-container"), g.Keyword("math"), g.Keyword("-webkit-box"),
		g.Keyword("-webkit-inline-box"), g.WriteAs(g.Keyword("-webkit-flex"), "flex"),
		g.WriteAs(g.Keyword("-webkit-inline-flex"), "inline-flex"),
	)
}

func (r *grammarRules) sizingRules() {
	keywordSize := g.Choice(
		g.Keyword("min-content"), g.Keyword("max-content"), g.Keyword("fit-content"),
		g.Keyword("stretch"), g.Keyword("-webkit-fill-available"), g.Keyword("-moz-available"),
		g.Keyword("-webkit-fit-content"), g.Keyword("-webkit-min-content"), g.Keyword("-webkit-max-content"),
		g.Keyword("-moz-fit-content"), g.Keyword("-moz-min-content"), g.Keyword("-moz-max-content"),
		g.Keyword("intrinsic"), g.Keyword("min-intrinsic"), g.Function("fit-content", r.size),
		g.Function("stretch", r.size), r.calcSize,
	)
	r.basis = g.Choice(g.Keyword("content"), r.auto, keywordSize)
	r.sizing = g.Choice(r.size, keywordSize)
	r.widthValue = g.Choice(r.auto, r.sizing)
	r.fitBox = g.Choice(r.widthValue, r.anchorSize)
	r.maxBox = g.Choice(r.none, r.sizing, r.anchorSize)
	r.marginValue = g.Choice(r.auto, r.lengthPercentage, r.anchorSize)
	r.insetValue = g.Choice(r.marginValue, r.anchorMath, r.anchorFunction)
}

func (r *grammarRules) anchorRules() {
	r.anchorSize = g.Choice(r.anchorSizeMath, r.anchorSizeFunction)
	*r.anchorSizeFunction = *g.Function(
		"anchor-size",
		g.Optional(
			g.Choice(
				g.Sequence(
					g.AnyOf(r.dashedIdent, g.Keywords("width", "height", "block", "inline", "self-block", "self-inline")),
					g.Optional(g.Sequence(r.comma, g.Choice(r.lengthPercentage, r.anchorSize))),
				),
				r.lengthPercentage, r.anchorSize,
			),
		),
	)
	*r.anchorFunction = *g.Function(
		"anchor",
		g.AllOf(
			g.Optional(r.dashedIdent),
			g.Choice(
				g.Keyword("inside"), g.Keyword("outside"), g.Keyword("top"), g.Keyword("right"),
				g.Keyword("bottom"), g.Keyword("left"), g.Keyword("start"), g.Keyword("end"),
				g.Keyword("self-start"), g.Keyword("self-end"), r.center, r.percentage,
			),
		),
		g.Optional(g.Sequence(r.comma, g.Choice(r.lengthPercentage, r.anchorFunction, r.anchorMath, r.anchorSize))),
	)
}

func (r *grammarRules) alignmentRules() {
	r.wrapping = g.Choice(
		g.Keyword("wrap"), g.Keyword("wrap-reverse"),
		g.AllOf(g.Choice(g.Omit(g.Keyword("wrap")), g.Keyword("wrap-reverse")), g.Keyword("balance")),
		g.Keyword("balance"),
	)
	r.baseline = g.Choice(
		g.Sequence(g.Optional(g.Omit(g.Keyword("first"))), g.Keyword("baseline")),
		g.Sequence(g.Keyword("last"), g.Keyword("baseline")),
	)
	contentSpread := g.Keywords("space-between", "space-around", "space-evenly", "stretch")
	contentPlace := g.Sequence(r.safe, g.Keywords("flow-start", "flow-end", "center", "start", "end", "flex-start", "flex-end"))
	selfPlace := g.Sequence(
		r.safe,
		g.Keywords("flow-start", "flow-end", "center", "start", "end", "self-start", "self-end", "flex-start", "flex-end"),
	)
	r.alignContent = g.Choice(r.normal, r.baseline, contentSpread, contentPlace)
	r.justifyContent = g.Choice(r.normal, contentSpread, contentPlace, r.alignedSide)
	r.alignSelf = g.Choice(
		r.auto, g.Sequence(r.safe, r.normal), g.Keyword("stretch"), r.baseline,
		selfPlace, g.Sequence(r.safe, g.Keyword("anchor-center")),
	)
	r.justifySelf = g.Choice(r.alignSelf, r.alignedSide)
	r.alignItems = g.Choice(g.Sequence(r.safe, r.normal), g.Keyword("stretch"), r.baseline, selfPlace)
	r.justifyItems = g.Choice(r.alignItems, r.alignedSide, g.AllOf(g.Keyword("legacy"), g.Keywords("left", "right", "center")), g.Keyword("legacy"))
	r.gap = g.Choice(r.normal, r.size)
	gridInteger := g.Choice(r.positiveInteger, r.negativeInteger)
	r.gridLine = g.Choice(
		r.auto, g.AllOf(gridInteger, g.Optional(r.lineName)), r.lineName,
		g.AllOf(g.Keyword("span"), g.Choice(g.AllOf(g.Omit(g.Keyword("1")), r.lineName), g.AnyOf(r.positiveInteger, r.lineName))),
	)
}

func (r *grammarRules) fixedTrackRules() {
	fixedTrack := g.Choice(
		r.size,
		g.Function(
			"minmax", r.size, r.comma,
			g.Choice(r.auto, g.Keyword("min-content"), g.Keyword("max-content"), r.size, r.nonnegativeFlex),
		),
		g.Function("minmax", g.Keywords("auto", "min-content", "max-content"), r.comma, r.size),
	)
	repeatedTracks := g.Sequence(
		g.OneOrMore(
			g.Sequence(
				r.lineBoundary,
				g.Choice(
					fixedTrack, r.auto, g.Keyword("min-content"), g.Keyword("max-content"),
					g.Function("fit-content", r.size),
					g.Function(
						"minmax",
						g.Keywords("auto", "min-content", "max-content"), r.comma,
						g.Keywords("auto", "min-content", "max-content"),
					),
				),
			),
		),
		r.lineBoundary,
	)
	fixedTracks := g.Sequence(g.OneOrMore(g.Sequence(r.lineBoundary, fixedTrack)), r.lineBoundary)
	fixedList := g.ZeroOrMore(g.Sequence(r.lineBoundary, g.Choice(fixedTrack, g.Function("repeat", r.positiveInteger, r.comma, fixedTracks))))
	r.autoTrackList = g.Sequence(
		fixedList, r.lineBoundary,
		g.Function("repeat", g.Keywords("auto-fill", "auto-fit"), r.comma, repeatedTracks),
		fixedList, r.lineBoundary,
	)
}

func (r *grammarRules) trackRules() {
	r.trackBreadth = g.Choice(
		r.auto, g.Keyword("min-content"), g.Keyword("max-content"), r.size, r.nonnegativeFlex,
		g.Function(
			"minmax",
			g.Choice(r.auto, g.Keyword("min-content"), g.Keyword("max-content"), r.size),
			r.comma,
			g.Choice(r.auto, g.Keyword("min-content"), g.Keyword("max-content"), r.size, r.nonnegativeFlex),
		),
		g.Function("fit-content", r.size),
	)
	tracks := g.Sequence(g.OneOrMore(g.Sequence(r.lineBoundary, r.trackBreadth)), r.lineBoundary)
	trackList := g.Sequence(
		g.OneOrMore(g.Sequence(r.lineBoundary, g.Choice(r.trackBreadth, g.Function("repeat", r.positiveInteger, r.comma, tracks)))),
		r.lineBoundary,
	)
	r.templateTracks = g.Choice(r.none, trackList, r.autoTrackList, g.Sequence(g.Keyword("subgrid"), g.Optional(r.subgridNames)))
	r.gridTemplate = g.Choice(
		r.none,
		g.Sequence(
			g.OneOrMore(g.Sequence(r.lineBoundary, r.quotedString, g.Optional(r.trackBreadth), r.lineBoundary)),
			g.Optional(g.Sequence(r.slash, g.OneOrMore(g.Sequence(r.lineBoundary, r.trackBreadth)), r.lineBoundary)),
		),
		g.Sequence(r.templateTracks, r.slash, r.templateTracks),
	)
	r.autoFlow = g.Choice(
		g.Sequence(g.Keyword("auto-flow"), g.Keyword("dense")),
		g.Sequence(g.Keyword("dense"), g.Keyword("auto-flow")), g.Keyword("auto-flow"),
	)
}

// A column rule list can contain one auto repeat, surrounded by any
// number of individual values or repeats with explicit counts.
func (r *grammarRules) columnRules(part *g.Rule) *g.Rule {
	list := g.CommaList(part)
	item := g.Choice(part, g.Function("repeat", r.positiveInteger, r.comma, list))
	return g.Sequence(
		g.ZeroOrMore(g.Sequence(item, r.comma)),
		g.Choice(item, g.Function("repeat", r.auto, r.comma, list)),
		g.ZeroOrMore(g.Sequence(r.comma, item)),
	)
}

func (r *grammarRules) borderRules() {
	r.edge = g.Choice(r.auto, r.length)
	r.columns = g.AnyOf(g.Choice(g.Omit(r.auto), r.nonnegativeLength), g.Choice(g.Omit(r.auto), r.positiveInteger))
	r.lineWidth = g.Choice(g.Keyword("thin"), g.Keyword("medium"), g.Keyword("thick"), g.Keyword("hairline"), r.nonnegativeLength)
	r.lineStyle = g.Keywords("none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset")
	columnPart := g.AnyOf(
		g.Choice(g.Omit(g.Keyword("medium")), r.lineWidth), g.Choice(g.Omit(r.none), r.lineStyle),
		g.Choice(g.Omit(g.Keyword("currentcolor")), r.color),
	)
	r.columnRule = r.columnRules(columnPart)
}
