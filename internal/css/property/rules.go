package property

import (
	"strings"

	g "github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// grammarRules collects the shared parts of property and descriptor rules.
// The fields are populated once in dependency order.
type grammarRules struct {
	animation, animationTimeline, animationName, animationDuration    *g.Rule
	animationCount, animationDirection, animationFill, animationState *g.Rule

	auto, normal, none, comma, slash                                           *g.Rule
	center, safe, lineBoundary, atPosition, horizontalPosition                 *g.Rule
	intrinsicSize, emphasisStyle, fontFeatures, fontVariations, familyListName *g.Rule
	outlineStyle, alignedSide, autoSpacing, paletteMix, fitBox                 *g.Rule
	maxBox, scope, tabSize, userSelect                                         *g.Rule
	insetShape, rectShape, xywhShape                                           *g.Rule

	anchorMath, anchorSizeMath, angle, tiltAngle, anglePercentage      *g.Rule
	angleZero, calcSize, changing, color, colorSchemes, commands       *g.Rule
	containerIdent, counterStyle, customIdent, dashedIdent, familyName *g.Rule
	familyString, nonnegativeFlex, imageSet, integer, negativeInteger  *g.Rule
	nonnegativeInteger, positiveInteger, digitCount, keyframes         *g.Rule
	languageTag, length, nonnegativeLength, lengthPercentage           *g.Rule
	lineName, lineNames, linearEasing                                  *g.Rule
	named, number, unitNumber, nonnegativeNumber, weightNumber         *g.Rule
	numberPercentage, otherImage, percentage, boundedPercent           *g.Rule
	nonnegativePercentage, nonnegativeResolution, share, stepCount     *g.Rule
	multipleSteps, quotedString, subgridNames, tag, time               *g.Rule
	nonnegativeTime, transitionName, unitSize, url, zeroAngle          *g.Rule

	anchorSize, anchorSizeFunction, anchorFunction                   *g.Rule
	timelineAxis, timelineInset, rangeBoundary, wrapping             *g.Rule
	size                                                             *g.Rule
	autoTrackList                                                    *g.Rule
	edge, columns, lineWidth, lineStyle, columnRule                  *g.Rule
	marker                                                           *g.Rule
	basis, sizing, widthValue, marginValue                           *g.Rule
	insetValue                                                       *g.Rule
	border, shadow, textShadow, alpha                                *g.Rule
	sideX, sideY, position, interpolation                            *g.Rule
	filter, image                                                    *g.Rule
	bgImage                                                          *g.Rule
	easing                                                           *g.Rule
	transformFunction                                                *g.Rule
	baseline, alignContent                                           *g.Rule
	justifyContent, alignSelf, justifySelf, alignItems, justifyItems *g.Rule
	gap, gridLine                                                    *g.Rule
	family, fontSize, faceWeight, fontFormat, fontTech, pageSize     *g.Rule
	fontWeight, lineHeight, caps, ligatures, numerals                *g.Rule
	eastAsian, alternates                                            *g.Rule
	listType, symbol, decoration, thickness, overflow, counter       *g.Rule
	contentItem                                                      *g.Rule
	trackBreadth, templateTracks, gridTemplate                       *g.Rule
	autoFlow                                                         *g.Rule
	radius, basicShape, motionPath, motionPosition                   *g.Rule
	motionRotation, motionTrack                                      *g.Rule
	spacingTrim, touchPan, textEdge, blend                           *g.Rule
}

func newGrammarRules(readers Readers) *grammarRules {
	r := &grammarRules{}
	// Anchor fallbacks and nested images refer back to their enclosing rule.
	r.anchorFunction = new(g.Rule)
	r.anchorSizeFunction = new(g.Rule)
	r.bgImage = new(g.Rule)
	r.image = new(g.Rule)
	r.values(readers)
	r.commonRules()
	r.anchorRules()
	r.timelineRules()
	r.fixedTrackRules()
	r.borderRules()
	r.sizingRules()
	r.shadowRules()
	r.imageRules()
	r.timingRules()
	r.transformRules()
	r.alignmentRules()
	r.fontRules()
	r.listRules()
	r.trackRules()
	r.shapeRules()
	r.textRules()
	return r
}

func (r *grammarRules) commonRules() {
	r.auto = g.Keyword("auto")
	r.normal = g.Keyword("normal")
	r.none = g.Keyword("none")
	r.comma = g.Keyword(",")
	r.slash = g.Keyword("/")
	r.center = g.Keyword("center")
	r.safe = g.Optional(g.Keywords("unsafe", "safe"))
	r.lineBoundary = g.Optional(r.lineNames)
	r.horizontalPosition = g.Choice(g.Keyword("left"), r.center, g.Keyword("right"), r.lengthPercentage)
	r.intrinsicSize = g.Sequence(g.Optional(r.auto), g.Choice(r.none, r.nonnegativeLength))
	r.outlineStyle = g.Keywords("auto", "none", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset")
	r.alignedSide = g.Sequence(r.safe, g.Keywords("left", "right"))
	r.scope = g.Choice(r.none, g.Keyword("all"), g.CommaList(r.dashedIdent))
	r.pageSize = g.Keywords("a5", "a4", "a3", "b5", "b4", "jis-b5", "jis-b4", "letter", "legal", "ledger")
	r.tabSize = g.Choice(r.nonnegativeNumber, r.nonnegativeLength)
	r.userSelect = g.Keywords("auto", "text", "none", "contain", "all")
}

var colourFunctions = []string{"rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color", "color-mix", "light-dark", "contrast-color", "device-cmyk", "alpha"}

var genericFamilies = []string{"serif", "sans-serif", "cursive", "fantasy", "monospace", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "math", "emoji", "fangsong"}

func tidyScale(s string) string {
	v := syntax.SplitValues(s, false)
	if len(v) == 3 && v[2] == "1" {
		v = v[:2]
	}
	if len(v) == 2 {
		v = g.ShortSides(v)
	}
	return strings.Join(v, " ")
}

func tidyTranslate(s string) string {
	v := syntax.SplitValues(s, false)
	if len(v) == 3 && v[2] == "0px" {
		v = v[:2]
	}
	if len(v) == 2 && v[1] == "0px" {
		v = v[:1]
	}
	return strings.Join(v, " ")
}

func tidyRotate(s string) string {
	v := syntax.SplitValues(s, false)
	if len(v) != 4 {
		return s
	}
	for i, axis := range []string{"x ", "y ", ""} {
		x, err := value.Number(v[i])
		if err != nil || x == 0 || v[(i+1)%3] != "0" || v[(i+2)%3] != "0" {
			continue
		}
		if x > 0 {
			return axis + v[3]
		}
		if angle, negative := strings.CutPrefix(v[3], "-"); negative {
			return axis + angle
		}
		return axis + "-" + v[3]
	}
	return s
}

func tidyRadius(s string) string {
	if across, down, ok := strings.Cut(s, " / "); ok && across == down {
		return across
	}
	return s
}

func TidyPair(s string) string {
	if n := len(s) / 2; len(s)%2 == 1 && s[n] == ' ' && s[:n] == s[n+1:] {
		return s[:n]
	}
	return s
}

// tidyLines leaves out the grid lines that follow from the ones before.
func tidyLines(s string) string {
	v := strings.Split(s, " / ")
	for n := len(v) - 1; n > 0; n-- {
		from := v[max(n-2, 0)]
		if !syntax.CustomIdent(from) {
			from = "auto"
		}
		// Two ways of writing a name are one name.
		if a, _ := syntax.Identifier(v[n]); v[n] != from && !(syntax.CustomIdent(v[n]) && syntax.CustomIdent(from) && a == identName(from)) {
			break
		}
		v = v[:n]
	}
	return strings.Join(v, " / ")
}

func identName(s string) string {
	name, _ := syntax.Identifier(s)
	return name
}

// TidyHyphenLimits omits a repeated suffix limit and default side limits.
func TidyHyphenLimits(s string) string {
	fields := syntax.SplitValues(s, false)
	if len(fields) == 3 && fields[1] == fields[2] {
		fields = fields[:2]
	}
	if len(fields) == 2 && fields[1] == "auto" {
		fields = fields[:1]
	}
	return strings.Join(fields, " ")
}
