package property

import (
	"math"
	"strings"

	g "github.com/elsebrowser/else/internal/css/grammar"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// New builds the property and descriptor tables from the same grammar rules.
// Properties with identical definitions share a row and expand to individual names.
func New(readers Readers) (map[string]Definition, map[string]*g.Rule) {
	integer := cssvalue.Numeric{Integer: true, Kinds: []int{cssvalue.KindNumber}}
	resolution := cssvalue.Numeric{Kinds: []int{cssvalue.KindResolution}, Positive: true}
	positiveRatio := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber, cssvalue.KindPercent}, Positive: true}
	ratio := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber, cssvalue.KindPercent}}
	number := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber}}
	positiveNumber := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber}, Positive: true}
	positivePercent := cssvalue.Numeric{Kinds: []int{cssvalue.KindPercent}, Positive: true}
	rotation := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber, cssvalue.KindAngle}}
	angle := cssvalue.Numeric{Kinds: []int{cssvalue.KindAngle}}
	time := cssvalue.Numeric{Kinds: []int{cssvalue.KindTime}}
	positiveTime := cssvalue.Numeric{Kinds: []int{cssvalue.KindTime}, Positive: true}
	positiveNumberOrSize := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber, cssvalue.KindLength, cssvalue.KindPercent}, Positive: true}
	positiveNumberOrLength := cssvalue.Numeric{Kinds: []int{cssvalue.KindNumber, cssvalue.KindLength}, Positive: true}
	lengthPercent := cssvalue.Numeric{Kinds: []int{cssvalue.KindLength, cssvalue.KindPercent}}
	length := cssvalue.Numeric{Kinds: []int{cssvalue.KindLength}}
	positiveLength := cssvalue.Numeric{Kinds: []int{cssvalue.KindLength}, Positive: true}
	size := cssvalue.Numeric{Kinds: []int{cssvalue.KindLength, cssvalue.KindPercent}, Positive: true}
	grid := cssvalue.Numeric{Integer: true}
	positiveGrid := cssvalue.Numeric{Integer: true, Positive: true}
	nonnegative := cssvalue.Numeric{Positive: true}

	r := newGrammarRules(readers)
	layers := r.layers()

	groups := map[string]Definition{
		// Display and containment.
		"all":                {Unlisted: true},
		"display":            {Rule: r.displayRule()},
		"display-visibility": {Rule: g.Keywords("normal", "none"), Initial: "normal"},
		"content-visibility": {Rule: g.Keywords("visible", "auto", "hidden"), Initial: "visible"},
		"visibility":         {Rule: g.Keywords("visible", "hidden", "collapse"), Initial: "visible", Inherited: true},
		"overlay":            {Rule: g.Keywords("none", "auto")},

		"contain": {Rule: g.Choice(
			r.none, g.Keyword("strict"), g.Keyword("content"),
			g.AnyOf(g.Keywords("size", "inline-size"), g.Keyword("layout"), g.Keyword("style"), g.Keyword("paint")),
		), Initial: "none", Computed: ComputeContain},
		"contain-intrinsic-width contain-intrinsic-height": {
			Rule:          r.intrinsicSize,
			Initial:       "none",
			Computed:      ComputeIntrinsic,
			Numbers:       positiveLength,
			Interpolation: InterpolateNonnegative,
		},
		"contain-intrinsic-inline-size contain-intrinsic-block-size": {Rule: r.intrinsicSize, Unlisted: true, Interpolation: InterpolateNonnegative},
		"contain-intrinsic-size": {Rule: g.ShortList(r.intrinsicSize, 2), Numbers: positiveLength, Interpolation: InterpolateNonnegative},
		"container-name":         {Rule: g.Choice(r.none, g.OneOrMore(r.containerIdent))},
		"container-type":         {Rule: g.Choice(r.normal, g.AnyOf(g.Keywords("size", "inline-size"), g.Keyword("scroll-state"), g.Keyword("anchored")))},
		"container": {Rule: g.Sequence(
			g.Choice(r.none, g.OneOrMore(r.containerIdent)),
			g.Optional(
				g.Choice(
					g.Omit(g.Sequence(r.slash, r.normal)),
					g.Sequence(r.slash, g.AnyOf(g.Keywords("size", "inline-size"), g.Keyword("scroll-state"), g.Keyword("anchored"))),
				),
			),
		)},

		// Sizing.
		"width height min-width min-height":                     {Rule: r.fitBox, Numbers: size, Independent: true},
		"inline-size block-size min-inline-size min-block-size": {Rule: r.fitBox},
		"max-width max-height":                                  {Rule: r.maxBox, Numbers: size, Independent: true},
		"max-inline-size max-block-size":                        {Rule: r.maxBox},
		"size min-size":                                         {Rule: g.ShortList(r.widthValue, 2)},
		"max-size":                                              {Rule: g.ShortList(g.Choice(r.none, r.sizing), 2)},
		"aspect-ratio": {Rule: g.AnyOf(
			r.auto,
			g.Sequence(
				r.nonnegativeNumber,
				g.Choice(g.Sequence(r.slash, r.nonnegativeNumber), g.Sequence(g.Literal("/"), g.Literal("1"))),
			),
		), Initial: "auto", Numbers: positiveNumber},
		"box-sizing":      {Rule: g.Keywords("content-box", "border-box")},
		"block-step-size": {Rule: g.Choice(r.none, r.nonnegativeLength), Initial: "none", Computed: ComputeBlockStep},
		"zoom":            {Rule: g.Choice(r.normal, r.nonnegativeNumber, r.nonnegativePercentage), Numbers: positiveRatio, SVGInitial: "1"},

		// Margins and padding.
		"margin": {Rule: g.ShortList(r.marginValue, 4), Numbers: lengthPercent, Independent: true},
		"margin-top margin-right margin-bottom margin-left margin-block-start margin-block-end margin-inline-start margin-inline-end": {
			Rule:        r.marginValue,
			Numbers:     lengthPercent,
			Independent: true,
		},
		"margin-block margin-inline": {Rule: g.ShortList(r.marginValue, 2), Numbers: lengthPercent, Independent: true},

		"padding": {Rule: g.ShortList(r.size, 4), Numbers: size, Independent: true},
		"padding-top padding-right padding-bottom padding-left padding-block-start padding-block-end padding-inline-start padding-inline-end": {
			Rule:        r.size,
			Numbers:     size,
			Independent: true,
		},
		"padding-block padding-inline": {Rule: g.ShortList(r.size, 2), Numbers: size, Independent: true},

		// Positioning and floats.
		"position": {Rule: g.Choice(
			g.Keyword("static"), g.Keyword("relative"), g.Keyword("absolute"), g.Keyword("sticky"),
			g.WriteAs(g.Keyword("-webkit-sticky"), "sticky"), g.Keyword("fixed"),
		)},
		"inset": {Rule: g.ShortList(r.insetValue, 4), Numbers: lengthPercent, Independent: true},
		"top right bottom left inset-block-start inset-block-end inset-inline-start inset-inline-end": {
			Rule:        r.insetValue,
			Numbers:     lengthPercent,
			Independent: true,
		},
		"inset-block inset-inline": {Rule: g.ShortList(r.insetValue, 2), Numbers: lengthPercent, Independent: true},
		"z-index":                  {Rule: g.Choice(r.auto, r.integer), Numbers: integer, Independent: true, Interpolation: InterpolateInteger},

		"float": {Rule: g.Keywords("left", "right", "none", "inline-start", "inline-end"), Initial: "none", Computed: ComputeFloat},
		"clear": {Rule: g.Keywords("none", "left", "right", "both", "inline-start", "inline-end"), Initial: "none"},
		"shape-outside": {Rule: g.Choice(
			r.none, r.image,
			g.AnyOf(r.basicShape, g.Keywords("margin-box", "border-box", "padding-box", "content-box", "half-border-box")),
		), Initial: "none", Specified: readers.Outside, Computed: ComputeOutside, Independent: true},
		"shape-margin":          {Rule: r.size, Initial: "0px", Numbers: size, Independent: true},
		"shape-image-threshold": {Rule: r.alpha, Initial: "0", Computed: ComputeShapeThreshold, Numbers: ratio, Independent: true},

		// Anchor positioning.
		"anchor-name":            {Rule: g.Choice(r.none, g.CommaList(r.dashedIdent)), Initial: "none"},
		"position-anchor":        {Rule: g.Choice(r.normal, r.none, r.auto, g.Keyword("match-parent"), r.dashedIdent), Initial: "normal"},
		"anchor-scope":           {Rule: r.scope, Initial: "none"},
		"position-area":          {Rule: g.Repeated(r.customIdent, 1, 2), Initial: "none", Computed: ComputeArea, Specified: readers.PositionArea},
		"position-try-order":     {Rule: g.Keywords("normal", "most-width", "most-height", "most-block-size", "most-inline-size"), Initial: "normal"},
		"position-try-fallbacks": {Rule: g.CommaList(g.OneOrMore(r.customIdent)), Initial: "none", Specified: readers.PositionFallbacks},
		"position-try":           {Rule: g.CommaList(g.OneOrMore(r.customIdent)), Specified: readers.PositionTry},
		"position-visibility": {Rule: g.Choice(
			g.Keyword("always"),
			g.AnyOf(g.Keyword("anchor-valid"), g.Keywords("anchor-visible", "anchors-visible"), g.Keyword("no-overflow")),
		), Initial: "anchor-visible"},

		// Borders and outlines.
		"border": {Rule: r.border, Numbers: nonnegative, Independent: true},
		"border-top border-right border-bottom border-left border-block border-inline border-block-start border-block-end border-inline-start border-inline-end": {
			Rule:        r.border,
			Independent: true,
		},
		"border-width":                           {Rule: g.ShortList(r.lineWidth, 4), Numbers: positiveLength, Independent: true},
		"border-block-width border-inline-width": {Rule: g.ShortList(r.lineWidth, 2), Numbers: positiveLength, Independent: true},
		"border-top-width border-right-width border-bottom-width border-left-width border-block-start-width border-block-end-width border-inline-start-width border-inline-end-width": {
			Rule:        r.lineWidth,
			First:       "medium",
			Numbers:     positiveLength,
			Independent: true,
		},

		"border-style":                           {Rule: g.ShortList(r.lineStyle, 4), Independent: true},
		"border-block-style border-inline-style": {Rule: g.ShortList(r.lineStyle, 2), Independent: true},
		"border-top-style border-right-style border-bottom-style border-left-style border-block-start-style border-block-end-style border-inline-start-style border-inline-end-style": {
			Rule:        r.lineStyle,
			First:       "none",
			Independent: true,
		},
		"border-color":                           {Rule: g.ShortList(r.color, 4), Independent: true},
		"border-block-color border-inline-color": {Rule: g.ShortList(r.color, 2), Independent: true},
		"border-top-color border-right-color border-bottom-color border-left-color": {Rule: r.color, First: "currentcolor", Independent: true, Ink: true},
		"border-block-start-color border-block-end-color border-inline-start-color border-inline-end-color": {
			Rule:        r.color,
			First:       "currentcolor",
			Independent: true,
		},

		"border-radius": {Rule: r.radius, Numbers: size, Specified: tidyRadius, Independent: true},
		"border-top-left-radius border-top-right-radius border-bottom-right-radius border-bottom-left-radius border-start-start-radius border-start-end-radius border-end-start-radius border-end-end-radius": {
			Rule:        g.ShortList(r.size, 2),
			Numbers:     size,
			Independent: true,
		},

		"border-image":        {Independent: true},
		"border-image-source": {Rule: r.bgImage, Initial: "none", Computed: ComputeImage, Independent: true, Interpolation: InterpolateDiscrete},
		"border-image-outset": {
			Rule:          g.ShortList(r.tabSize, 4),
			Initial:       "0",
			Numbers:       positiveNumberOrLength,
			Independent:   true,
			Interpolation: InterpolateEdges,
		},
		"border-image-repeat": {Rule: g.ShortList(g.Keywords("stretch", "repeat", "round", "space"), 2), Initial: "stretch", Independent: true},
		"border-image-slice": {
			Rule:          g.AllOf(g.ShortList(g.Choice(r.nonnegativeNumber, r.nonnegativePercentage), 4), g.Optional(g.Keyword("fill"))),
			Initial:       "100%",
			Independent:   true,
			Interpolation: InterpolateEdges,
		},
		"border-image-width": {
			Rule:          g.ShortList(g.Choice(r.nonnegativeNumber, r.size, r.auto), 4),
			Initial:       "1",
			Numbers:       positiveNumberOrSize,
			Independent:   true,
			Interpolation: InterpolateEdges,
		},

		"outline":        {Rule: g.AnyOf(r.lineWidth, r.outlineStyle, r.color), Independent: true},
		"outline-style":  {Rule: r.outlineStyle, First: "none", Independent: true},
		"outline-offset": {Rule: g.Choice(r.length, g.Keyword("inset")), Numbers: length, Independent: true},
		"outline-width":  {Rule: r.lineWidth, First: "medium", Numbers: positiveLength, Independent: true, Interpolation: InterpolateNonnegative},
		"outline-color":  {Rule: g.Choice(r.auto, r.color), First: "currentcolor", Independent: true, Ink: true},
		"box-shadow":     {Rule: g.Choice(r.none, g.CommaList(r.shadow)), Initial: "none", Computed: ComputeShadow, Numbers: length, Independent: true},

		// Backgrounds and masks.
		"background": {Unsupported: []string{"local"}, Rule: layers.background, Independent: true},
		"background-image": {
			Rule:          g.CommaList(layers.image),
			Initial:       "none",
			Computed:      ComputeImage,
			Independent:   true,
			Interpolation: InterpolateDiscrete,
		},
		"background-color": {Rule: r.color, First: "transparent", Independent: true, Ink: true},
		"background-position": {
			Rule:          g.CommaList(layers.position),
			First:         "0% 0%",
			Numbers:       lengthPercent,
			Independent:   true,
			Interpolation: InterpolateLayers,
		},
		"background-position-x": {Rule: g.CommaList(
			g.Choice(
				r.center,
				g.Sequence(g.Keywords("left", "right", "x-start", "x-end"), g.Optional(r.lengthPercentage)),
				r.lengthPercentage,
			),
		), First: "0%", Numbers: lengthPercent, Independent: true, Interpolation: InterpolateLayers},
		"background-position-y": {Rule: g.CommaList(
			g.Choice(
				r.center,
				g.Sequence(g.Keywords("top", "bottom", "y-start", "y-end"), g.Optional(r.lengthPercentage)),
				r.lengthPercentage,
			),
		), First: "0%", Numbers: lengthPercent, Independent: true, Interpolation: InterpolateLayers},
		"background-size":       {Rule: g.CommaList(layers.size), First: "auto", Numbers: size, Independent: true, Interpolation: InterpolateLayers},
		"background-attachment": {Unsupported: []string{"local"}, Rule: g.CommaList(layers.attachment), Initial: "scroll", Independent: true},
		"background-origin":     {Rule: g.CommaList(layers.origin), Initial: "padding-box", Independent: true},
		"background-clip":       {Rule: g.CommaList(layers.clip), Initial: "border-box", Independent: true},
		"background-blend-mode": {Rule: g.CommaList(g.Choice(r.blend, g.Keyword("plus-lighter"))), Initial: "normal", Independent: true},

		"mask":       {Rule: layers.mask, Independent: true},
		"mask-image": {Rule: g.CommaList(layers.image), Initial: "none", Computed: ComputeImage, Independent: true},
		"mask-position": {
			Rule:          g.CommaList(layers.maskPosition),
			Initial:       "0% 0%",
			Computed:      ComputeMaskPosition,
			Numbers:       lengthPercent,
			Independent:   true,
			Interpolation: InterpolateLayers,
		},
		"mask-size":                     {Rule: g.CommaList(layers.size), Initial: "auto", Numbers: size, Independent: true, Interpolation: InterpolateLayers},
		"background-repeat mask-repeat": {Rule: g.CommaList(layers.repeat), Initial: "repeat", Independent: true},
		"mask-origin":                   {Rule: g.CommaList(layers.maskOrigin), Initial: "border-box", Independent: true},
		"mask-clip":                     {Rule: g.CommaList(layers.maskClip), Initial: "border-box", Independent: true},
		"mask-mode":                     {Rule: g.CommaList(layers.mode), Initial: "match-source", Independent: true},
		"mask-composite":                {Rule: g.CommaList(layers.composite), Initial: "add", Independent: true},
		"-webkit-mask-composite": {Rule: g.CommaList(
			g.Choice(
				g.WriteAs(g.Keyword("source-over"), "add"), g.WriteAs(g.Keyword("source-out"), "subtract"),
				g.WriteAs(g.Keyword("source-in"), "intersect"), g.WriteAs(g.Keyword("xor"), "exclude"),
				g.Keyword("add"), g.Keyword("subtract"), g.Keyword("intersect"), g.Keyword("exclude"),
			),
		), Unlisted: true},
		"mask-type": {Rule: g.Keywords("luminance", "alpha"), Initial: "luminance", Independent: true},

		// Images and replaced elements.
		"image-resolution":  {Rule: r.nonnegativeResolution, Initial: "1dppx", Inherited: true, Numbers: resolution},
		"image-rendering":   {Rule: g.Keywords("auto", "smooth", "high-quality", "crisp-edges", "pixelated"), Initial: "auto", Inherited: true},
		"image-orientation": {Rule: g.Keywords("none", "from-image"), Initial: "from-image", Inherited: true},
		"object-fit": {Rule: g.Choice(
			g.Keyword("fill"), r.none,
			g.AnyOf(g.Omit(g.Keyword("contain")), g.Keyword("scale-down")),
			g.AllOf(g.Keyword("cover"), g.Keyword("scale-down")), g.Keyword("contain"),
			g.Keyword("cover"),
		)},
		"object-position": {Rule: r.position, Numbers: lengthPercent, Independent: true},
		"object-view-box": {Rule: g.Choice(r.none, r.insetShape, r.rectShape, r.xywhShape), Initial: "none"},

		// Colour and compositing.
		"color":                  {Rule: r.color, Inherited: true},
		"color-scheme":           {Rule: g.Choice(r.normal, r.colorSchemes), Initial: "normal", Inherited: true},
		"forced-color-adjust":    {Rule: g.Keywords("auto", "none", "preserve-parent-color"), Initial: "auto", Inherited: true},
		"print-color-adjust":     {Rule: g.Keywords("economy", "exact"), Initial: "economy", Inherited: true},
		"opacity":                {Rule: r.alpha, Numbers: ratio, Independent: true},
		"mix-blend-mode":         {Rule: g.Choice(r.blend, g.Keyword("plus-lighter")), Initial: "normal"},
		"isolation":              {Rule: g.Keywords("auto", "isolate"), Initial: "auto"},
		"filter backdrop-filter": {Rule: g.Choice(r.none, g.OneOrMore(r.filter)), Initial: "none", Computed: ComputeFilter, Independent: true},
		"clip-path": {Rule: g.Choice(
			r.none, r.url,
			g.AnyOf(
				r.basicShape,
				g.Keywords(
					"border-box", "padding-box", "content-box", "margin-box", "half-border-box", "fill-box",
					"stroke-box", "view-box",
				),
			),
		), Initial: "none", Specified: readers.ClipPath, Computed: ComputeClipPath, Independent: true},
		"clip": {Rule: g.Choice(
			r.auto,
			g.Function("rect", r.edge, r.comma, r.edge, r.comma, r.edge, r.comma, r.edge),
			g.Function("rect", r.edge, r.edge, r.edge, r.edge),
		), Initial: "auto"},
		"will-change": {Rule: g.Choice(r.auto, g.CommaList(r.changing))},

		// Overflow and scrolling.
		"overflow":                       {Rule: g.ShortList(r.overflow, 2)},
		"overflow-x overflow-y":          {Rule: r.overflow, Initial: "visible"},
		"overflow-block overflow-inline": {Rule: r.overflow},
		"overflow-clip-margin": {
			Rule:    g.AnyOf(g.Keywords("content-box", "padding-box", "border-box"), r.nonnegativeLength),
			Initial: "0px",
			Numbers: positiveLength,
		},
		"overscroll-behavior":                         {Rule: g.ShortList(g.Keywords("contain", "none", "auto", "chain"), 2)},
		"overscroll-behavior-x overscroll-behavior-y": {Rule: g.Keywords("contain", "none", "auto", "chain"), Initial: "auto"},
		"scroll-behavior":                             {Rule: g.Keywords("auto", "smooth"), Initial: "auto"},
		"overflow-anchor":                             {Rule: g.Keywords("auto", "none"), Initial: "auto"},

		"scroll-snap-align": {Rule: g.ShortList(g.Keywords("none", "start", "end", "center"), 2), Initial: "none"},
		"scroll-snap-type": {Rule: g.Choice(
			r.none,
			g.Sequence(
				g.Keywords("x", "y", "block", "inline", "both", "pair"),
				g.Optional(g.Choice(g.Keyword("mandatory"), g.Omit(g.Keyword("proximity")))),
			),
		), Initial: "none"},
		"scroll-snap-stop": {Rule: g.Keywords("normal", "always", "before"), Initial: "normal"},
		"scrollbar-gutter": {Rule: g.Choice(r.auto, g.AllOf(g.Keyword("stable"), g.Optional(g.Keyword("both-edges")))), Initial: "auto"},
		"scrollbar-width":  {Rule: g.Keywords("auto", "thin", "none"), Initial: "auto"},
		"scrollbar-color":  {Rule: g.Choice(r.auto, g.Repeated(r.color, 2, 2)), Initial: "auto", Inherited: true, Computed: ComputeColour},

		"scroll-margin": {Rule: g.ShortList(r.length, 4)},
		"scroll-margin-top scroll-margin-right scroll-margin-bottom scroll-margin-left":                         {Rule: r.length, Initial: "0px"},
		"scroll-margin-block-start scroll-margin-block-end scroll-margin-inline-start scroll-margin-inline-end": {Rule: r.length},
		"scroll-margin-block scroll-margin-inline":                                                              {Rule: g.ShortList(r.length, 2)},

		"scroll-padding": {Rule: g.ShortList(g.Choice(r.auto, r.size), 4), Numbers: size},
		"scroll-padding-top scroll-padding-right scroll-padding-bottom scroll-padding-left": {
			Rule:     g.Choice(r.auto, r.size),
			Initial:  "auto",
			Computed: ComputeScrollPadding,
			Numbers:  size,
		},
		"scroll-padding-block-start scroll-padding-block-end scroll-padding-inline-start scroll-padding-inline-end": {
			Rule:    g.Choice(r.auto, r.size),
			Numbers: size,
		},
		"scroll-padding-block scroll-padding-inline": {Rule: g.ShortList(g.Choice(r.auto, r.size), 2), Numbers: size},

		// Controls and interaction.
		"appearance": {Rule: g.Keywords(
			"none", "auto", "base", "base-select", "searchfield", "textarea", "checkbox", "radio", "menulist",
			"listbox", "meter", "progress-bar", "button", "textfield", "menulist-button",
		), Initial: "none"},
		"field-sizing": {Rule: g.Keywords("fixed", "content"), Initial: "fixed"},
		"resize":       {Rule: g.Keywords("none", "both", "horizontal", "vertical", "block", "inline"), Initial: "none"},
		"accent-color": {Rule: g.Choice(r.auto, r.color), Initial: "auto", Inherited: true, Computed: ComputeColour, Ink: true},
		"caret-shape":  {Rule: g.Keywords("auto", "bar", "block", "underscore"), Initial: "auto", Inherited: true},
		"caret-color": {
			Rule:      g.Choice(r.auto, g.Sequence(r.color, g.Optional(g.Choice(r.auto, r.color)))),
			Initial:   "auto",
			Inherited: true,
			Computed:  ComputeCaret,
			Ink:       true,
		},
		"cursor": {Rule: g.Sequence(
			g.ZeroOrMore(g.Sequence(g.Choice(r.url, r.imageSet), g.Optional(g.Sequence(r.number, r.number)), r.comma)),
			g.Choice(
				r.auto, g.Keyword("default"), r.none, g.Keyword("context-menu"), g.Keyword("help"),
				g.Keyword("pointer"), g.Keyword("progress"), g.Keyword("wait"), g.Keyword("cell"),
				g.Keyword("crosshair"), g.Keyword("text"), g.Keyword("vertical-text"), g.Keyword("alias"),
				g.Keyword("copy"), g.Keyword("move"), g.Keyword("no-drop"), g.Keyword("not-allowed"),
				g.Keyword("grab"), g.Keyword("grabbing"), g.Keyword("e-resize"), g.Keyword("n-resize"),
				g.Keyword("ne-resize"), g.Keyword("nw-resize"), g.Keyword("s-resize"), g.Keyword("se-resize"),
				g.Keyword("sw-resize"), g.Keyword("w-resize"), g.Keyword("ew-resize"), g.Keyword("ns-resize"),
				g.Keyword("nesw-resize"), g.Keyword("nwse-resize"), g.Keyword("col-resize"),
				g.Keyword("row-resize"), g.Keyword("all-scroll"), g.Keyword("zoom-in"), g.Keyword("zoom-out"),
				g.WriteAs(g.Keyword("-webkit-grab"), "grab"),
				g.WriteAs(g.Keyword("-webkit-grabbing"), "grabbing"),
				g.WriteAs(g.Keyword("-webkit-zoom-in"), "zoom-in"),
				g.WriteAs(g.Keyword("-webkit-zoom-out"), "zoom-out"),
			),
		), Initial: "auto", Inherited: true},
		"pointer-events": {Rule: g.Keywords(
			"auto", "none", "visiblepainted", "visiblefill", "visiblestroke", "visible", "painted", "fill",
			"stroke", "all", "bounding-box",
		), Initial: "auto", Inherited: true},
		"user-select":         {Rule: r.userSelect, Initial: "auto"},
		"-webkit-user-select": {Rule: r.userSelect, Initial: "auto", Unlisted: true},
		"touch-action":        {Rule: g.Choice(r.auto, r.none, r.touchPan, g.Keyword("manipulation")), Initial: "auto"},

		// Tables.
		"table-layout":    {Rule: g.Keywords("auto", "fixed")},
		"caption-side":    {Rule: g.Keywords("top", "bottom"), Inherited: true},
		"empty-cells":     {Rule: g.Keywords("show", "hide"), Inherited: true},
		"border-collapse": {Rule: g.Keywords("collapse", "separate"), Inherited: true},
		"border-spacing":  {Rule: g.ShortList(r.nonnegativeLength, 2), Numbers: positiveLength, Inherited: true, Interpolation: InterpolateNonnegative},

		// Flex layout.
		"flex": {Rule: g.Choice(
			g.WriteAs(r.none, "0 0 auto"),
			g.Sequence(r.nonnegativeNumber, g.Choice(r.nonnegativeNumber, g.Literal("1")), g.Literal("0%")),
			g.Sequence(r.nonnegativeNumber, r.nonnegativeNumber, g.Choice(r.basis, r.size)),
			g.AllOf(g.Sequence(r.nonnegativeNumber, g.Choice(r.nonnegativeNumber, g.Literal("1"))), g.Choice(r.basis, r.unitSize)),
			g.Sequence(g.Literal("1"), g.Literal("1"), g.Choice(r.basis, r.unitSize)),
		), Numbers: nonnegative},
		"flex-grow flex-shrink": {Rule: r.nonnegativeNumber, Numbers: positiveNumber, Independent: true, Interpolation: InterpolateNonnegative},
		"flex-basis":            {Rule: g.Choice(r.basis, r.size), Numbers: size, Independent: true},
		"flex-direction":        {Rule: g.Keywords("row", "row-reverse", "column", "column-reverse"), Initial: "row"},
		"flex-wrap":             {Rule: g.Choice(g.Keyword("nowrap"), r.wrapping), Initial: "nowrap"},
		"flex-line-count":       {Rule: r.positiveInteger, Initial: "1", Numbers: integer},
		"flex-flow": {Rule: g.AnyOf(
			g.Choice(g.Omit(g.Keyword("row")), g.Keyword("row-reverse"), g.Keyword("column"), g.Keyword("column-reverse")),
			g.Choice(g.Omit(g.Keyword("nowrap")), r.wrapping),
		)},
		"-webkit-box-align":  {Rule: g.Keywords("start", "end", "center", "baseline", "stretch"), Unlisted: true},
		"-webkit-box-orient": {Rule: g.Keywords("horizontal", "vertical", "inline-axis", "block-axis"), Unlisted: true},

		// Alignment and order.
		"align-content":   {Rule: r.alignContent, Initial: "normal", Computed: ComputeFlowPlace},
		"justify-content": {Rule: r.justifyContent, Initial: "normal", Computed: ComputeFlowPlace},
		"align-items":     {Rule: r.alignItems, Initial: "normal", Computed: ComputeFlowPlace},
		"align-self":      {Rule: r.alignSelf, Initial: "auto", Computed: ComputeFlowPlace},
		"justify-items":   {Rule: r.justifyItems, Initial: "normal", Computed: ComputeFlowPlace},
		"justify-self":    {Rule: r.justifySelf, Initial: "auto", Computed: ComputeFlowPlace},
		"place-content": {
			Rule:      g.Choice(g.Sequence(r.alignContent, r.justifyContent), g.Sequence(r.baseline, g.Literal("start")), r.alignContent),
			Specified: TidyPair,
		},
		"place-items": {Rule: g.Choice(g.Sequence(r.alignItems, r.justifyItems), r.alignItems), Specified: TidyPair},
		"place-self":  {Rule: g.Choice(g.Sequence(r.alignSelf, r.justifySelf), r.alignSelf), Specified: TidyPair},

		"gap":                {Rule: g.ShortList(r.gap, 2), Numbers: size},
		"row-gap column-gap": {Rule: r.gap, First: "normal", Numbers: size, Independent: true, Interpolation: InterpolateNonnegative},
		"order":              {Rule: r.integer, Numbers: integer, Independent: true, Interpolation: InterpolateInteger},
		"reading-order":      {Rule: r.integer, Initial: "0", Numbers: integer},
		"reading-flow": {Rule: g.Keywords(
			"normal", "source-order", "flex-visual", "flex-flow", "grid-rows", "grid-columns", "grid-order",
			"grid-lanes-flow", "grid-lanes-track", "grid-lanes-order",
		), Initial: "normal"},

		// Grid layout.
		"grid": {Rule: g.Choice(
			r.gridTemplate,
			g.Sequence(r.templateTracks, r.slash, r.autoFlow, g.Optional(g.OneOrMore(r.trackBreadth))),
			g.Sequence(r.autoFlow, g.Optional(g.OneOrMore(r.trackBreadth)), r.slash, r.templateTracks),
		), Numbers: grid, Specified: readers.Shorthand("grid")},
		"grid-template":                            {Rule: r.gridTemplate, Numbers: positiveGrid, Specified: readers.Shorthand("grid-template")},
		"grid-template-areas":                      {Rule: g.Choice(r.none, g.OneOrMore(r.quotedString)), Initial: "none", Numbers: positiveGrid, Specified: readers.GridAreas},
		"grid-template-rows grid-template-columns": {Rule: r.templateTracks, First: "none", Numbers: positiveGrid, Specified: readers.GridTracks},
		"grid-auto-rows grid-auto-columns":         {Rule: g.OneOrMore(r.trackBreadth), Initial: "auto", Numbers: positiveGrid},
		"grid-auto-flow": {Rule: g.Choice(
			g.Keyword("row"), g.Keyword("column"),
			g.AllOf(g.Omit(g.Keyword("row")), g.Keyword("dense")), g.AllOf(g.Keyword("column"), g.Keyword("dense")),
			g.Keyword("dense"),
		), Initial: "row", Numbers: positiveGrid},

		"grid-row grid-column": {Rule: g.Sequence(r.gridLine, g.Optional(g.Sequence(r.slash, r.gridLine))), Numbers: grid, Specified: tidyLines},
		"grid-row-start grid-row-end grid-column-start grid-column-end": {Rule: r.gridLine, Initial: "auto", Computed: ComputeLineText, Numbers: grid},
		"grid-area":  {Rule: g.Sequence(r.gridLine, g.Repeated(g.Sequence(r.slash, r.gridLine), 0, 3)), Numbers: grid, Specified: tidyLines},
		"grid-lanes": {Numbers: grid},
		"grid-lanes-direction": {Rule: g.Choice(
			r.normal,
			g.Sequence(g.Keywords("row", "column"), g.Optional(g.AnyOf(g.Keyword("fill-reverse"), g.Keyword("track-reverse")))),
		), Initial: "normal", Computed: ComputeLanes, First: "column", Numbers: grid},
		"grid-lanes-pack": {Rule: g.Keywords("normal", "dense"), Initial: "normal", Numbers: grid},
		"fit-tolerance":   {Rule: g.Choice(r.normal, g.Keyword("infinite"), r.size), Initial: "normal", Numbers: size},

		// Columns and fragmentation.
		"columns": {Rule: g.Choice(
			g.Sequence(r.columns, g.Optional(g.Omit(g.Sequence(r.slash, r.auto)))),
			g.Sequence(g.Choice(g.Sequence(r.auto, g.Optional(g.Omit(r.auto))), r.columns), r.slash, r.nonnegativeLength),
		), Numbers: nonnegative},
		"column-width": {Unsupported: []string{"fit-content", "max-content", "min-content", "stretch"}, Rule: g.Choice(
			r.auto, r.nonnegativeLength, g.Keyword("min-content"), g.Keyword("max-content"),
			g.Keyword("fit-content"), g.Keyword("stretch"),
		), Initial: "auto", Computed: ComputeColumnWidth, Numbers: positiveLength},
		"column-count":        {Rule: g.Choice(r.auto, r.positiveInteger), Initial: "auto", Numbers: integer, Interpolation: InterpolateInteger},
		"column-fill":         {Rule: g.Keywords("auto", "balance", "balance-all"), Initial: "balance"},
		"column-height":       {Rule: g.Choice(r.auto, r.nonnegativeLength), Initial: "auto", Computed: ComputeColumnHeight, Numbers: positiveLength},
		"column-wrap":         {Rule: g.Keywords("auto", "nowrap", "wrap"), Initial: "auto"},
		"column-span":         {Rule: g.Choice(r.none, g.Keyword("all"), r.auto, r.positiveInteger), Initial: "none", Numbers: integer},
		"-webkit-column-span": {Rule: g.Keywords("none", "all"), Unlisted: true},

		"column-rule":       {Rule: r.columnRule},
		"column-rule-color": {Rule: r.columnRules(r.color), Initial: "currentcolor", Computed: ComputeColour, Ink: true},
		"column-rule-width": {Rule: r.columnRules(r.lineWidth), First: "medium", Numbers: positiveLength},
		"column-rule-style": {Rule: r.columnRules(r.lineStyle), Initial: "none"},

		"page": {Rule: g.Choice(r.auto, r.customIdent), Initial: "auto"},
		"break-before break-after": {Rule: g.Keywords(
			"auto", "avoid", "always", "all", "avoid-page", "page", "left", "right", "recto", "verso",
			"avoid-column", "column", "avoid-region", "region",
		), Initial: "auto"},
		"break-inside":                                           {Rule: g.Keywords("auto", "avoid", "avoid-page", "avoid-column", "avoid-region"), Initial: "auto"},
		"orphans widows":                                         {Rule: r.positiveInteger, Initial: "2", Inherited: true, Numbers: integer, Interpolation: InterpolateInteger},
		"page-break-before page-break-after":                     {Rule: g.Keywords("auto", "always", "avoid", "left", "right", "recto", "verso"), Unlisted: true},
		"page-break-inside -webkit-column-break-inside":          {Rule: g.Keywords("auto", "avoid"), Unlisted: true},
		"-webkit-column-break-before -webkit-column-break-after": {Rule: g.Keywords("auto", "always", "avoid"), Unlisted: true},
		"box-decoration-break":                                   {Rule: g.Keywords("slice", "clone"), Initial: "slice"},
		"-webkit-box-decoration-break":                           {Rule: g.Keywords("slice", "clone"), Unlisted: true},

		// Fonts.
		"font": {Unsupported: []string{"caption", "icon", "menu", "message-box", "small-caption", "status-bar"}, Rule: g.Choice(
			g.Keyword("caption"), g.Keyword("icon"), g.Keyword("menu"), g.Keyword("message-box"),
			g.Keyword("small-caption"), g.Keyword("status-bar"),
			g.Sequence(
				g.Optional(
					g.AnyOf(
						g.Choice(
							g.Omit(r.normal), g.Keyword("italic"),
							g.Sequence(g.Keyword("oblique"), g.Optional(r.tiltAngle)),
						),
						g.Choice(g.Omit(r.normal), g.Keyword("small-caps")), g.Choice(g.Omit(r.normal), r.fontWeight),
						g.Choice(g.Omit(r.normal), g.FontStretch),
					),
				),
				r.fontSize,
				g.Optional(g.Choice(g.Omit(g.Sequence(r.slash, r.normal)), g.Sequence(r.slash, r.lineHeight))),
				g.CommaList(r.family),
			),
		)},
		"font-family": {Rule: g.CommaList(r.family)},
		"font-size":   {Rule: r.fontSize, Numbers: size, Inherited: true, Interpolation: InterpolateNonnegative},
		"font-weight": {Rule: r.fontWeight, First: "normal", Numbers: positiveNumber},
		"font-style": {Rule: g.Choice(
			r.normal, g.Keyword("italic"), g.Keyword("left"), g.Keyword("right"),
			g.WriteAs(g.Sequence(g.Keyword("oblique"), r.zeroAngle), "normal"),
			g.Sequence(g.Keyword("oblique"), g.Optional(r.tiltAngle)),
		), First: "normal", Numbers: angle},
		"font-width": {
			Rule:          g.FontWidth,
			Initial:       "100%",
			Inherited:     true,
			Computed:      ComputeStretch,
			First:         "normal",
			Numbers:       positivePercent,
			Interpolation: InterpolateNonnegative,
		},
		"font-size-adjust": {Rule: g.Choice(
			r.none,
			g.Sequence(
				g.Optional(
					g.Choice(
						g.Omit(g.Keyword("ex-height")), g.Keyword("cap-height"), g.Keyword("ch-width"),
						g.Keyword("ic-width"), g.Keyword("ic-height"),
					),
				),
				g.Choice(g.Keyword("from-font"), r.nonnegativeNumber),
			),
		), Initial: "none", Inherited: true, Computed: ComputeAdjust, Numbers: positiveNumber},
		"-webkit-font-smoothing": {Rule: g.Keywords("auto", "antialiased", "subpixel-antialiased")},

		"font-synthesis": {Rule: g.Choice(
			r.none,
			g.AnyOf(g.Keyword("weight"), g.Keywords("style", "oblique-only"), g.Keyword("small-caps"), g.Keyword("position")),
		)},
		"font-synthesis-style": {Rule: g.Keywords("auto", "none", "oblique-only"), Initial: "auto", Inherited: true},
		"font-synthesis-weight font-synthesis-small-caps font-synthesis-position": {Rule: g.Keywords("auto", "none"), Initial: "auto", Inherited: true},
		"font-language-override": {Rule: g.Choice(r.normal, r.languageTag), Initial: "normal", Inherited: true},
		"font-palette": {Rule: g.Choice(
			r.normal, g.Keyword("light"), g.Keyword("dark"), r.dashedIdent,
			r.paletteMix,
		), Initial: "normal", Inherited: true},
		"font-kerning":            {Rule: g.Keywords("auto", "normal", "none"), First: "auto"},
		"font-variation-settings": {Rule: r.fontVariations, Initial: "normal", Inherited: true, Computed: ComputeSettings, Numbers: number},
		"font-feature-settings":   {Rule: r.fontFeatures, Initial: "normal", Inherited: true, Computed: ComputeSettings, Numbers: integer},
		"font-optical-sizing":     {Rule: g.Keywords("auto", "none"), Initial: "auto", Inherited: true},

		"font-variant": {Rule: g.Choice(
			r.normal, r.none,
			g.AnyOf(
				r.ligatures, r.caps, r.alternates, r.numerals, r.eastAsian, g.Keywords("sub", "super"),
				g.Keywords("text", "emoji", "unicode"),
			),
		)},
		"font-variant-caps":       {Rule: g.Choice(r.normal, r.caps), Initial: "normal", Inherited: true},
		"font-variant-ligatures":  {Rule: g.Choice(r.normal, r.none, r.ligatures), Initial: "normal", Inherited: true},
		"font-variant-numeric":    {Rule: g.Choice(r.normal, r.numerals), Initial: "normal", Inherited: true},
		"font-variant-east-asian": {Rule: g.Choice(r.normal, r.eastAsian), Initial: "normal", Inherited: true},
		"font-variant-alternates": {Rule: g.Choice(r.normal, r.alternates), Initial: "normal", Inherited: true},
		"font-variant-position":   {Rule: g.Keywords("normal", "sub", "super"), Initial: "normal", Inherited: true},
		"font-presentation":       {Rule: g.Keywords("auto", "text", "emoji"), Initial: "auto", Inherited: true},
		"font-variant-emoji":      {Rule: g.Keywords("normal", "text", "emoji", "unicode"), Initial: "normal", Inherited: true},

		// Text layout and writing modes.
		"direction":    {Rule: g.Keywords("ltr", "rtl"), Inherited: true},
		"unicode-bidi": {Rule: g.Keywords("normal", "embed", "isolate", "bidi-override", "isolate-override", "plaintext")},
		"text-orientation": {
			Rule:      g.Choice(g.Keyword("mixed"), g.Keyword("upright"), g.Keyword("sideways"), g.WriteAs(g.Keyword("sideways-right"), "sideways")),
			Initial:   "mixed",
			Inherited: true,
		},
		"writing-mode": {Rule: g.Choice(
			g.Keyword("horizontal-tb"), g.Keyword("vertical-rl"), g.Keyword("vertical-lr"),
			g.Keyword("sideways-rl"), g.Keyword("sideways-lr"), g.WriteAs(g.Keyword("lr"), "horizontal-tb"),
			g.WriteAs(g.Keyword("lr-tb"), "horizontal-tb"), g.WriteAs(g.Keyword("rl"), "horizontal-tb"),
			g.WriteAs(g.Keyword("rl-tb"), "horizontal-tb"), g.WriteAs(g.Keyword("tb"), "vertical-rl"),
			g.WriteAs(g.Keyword("tb-rl"), "vertical-rl"),
		), Initial: "horizontal-tb", Inherited: true},
		"text-combine-upright": {
			Rule:      g.Choice(r.none, g.Keyword("all"), g.Sequence(g.Keyword("digits"), g.Optional(r.digitCount))),
			Initial:   "none",
			Inherited: true,
		},
		"ruby-align": {Rule: g.Keywords("start", "center", "space-between", "space-around"), Initial: "space-around", Inherited: true},
		"ruby-position": {
			Rule:      g.Choice(g.AnyOf(g.Keyword("alternate"), g.Keywords("over", "under")), g.Keyword("inter-character")),
			Initial:   "alternate",
			Inherited: true,
		},

		"line-height":                 {Rule: r.lineHeight, First: "normal", Numbers: positiveNumberOrSize, Inherited: true, Interpolation: InterpolateNonnegative},
		"letter-spacing word-spacing": {Rule: g.Choice(r.normal, r.lengthPercentage), Numbers: lengthPercent, Inherited: true},
		"text-align": {Rule: g.Keywords(
			"start", "end", "left", "right", "center", "justify", "match-parent", "justify-all",
			"-webkit-left", "-webkit-center", "-webkit-right",
		), Inherited: true},
		"text-align-all":       {Rule: g.Keywords("start", "end", "left", "right", "center", "justify", "match-parent"), Inherited: true},
		"text-align-last":      {Rule: g.Keywords("auto", "start", "end", "left", "right", "center", "justify", "match-parent"), Inherited: true},
		"baseline-source":      {Rule: g.Keywords("auto", "first", "last"), Initial: "auto"},
		"initial-letter-align": {Rule: g.AnyOf(g.Keyword("border-box"), g.Keywords("alphabetic", "ideographic", "hanging", "leading")), Initial: "alphabetic", Inherited: true},
		"initial-letter-wrap":  {Rule: g.Choice(g.Keywords("none", "first", "all", "grid"), r.lengthPercentage), Initial: "none", Inherited: true, Numbers: lengthPercent},
		"initial-letter": {Rule: g.Choice(r.normal,
			g.Sequence(g.Numeric(1, math.Inf(1), cssvalue.KindNumber), g.Optional(r.positiveInteger)),
			g.AllOf(g.Numeric(1, math.Inf(1), cssvalue.KindNumber), g.Keywords("drop", "raise"))),
			Initial: "normal", Numbers: number},
		"vertical-align": {Rule: g.AnyOf(
			g.Keywords("first", "last"),
			g.Keywords("baseline", "text-bottom", "alphabetic", "ideographic", "middle", "central", "mathematical", "hanging", "text-top"),
			g.Choice(g.Keywords("sub", "super", "top", "center", "bottom"), r.lengthPercentage),
		), Initial: "baseline", Numbers: lengthPercent, Specified: readers.Shorthand("vertical-align")},
		"text-indent": {Rule: g.AllOf(r.lengthPercentage, g.Optional(g.Keyword("hanging")), g.Optional(g.Keyword("each-line"))), Numbers: lengthPercent},
		"text-transform": {Rule: g.Choice(
			r.none,
			g.AnyOf(g.Keywords("capitalize", "uppercase", "lowercase"), g.Keyword("full-width"), g.Keyword("full-size-kana")),
			g.Keyword("math-auto"),
		), Inherited: true},
		"text-justify":     {Rule: g.Keywords("auto", "none", "inter-word", "inter-character"), Initial: "auto", Inherited: true},
		"text-size-adjust": {Rule: g.Choice(r.auto, r.none, r.nonnegativePercentage), Initial: "auto", Inherited: true, Numbers: positivePercent},
		"text-rendering":   {Rule: g.Keywords("auto", "optimizespeed", "optimizelegibility", "geometricprecision"), Initial: "auto", Inherited: true},

		"text-box-trim": {Rule: g.Keywords("none", "trim-start", "trim-end", "trim-both"), Initial: "none"},
		"text-box-edge": {Rule: g.Choice(r.auto, r.textEdge), Initial: "auto", Inherited: true},
		"text-box": {
			Rule:      g.Choice(r.normal, g.AnyOf(g.Keywords("none", "trim-start", "trim-end", "trim-both"), g.Choice(r.auto, r.textEdge))),
			Specified: readers.TextBox,
		},
		"line-clamp": {Rule: g.Choice(
			r.none,
			g.Sequence(
				g.AnyOf(r.positiveInteger, r.auto, g.Choice(g.Keyword("no-ellipsis"), g.Keyword("ellipsis"), r.quotedString)),
				g.Optional(g.Keyword("-webkit-legacy")),
			),
		), Unlisted: true},
		"block-ellipsis":     {Rule: g.Choice(g.Keyword("no-ellipsis"), g.Keyword("ellipsis"), r.quotedString), Unlisted: true},
		"-webkit-line-clamp": {Rule: g.Choice(r.none, r.positiveInteger), Unlisted: true},
		"text-overflow": {Unsupported: []string{"fade"}, Rule: g.ShortList(
			g.Choice(
				g.Keyword("clip"), g.Keyword("ellipsis"), g.Keyword("fade"), g.Function("fade", r.lengthPercentage),
				r.quotedString,
			),
			2,
		), Initial: "clip"},

		// Text decoration and emphasis.
		"text-decoration": {Rule: g.AnyOf(
			g.Choice(g.Omit(r.none), r.decoration, g.Keyword("spelling-error"), g.Keyword("grammar-error")),
			g.Choice(g.Omit(r.auto), r.thickness),
			g.Choice(g.Omit(g.Keyword("solid")), g.Keyword("double"), g.Keyword("dotted"), g.Keyword("dashed"), g.Keyword("wavy")),
			g.Choice(g.Omit(g.Keyword("currentcolor")), r.color),
		), Numbers: nonnegative},
		"text-decoration-line": {Rule: g.Choice(r.none, r.decoration, g.Keyword("spelling-error"), g.Keyword("grammar-error")), Initial: "none"},
		"text-decoration-skip-spaces": {
			Rule:      g.Choice(r.none, g.Keyword("all"), g.AnyOf(g.Keyword("start"), g.Keyword("end"))),
			Initial:   "start end",
			Inherited: true,
		},
		"text-decoration-skip-ink":  {Rule: g.Keywords("auto", "none", "all"), Initial: "auto", Inherited: true},
		"text-decoration-style":     {Rule: g.Keywords("solid", "double", "dotted", "dashed", "wavy"), Initial: "solid"},
		"text-decoration-thickness": {Rule: g.Choice(r.auto, r.thickness), Initial: "auto", Numbers: lengthPercent},
		"text-decoration-color":     {Rule: r.color, Initial: "currentcolor", Computed: ComputeColour, Ink: true},
		"text-decoration-skip": {Rule: g.Choice(
			r.none,
			g.AnyOf(
				g.Keyword("objects"),
				g.Choice(g.Keyword("spaces"), g.AnyOf(g.Keyword("leading-spaces"), g.Keyword("trailing-spaces"))),
				g.Keyword("edges"), g.Keyword("box-decoration"),
			),
		), Initial: "objects", Inherited: true},
		"text-decoration-inset": {
			Rule:      g.Choice(r.auto, g.Repeated(r.lengthPercentage, 1, 2)),
			Initial:   "0px",
			Numbers:   lengthPercent,
			Specified: TidyPair,
		},
		"text-underline-offset": {Rule: g.Choice(r.auto, r.lengthPercentage), Initial: "auto", Inherited: true, Numbers: lengthPercent},
		"text-underline-position": {
			Rule:      g.Choice(r.auto, g.AnyOf(g.Keywords("from-font", "under"), g.Keywords("left", "right"))),
			Initial:   "auto",
			Inherited: true,
		},
		"text-shadow": {Rule: g.Choice(r.none, g.CommaList(r.textShadow)), First: "none", Numbers: length, Inherited: true},

		"text-emphasis-style": {Rule: r.emphasisStyle, Inherited: true},
		"text-emphasis-position": {
			Rule:      g.Choice(r.auto, g.AllOf(g.Keywords("over", "under"), g.Optional(g.Choice(g.Omit(g.Keyword("right")), g.Keyword("left"))))),
			Inherited: true,
		},
		"text-emphasis": {Rule: g.AnyOf(r.emphasisStyle, r.color), Inherited: true},
		"text-emphasis-color -webkit-text-fill-color": {Rule: r.color, Initial: "currentcolor", Inherited: true, Computed: ComputeColour},
		"-webkit-text-stroke-color":                   {Rule: r.color, Unlisted: true},
		"-webkit-text-stroke-width": {
			Rule:      g.Choice(g.Keyword("thin"), g.Keyword("medium"), g.Keyword("thick"), r.nonnegativeLength),
			Initial:   "0px",
			Inherited: true,
		},

		// Whitespace, spacing and wrapping.
		"white-space": {Unsupported: []string{"preserve-spaces"}, Rule: g.Choice(
			r.normal, g.Keyword("pre"), g.Keyword("nowrap"), g.Keyword("pre-wrap"), g.Keyword("break-spaces"),
			g.Keyword("pre-line"), g.WriteAs(g.Keyword("collapse"), "normal"), g.WriteAs(g.Keyword("wrap"), "normal"),
			g.WriteAs(g.Keyword("preserve"), "pre-wrap"),
			g.AnyOf(g.Omit(g.Keyword("collapse")), g.Keyword("nowrap")), displayPair("preserve", "nowrap", "pre"),
			displayPair("preserve", "wrap", "pre-wrap"), displayPair("collapse", "wrap", "normal"),
			g.WriteAs(g.AllOf(g.Keyword("preserve-breaks"), g.Optional(g.Keyword("wrap"))), "pre-line"),
			displayPair("break-spaces", "wrap", "break-spaces"),
			g.AnyOf(g.Keywords("preserve-breaks", "break-spaces", "preserve-spaces"), g.Keyword("nowrap")),
		), Inherited: true},
		"white-space-trim": {
			Rule:    g.Choice(r.none, g.AnyOf(g.Keyword("discard-before"), g.Keyword("discard-after"), g.Keyword("discard-inner"))),
			Initial: "none",
		},
		"white-space-collapse": {
			Unsupported: []string{"preserve-spaces"},
			Rule:        g.Keywords("collapse", "discard", "preserve", "preserve-breaks", "preserve-spaces", "break-spaces"),
		},
		"text-autospace": {
			Rule:      g.Choice(r.normal, r.auto, g.Keyword("no-autospace"), r.autoSpacing),
			Initial:   "no-autospace",
			Inherited: true,
			First:     "normal",
		},
		"text-autospace-size": {Rule: r.number, Initial: "0.125", Inherited: true, Numbers: number},
		"text-spacing-trim":   {Rule: g.Choice(r.normal, r.auto, r.spacingTrim), Initial: "normal", Inherited: true},
		"text-spacing": {Rule: g.Choice(
			r.none, r.auto,
			g.AnyOf(g.Choice(r.normal, r.spacingTrim), g.Choice(r.normal, g.Keyword("no-autospace"), r.autoSpacing)),
		), Inherited: true},
		"word-space-transform": {Rule: g.Choice(
			r.none,
			g.Sequence(g.Keywords("space", "ideographic-space"), g.Optional(g.Keyword("auto-phrase"))),
			g.Sequence(g.Keyword("auto-phrase"), g.Keywords("space", "ideographic-space")),
		), Initial: "none", Inherited: true},

		"text-wrap-mode":  {Rule: g.Keywords("wrap", "nowrap"), First: "wrap", Inherited: true},
		"text-wrap-style": {Rule: g.Keywords("auto", "balance", "stable", "pretty"), First: "auto", Inherited: true},
		"text-wrap": {Rule: g.AnyOf(
			g.Choice(g.Omit(g.Keyword("wrap")), g.Keyword("nowrap")),
			g.Choice(g.Omit(r.auto), g.Keyword("balance"), g.Keyword("stable"), g.Keyword("pretty")),
		), Inherited: true},
		"word-break": {
			Unsupported: []string{"auto-phrase"},
			Rule:        g.Keywords("normal", "break-all", "keep-all", "keep-hangul", "manual", "auto-phrase", "break-word"),
			Inherited:   true,
		},
		"overflow-wrap":               {Rule: g.Keywords("normal", "break-word", "anywhere"), Inherited: true},
		"hyphens":                     {Rule: g.Keywords("none", "manual", "auto"), Inherited: true},
		"-webkit-hyphens":             {Rule: g.Keywords("none", "manual", "auto"), Unlisted: true},
		"hyphenate-limit-chars":       {Rule: g.Repeated(g.Choice(r.auto, r.positiveInteger), 1, 3), Initial: "auto", Inherited: true, Numbers: integer, Specified: TidyHyphenLimits},
		"hyphenate-character":         {Rule: g.Choice(r.auto, r.quotedString), Inherited: true},
		"-webkit-hyphenate-character": {Rule: g.Choice(r.auto, r.quotedString), Unlisted: true, Inherited: true},
		"line-break":                  {Rule: g.Keywords("auto", "loose", "normal", "strict", "anywhere"), Inherited: true},
		"tab-size":                    {Rule: r.tabSize, Numbers: positiveNumberOrLength, Inherited: true, Interpolation: InterpolateNonnegative},
		"-moz-tab-size":               {Rule: r.tabSize, Unlisted: true},

		// Lists, counters and generated content.
		"list-style-type":     {Rule: r.listType, First: "disc"},
		"list-style-position": {Rule: g.Keywords("inside", "outside"), Initial: "outside", Inherited: true},
		"list-style-image":    {Rule: r.bgImage, Initial: "none", Inherited: true, Computed: ComputeImage},
		"list-style": {Rule: g.Choice(
			g.AnyOf(
				g.Choice(g.Omit(g.Keyword("outside")), g.Keyword("inside")), r.image,
				g.Choice(g.Omit(g.Keyword("disc")), r.listType),
			),
			g.AnyOf(
				g.Choice(g.Omit(g.Keyword("outside")), g.Keyword("inside")), g.Omit(r.none),
				g.Choice(g.Omit(g.Keyword("disc")), r.listType),
			),
		)},
		"counter-set": {
			Rule:          g.Choice(r.none, g.OneOrMore(g.Sequence(r.named, g.Choice(r.integer, g.Literal("0"))))),
			Initial:       "none",
			Numbers:       integer,
			Interpolation: InterpolateDiscrete,
		},
		"counter-reset": {Rule: g.Choice(
			r.none,
			g.OneOrMore(
				g.Choice(
					g.Sequence(g.Function("reversed", r.named), g.Optional(r.integer)),
					g.Sequence(r.named, g.Choice(r.integer, g.Literal("0"))),
				),
			),
		), Initial: "none", Numbers: integer, Interpolation: InterpolateDiscrete},
		"counter-increment": {
			Rule:          g.Choice(r.none, g.OneOrMore(g.Sequence(r.named, g.Choice(r.integer, g.Literal("1"))))),
			Initial:       "none",
			Numbers:       integer,
			Interpolation: InterpolateDiscrete,
		},
		"content": {Rule: g.Choice(
			r.normal, r.none,
			g.Sequence(
				g.OneOrMore(r.contentItem),
				g.Optional(g.Sequence(r.slash, g.OneOrMore(g.Choice(r.quotedString, r.counter)))),
			),
		)},
		"quotes": {
			Rule:      g.Choice(r.auto, r.none, g.Keyword("match-parent"), g.OneOrMore(g.Sequence(r.quotedString, r.quotedString))),
			Initial:   "auto",
			Inherited: true,
		},

		// SVG geometry, paint and text.
		"x y cx cy":           {Rule: r.lengthPercentage, Initial: "0px"},
		"rx ry":               {Rule: g.Choice(r.auto, r.size), Initial: "auto", Numbers: size},
		"r":                   {Rule: r.size, Initial: "0px", Numbers: size},
		"d":                   {Rule: g.Choice(r.none, g.Function("path", r.quotedString)), Initial: "none"},
		"shape-rendering":     {Rule: g.Keywords("auto", "optimizespeed", "crispedges", "geometricprecision"), Initial: "auto", Inherited: true},
		"color-interpolation": {Rule: g.Keywords("auto", "srgb", "linearrgb"), Initial: "srgb", Inherited: true},
		"vector-effect":       {Rule: g.Keywords("none", "non-scaling-stroke"), Initial: "none"},
		"paint-order": {
			Rule:      g.Choice(r.normal, g.AnyOf(g.Keyword("fill"), g.Keyword("stroke"), g.Keyword("markers"))),
			Initial:   "normal",
			Inherited: true,
		},
		"marker":                             {Rule: g.Choice(r.none, r.url)},
		"marker-start marker-mid marker-end": {Rule: g.Choice(r.none, r.url), Initial: "none", Inherited: true},

		"fill stroke":       {Rule: g.Choice(r.none, r.color, g.Sequence(r.url, g.Optional(g.Choice(r.none, r.color))))},
		"fill-color":        {Rule: r.color, Initial: "black", Inherited: true, Computed: ComputeColour, Ink: true},
		"stroke-width":      {Rule: g.Choice(r.nonnegativeNumber, r.size), Numbers: positiveNumberOrSize, SVGInitial: "1px"},
		"stroke-dashoffset": {Rule: g.Choice(r.number, r.lengthPercentage), SVGInitial: "0px"},
		"stroke-dasharray": {
			Rule:       g.Choice(r.none, g.CommaList(g.OneOrMore(g.Choice(r.nonnegativeNumber, r.size)))),
			Numbers:    positiveNumberOrSize,
			SVGInitial: "none",
		},
		"stroke-linecap":              {Rule: g.Keywords("butt", "round", "square"), SVGInitial: "butt"},
		"stroke-linejoin":             {Rule: g.Keywords("miter", "miter-clip", "round", "bevel", "arcs"), SVGInitial: "miter"},
		"stroke-miterlimit":           {Rule: r.nonnegativeNumber, Numbers: positiveNumber, SVGInitial: "4"},
		"stroke-opacity fill-opacity": {Rule: r.alpha, Numbers: ratio, SVGInitial: "1"},

		"flood-color stop-color":      {Rule: r.color, Initial: "rgb(0, 0, 0)", Computed: ComputeColour, Ink: true},
		"lighting-color":              {Rule: r.color, Initial: "rgb(255, 255, 255)", Computed: ComputeColour, Ink: true},
		"color-interpolation-filters": {Rule: g.Keywords("auto", "srgb", "linearrgb"), Initial: "linearrgb", Inherited: true},
		"flood-opacity stop-opacity":  {Rule: r.alpha, Initial: "1", Computed: ComputeAlpha, Numbers: ratio},
		"clip-rule fill-rule":         {Rule: g.Keywords("nonzero", "evenodd"), Initial: "nonzero", Inherited: true},
		"kerning":                     {Rule: g.Choice(r.auto, r.length, r.number), Initial: "auto", Inherited: true},
		"glyph-orientation-vertical":  {Rule: g.Choice(r.auto, r.angle, r.number), Initial: "auto", Inherited: true},
		"alignment-baseline": {Rule: g.Keywords(
			"baseline", "before-edge", "text-before-edge", "middle", "central", "after-edge",
			"text-after-edge", "ideographic", "alphabetic", "hanging", "mathematical", "text-top",
			"text-bottom",
		), Initial: "baseline"},
		"dominant-baseline": {Rule: g.Keywords(
			"auto", "ideographic", "alphabetic", "hanging", "mathematical", "central", "middle",
			"text-bottom", "text-top",
		), Initial: "auto", Inherited: true},
		"baseline-shift": {Rule: g.Choice(
			g.Keyword("baseline"), g.Keyword("sub"), g.Keyword("super"), g.Keyword("top"),
			r.center, g.Keyword("bottom"), r.lengthPercentage,
		), Initial: "0px"},
		"text-anchor": {Rule: g.Keywords("start", "middle", "end"), Initial: "start", Inherited: true},

		// Transforms and motion paths.
		"transform": {Rule: g.Choice(r.none, g.OneOrMore(r.transformFunction)), Independent: true},
		"transform-origin": {Rule: g.Choice(
			g.Sequence(
				g.Choice(
					g.Sequence(
						r.horizontalPosition,
						g.Choice(g.Keyword("top"), r.center, g.Keyword("bottom"), r.lengthPercentage),
					),
					g.AllOf(g.Keywords("left", "center", "right"), g.Keywords("top", "center", "bottom")),
				),
				g.Optional(r.length),
			),
			g.Sequence(r.horizontalPosition, g.Literal("center")), g.Sequence(g.Literal("center"), r.sideY),
		), Initial: "50% 50%", Numbers: lengthPercent, Independent: true},
		"transform-style":     {Rule: g.Keywords("flat", "preserve-3d"), Initial: "flat"},
		"transform-box":       {Rule: g.Keywords("content-box", "border-box", "fill-box", "stroke-box", "view-box"), Initial: "view-box"},
		"backface-visibility": {Rule: g.Keywords("visible", "hidden"), Initial: "visible"},
		"perspective": {
			Rule:          g.Choice(r.none, r.nonnegativeLength),
			Initial:       "none",
			Numbers:       positiveLength,
			Independent:   true,
			Interpolation: InterpolateNonnegative,
		},
		"perspective-origin": {Rule: r.position, Initial: "50% 50%", Numbers: lengthPercent, Independent: true},
		"translate": {
			Rule:        g.Choice(r.none, g.Sequence(r.lengthPercentage, g.Optional(g.Sequence(r.lengthPercentage, g.Optional(r.length))))),
			Numbers:     lengthPercent,
			Specified:   tidyTranslate,
			Initial:     "none",
			Independent: true,
		},
		"scale": {Rule: g.Choice(r.none, g.Repeated(r.alpha, 1, 3)), Numbers: ratio, Specified: tidyScale, Initial: "none", Independent: true},
		"rotate": {Rule: g.Choice(
			r.none, r.angle,
			g.AllOf(g.Choice(g.Keyword("x"), g.Keyword("y"), g.Omit(g.Keyword("z")), g.Repeated(r.number, 3, 3)), r.angle),
		), Numbers: rotation, Specified: tidyRotate, Initial: "none", Independent: true},

		"offset": {Rule: g.Sequence(
			g.Choice(g.Sequence(r.motionPosition, g.Optional(r.motionTrack)), r.motionTrack),
			g.Optional(g.Sequence(r.slash, g.Choice(r.auto, r.position))),
		)},
		"offset-path":     {Rule: r.motionPath, Initial: "none", Specified: readers.MotionPath, Computed: ComputeMotionPath, Independent: true},
		"offset-distance": {Rule: r.lengthPercentage, Initial: "0px", Independent: true},
		"offset-position": {Rule: r.motionPosition, Initial: "normal", Computed: ComputeMotionPosition, Independent: true},
		"offset-anchor":   {Rule: g.Choice(r.auto, r.position), Initial: "auto", Computed: ComputeMotionPosition, Independent: true},
		"offset-rotate":   {Rule: r.motionRotation, Initial: "auto", Computed: ComputeMotionRotation, Independent: true},

		// Transitions and animations.
		"transition": {Rule: g.CommaList(
			g.Choice(
				r.none,
				g.AnyOf(
					g.Choice(g.Omit(g.Keyword("all")), r.transitionName), r.nonnegativeTime,
					g.Choice(g.Omit(g.Keyword("ease")), r.easing), r.time,
					g.Choice(g.Omit(r.normal), g.Keyword("allow-discrete")),
				),
			),
		)},
		"transition-property":                                  {Rule: g.Choice(r.none, g.CommaList(g.Choice(g.Keyword("all"), r.named))), Initial: "all"},
		"transition-duration":                                  {Rule: g.CommaList(r.nonnegativeTime), Initial: "0s", Computed: ComputeTimes, Numbers: positiveTime},
		"transition-delay animation-delay":                     {Rule: g.CommaList(r.time), Initial: "0s", Computed: ComputeTimes, Numbers: time},
		"transition-timing-function animation-timing-function": {Rule: g.CommaList(r.easing), Initial: "ease", Computed: ComputeEasing},
		"transition-behavior":                                  {Rule: g.CommaList(g.Keywords("normal", "allow-discrete")), Initial: "normal"},
		"view-transition-name":                                 {Rule: g.Choice(r.none, g.Keyword("match-element"), r.customIdent), Initial: "none"},
		"view-transition-class":                                {Rule: g.Choice(r.none, g.OneOrMore(r.named)), Initial: "none"},
		"view-transition-scope":                                {Rule: g.Keywords("none", "all"), Initial: "none"},
		"view-transition-group":                                {Rule: g.Choice(g.Keywords("normal", "nearest", "contain"), r.customIdent), Initial: "normal"},

		"animation":                 {Rule: r.animation, Specified: readers.Shorthand("animation")},
		"animation-name":            {Rule: g.CommaList(r.animationName), Initial: "none"},
		"animation-duration":        {Rule: g.CommaList(r.animationDuration), Initial: "0s", Computed: ComputeTimes, First: "auto", Numbers: positiveTime},
		"animation-iteration-count": {Rule: g.CommaList(r.animationCount), Initial: "1", Numbers: positiveNumber},
		"animation-direction":       {Rule: g.CommaList(r.animationDirection), Initial: "normal"},
		"animation-fill-mode":       {Rule: g.CommaList(r.animationFill), Initial: "none"},
		"animation-play-state":      {Rule: g.CommaList(r.animationState), Initial: "running"},
		"animation-composition":     {Rule: g.CommaList(g.Keywords("replace", "add", "accumulate")), Initial: "replace"},

		"animation-timeline": {Rule: r.animationTimeline, Initial: "auto"},
		"animation-range-start": {
			Rule:      g.CommaList(r.rangeBoundary),
			Initial:   "normal",
			Specified: func(v string) string { return readers.RangeOffsets(v, "0%") },
		},
		"animation-range-end": {
			Rule:      g.CommaList(r.rangeBoundary),
			Initial:   "normal",
			Specified: func(v string) string { return readers.RangeOffsets(v, "100%") },
		},
		"animation-range": {Rule: g.CommaList(g.Sequence(r.rangeBoundary, g.Optional(r.rangeBoundary)))},
		"scroll-timeline": {Rule: g.CommaList(g.Sequence(g.Choice(r.none, r.dashedIdent), g.Optional(r.timelineAxis)))},
		"view-timeline":   {Rule: g.CommaList(g.Sequence(g.Choice(r.none, r.dashedIdent), g.Optional(g.AnyOf(r.timelineAxis, r.timelineInset))))},
		"scroll-timeline-name view-timeline-name": {Rule: g.CommaList(g.Choice(r.none, r.dashedIdent)), Initial: "none"},
		"scroll-timeline-axis view-timeline-axis": {Rule: g.CommaList(r.timelineAxis), Initial: "block"},
		"view-timeline-inset":                     {Rule: g.CommaList(r.timelineInset), Initial: "auto"},
		"timeline-scope":                          {Rule: r.scope, Initial: "none"},
	}
	properties := make(map[string]Definition, len(groups))
	for names, p := range groups {
		if p.First == "" {
			p.First = p.Initial
		}
		for _, name := range strings.Fields(names) {
			if _, exists := properties[name]; exists {
				panic("duplicate property: " + name)
			}
			properties[name] = p
		}
	}
	return properties, r.descriptors()
}
