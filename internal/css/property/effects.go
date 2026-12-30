package property

import g "github.com/elsebrowser/else/internal/css/grammar"

func (r *grammarRules) shadowRules() {
	r.border = g.AnyOf(r.lineWidth, r.lineStyle, r.color)
	r.shadow = g.AllOf(
		g.Optional(r.color),
		g.Sequence(g.Repeated(r.length, 2, 2), g.Optional(g.Sequence(r.nonnegativeLength, g.Optional(r.length)))),
		g.Optional(g.Keyword("inset")),
	)
	r.textShadow = g.AllOf(g.Optional(r.color), g.Sequence(g.Repeated(r.length, 2, 2), g.Optional(r.nonnegativeLength)))
	r.alpha = r.numberPercentage
}

func (r *grammarRules) imageRules() {
	radialShape := g.Choice(
		g.AllOf(g.Omit(g.Keyword("circle")), r.nonnegativeLength), r.nonnegativeLength,
		g.AnyOf(g.Omit(g.Keyword("ellipse")), g.Repeated(r.size, 2, 2)),
		g.AnyOf(
			g.Choice(g.Keyword("circle"), g.Omit(g.Keyword("ellipse"))),
			g.Choice(
				g.Keyword("closest-side"), g.Keyword("closest-corner"), g.Keyword("farthest-side"),
				g.Omit(g.Keyword("farthest-corner")),
			),
		),
	)

	r.sideX = g.Keywords("left", "right")
	r.sideY = g.Keywords("top", "bottom")
	r.position = g.Choice(
		g.Sequence(
			r.horizontalPosition,
			g.Choice(g.Keyword("top"), r.center, g.Keyword("bottom"), r.lengthPercentage, g.Literal("center")),
		),
		g.AllOf(g.Keywords("left", "center", "right"), g.Keywords("top", "center", "bottom")),
		g.Sequence(g.Literal("center"), r.sideY),
		g.AllOf(g.Sequence(r.sideX, r.lengthPercentage), g.Sequence(r.sideY, r.lengthPercentage)),
	)
	r.atPosition = g.Sequence(g.Keyword("at"), r.position)
	r.interpolation = g.Sequence(
		g.Keyword("in"),
		g.Choice(
			g.Keyword("srgb"), g.Keyword("srgb-linear"), g.Keyword("display-p3"), g.Keyword("display-p3-linear"),
			g.Keyword("a98-rgb"), g.Keyword("prophoto-rgb"), g.Keyword("rec2020"), g.Keyword("lab"),
			g.Keyword("oklab"), g.WriteAs(g.Keyword("xyz"), "xyz-d65"), g.Keyword("xyz-d50"),
			g.Keyword("xyz-d65"),
			g.Sequence(
				g.Keywords("hsl", "hwb", "lch", "oklch"),
				g.Optional(
					g.Choice(
						g.Omit(g.Sequence(g.Keyword("shorter"), g.Keyword("hue"))),
						g.Sequence(g.Keywords("longer", "increasing", "decreasing"), g.Keyword("hue")),
					),
				),
			),
		),
	)
	stops := g.Sequence(
		g.AllOf(r.color, g.Optional(g.Repeated(r.lengthPercentage, 1, 2))),
		g.ZeroOrMore(
			g.Sequence(
				r.comma,
				g.Optional(g.Sequence(r.lengthPercentage, r.comma)),
				g.AllOf(r.color, g.Optional(g.Repeated(r.lengthPercentage, 1, 2))),
			),
		),
	)
	linear := g.Sequence(
		g.Optional(
			g.Sequence(
				g.AnyOf(
					g.Choice(
						r.angleZero,
						g.Omit(g.Sequence(g.Keyword("to"), g.Keyword("bottom"))),
						g.Sequence(g.Keyword("to"), g.AnyOf(r.sideX, r.sideY)),
					),
					r.interpolation,
				),
				r.comma,
			),
		),
		stops,
	)
	gradientPlace := g.Choice(g.Omit(g.Sequence(g.Keyword("at"), r.center, g.Optional(r.center))), r.atPosition)
	radial := g.Sequence(
		g.Optional(
			g.Sequence(
				g.AnyOf(g.Choice(g.Sequence(radialShape, g.Optional(gradientPlace)), gradientPlace), r.interpolation),
				r.comma,
			),
		),
		stops,
	)
	angularStops := g.Sequence(
		g.AllOf(r.color, g.Optional(g.Repeated(g.Choice(r.angleZero, r.anglePercentage), 1, 2))),
		g.ZeroOrMore(
			g.Sequence(
				r.comma,
				g.Optional(g.Sequence(r.anglePercentage, r.comma)),
				g.AllOf(r.color, g.Optional(g.Repeated(g.Choice(r.angleZero, r.anglePercentage), 1, 2))),
			),
		),
	)
	conic := g.Sequence(
		g.Optional(
			g.Sequence(
				g.AnyOf(
					g.AnyOf(
						g.Omit(g.Sequence(g.Keyword("from"), r.zeroAngle)), g.Sequence(g.Keyword("from"), r.angleZero),
						gradientPlace,
					),
					r.interpolation,
				),
				r.comma,
			),
		),
		angularStops,
	)
	gradient := g.Choice(
		g.Function("linear-gradient", linear),
		g.Function("repeating-linear-gradient", linear), g.Function("radial-gradient", radial),
		g.Function("repeating-radial-gradient", radial), g.Function("conic-gradient", conic),
		g.Function("repeating-conic-gradient", conic),
	)
	amount := g.Choice(r.nonnegativeNumber, r.nonnegativePercentage)
	r.filter = g.Choice(
		g.Function("blur", g.Optional(r.nonnegativeLength)), g.Function("brightness", g.Optional(amount)),
		g.Function("contrast", g.Optional(amount)), g.Function("grayscale", g.Optional(r.share)),
		g.Function("invert", g.Optional(r.share)), g.Function("opacity", g.Optional(r.share)),
		g.Function("saturate", g.Optional(amount)), g.Function("sepia", g.Optional(r.share)),
		g.Function("hue-rotate", g.Optional(r.angleZero)), g.Function("drop-shadow", r.textShadow),
		r.url,
	)
	*r.image = *g.Choice(
		r.url, gradient, g.Function("image", g.Choice(r.color, r.url)),
		g.Function("filter", r.image, r.comma, g.OneOrMore(r.filter)),
		g.Function("light-dark", r.bgImage, r.comma, r.bgImage),
		g.Function("cross-fade", g.CommaList(g.AllOf(g.Choice(r.image, r.color), g.Optional(r.boundedPercent)))),
		r.otherImage,
	)
	*r.bgImage = *g.Choice(r.none, r.image)
}

func (r *grammarRules) shapeRules() {
	radii := g.ShortList(r.size, 4)
	r.radius = g.Sequence(radii, g.Optional(g.Sequence(r.slash, radii)))
	roundCorners := g.Optional(g.Sequence(g.Keyword("round"), r.radius))
	r.insetShape = g.Function("inset", g.ShortList(r.lengthPercentage, 4), roundCorners)
	r.rectShape = g.Function("rect", g.Repeated(g.Choice(r.auto, r.lengthPercentage), 4, 4), roundCorners)
	r.xywhShape = g.Function("xywh", g.Repeated(r.lengthPercentage, 2, 2), g.Repeated(r.size, 2, 2), roundCorners)
	shapeReach := g.Keywords("closest-side", "farthest-side", "closest-corner", "farthest-corner")
	r.basicShape = g.Choice(
		r.insetShape, r.rectShape, r.xywhShape,
		g.Function("circle", g.Optional(g.Choice(r.size, shapeReach)), g.Optional(r.atPosition)),
		g.Function(
			"ellipse",
			g.Optional(
				g.Choice(
					g.Omit(g.Sequence(g.Keyword("closest-side"), g.Keyword("closest-side"))),
					g.Repeated(g.Choice(r.size, shapeReach), 2, 2),
				),
			),
			g.Optional(r.atPosition),
		),
		g.Function(
			"polygon",
			g.Optional(
				g.Sequence(
					g.Choice(
						g.Sequence(
							g.Choice(g.Omit(g.Keyword("nonzero")), g.Keyword("evenodd")),
							g.Optional(g.Sequence(g.Keyword("round"), r.nonnegativeLength)),
						),
						g.Sequence(g.Keyword("round"), r.nonnegativeLength),
					),
					r.comma,
				),
			),
			g.CommaList(g.Repeated(r.lengthPercentage, 2, 2)),
		),
		g.Function(
			"path",
			g.Optional(g.Sequence(g.Choice(g.Omit(g.Keyword("nonzero")), g.Keyword("evenodd")), r.comma)),
			r.quotedString,
		),
		g.Function("shape", r.commands),
	)
	r.motionPath = g.Choice(
		r.none,
		g.AnyOf(
			g.Choice(
				r.url, r.basicShape,
				g.Function(
					"ray",
					g.AllOf(
						r.angle,
						g.Optional(g.Keywords("closest-side", "closest-corner", "farthest-side", "farthest-corner", "sides")),
						g.Optional(g.Keyword("contain")), g.Optional(r.atPosition),
					),
				),
			),
			g.Keywords("content-box", "padding-box", "border-box", "fill-box", "stroke-box", "view-box"),
		),
	)
	r.motionPosition = g.Choice(r.auto, r.normal, r.position)
	r.motionRotation = g.AnyOf(g.Keywords("auto", "reverse"), r.angle)
	r.motionTrack = g.Sequence(r.motionPath, g.Optional(g.AnyOf(r.lengthPercentage, r.motionRotation)))
}

func (r *grammarRules) transformRules() {
	r.transformFunction = g.Choice(
		g.Function("matrix", r.number, g.Repeated(g.Sequence(r.comma, r.number), 5, 5)),
		g.Function("matrix3d", r.number, g.Repeated(g.Sequence(r.comma, r.number), 15, 15)),
		g.Function("perspective", g.Choice(r.none, r.nonnegativeLength)),
		g.Function("translate", r.lengthPercentage, g.Optional(g.Sequence(r.comma, r.lengthPercentage))),
		g.Function("translatex", r.lengthPercentage), g.Function("translatey", r.lengthPercentage),
		g.Function("translatez", r.length),
		g.Function("translate3d", r.lengthPercentage, r.comma, r.lengthPercentage, r.comma, r.length),
		g.Function("scale", r.alpha, g.Optional(g.Sequence(r.comma, r.alpha))), g.Function("scalex", r.alpha),
		g.Function("scaley", r.alpha), g.Function("scalez", r.alpha),
		g.Function("scale3d", r.alpha, r.comma, r.alpha, r.comma, r.alpha), g.Function("rotate", r.angleZero),
		g.Function("rotatex", r.angleZero), g.Function("rotatey", r.angleZero),
		g.Function("rotatez", r.angleZero),
		g.Function("rotate3d", r.number, r.comma, r.number, r.comma, r.number, r.comma, r.angleZero),
		g.Function("skew", r.angleZero, g.Optional(g.Sequence(r.comma, r.angleZero))),
		g.Function("skewx", r.angleZero), g.Function("skewy", r.angleZero),
	)
}

func (r *grammarRules) timelineRules() {
	r.timelineAxis = g.Keywords("block", "inline", "x", "y")
	r.timelineInset = g.ShortList(g.Choice(r.auto, r.lengthPercentage), 2)
	axis := g.Choice(g.Omit(g.Keyword("block")), g.Keyword("inline"), g.Keyword("x"), g.Keyword("y"))
	source := g.Choice(g.Omit(g.Keyword("nearest")), g.Keyword("root"), g.Keyword("self"))
	insets := g.Sequence(r.auto, g.Optional(r.auto))
	r.animationTimeline = g.CommaList(g.Choice(
		r.auto, r.none, r.dashedIdent,
		g.WriteAs(g.Function("scroll", g.AnyOf(g.Keyword("nearest"), g.Keyword("block"))), "scroll()"),
		g.Function("scroll", g.Optional(g.AnyOf(source, axis))),
		g.WriteAs(g.Function("view", g.AnyOf(g.Keyword("block"), insets)), "view()"),
		g.Function("view", g.Optional(g.AnyOf(axis, g.Choice(g.Omit(insets), r.timelineInset)))),
	))
	r.rangeBoundary = g.Choice(
		r.normal, r.lengthPercentage,
		g.Sequence(
			g.Keywords("cover", "contain", "entry", "exit", "entry-crossing", "exit-crossing", "scroll"),
			g.Optional(r.lengthPercentage),
		),
	)
}

func (r *grammarRules) timingRules() {
	r.easing = g.Choice(
		g.Keyword("linear"), g.Keyword("ease"), g.Keyword("ease-in"), g.Keyword("ease-out"),
		g.Keyword("ease-in-out"),
		g.WriteAs(g.Keyword("step-start"), "steps(1, start)"), g.WriteAs(g.Keyword("step-end"), "steps(1)"),
		g.Function("cubic-bezier", r.unitNumber, r.comma, r.number, r.comma, r.unitNumber, r.comma, r.number),
		g.Function("steps", r.multipleSteps, r.comma, g.Keyword("jump-none")),
		g.Function(
			"steps", r.stepCount,
			g.Optional(
				g.Choice(
					g.Sequence(r.comma, g.Keywords("jump-start", "jump-both", "start")),
					g.Omit(g.Sequence(r.comma, g.Keywords("end", "jump-end"))),
				),
			),
		),
		r.linearEasing,
	)
	r.animationName = g.Choice(r.none, r.keyframes)
	r.animationDuration = g.Choice(r.auto, r.nonnegativeTime)
	r.animationCount = g.Choice(g.Keyword("infinite"), r.nonnegativeNumber)
	r.animationDirection = g.Keywords("normal", "reverse", "alternate", "alternate-reverse")
	r.animationFill = g.Keywords("none", "forwards", "backwards", "both")
	r.animationState = g.Keywords("running", "paused")
	r.animation = g.CommaList(g.Choice(r.none, g.AnyOf(
		r.animationDuration, g.Choice(g.Keyword("ease"), r.easing), r.time,
		r.animationCount, r.animationDirection, r.animationFill, r.animationState, r.animationName,
	)))
}
