package style

import (
	"cmp"
	"image/color"
	"maps"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/background"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/style/transform"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// appliedValues holds the inputs shared by all declarations and the results
// that must survive until the last declaration has been applied.
type appliedValues struct {
	c, parent  *Computed
	browser    Computed
	root       float64
	content    string
	individual [3]*Transform // translate, rotate and scale
}

func (a *resolver) applyValue(values *appliedValues, d cascade.Declaration, raw string, sizing bool) {
	c, parent, root := values.c, values.parent, values.root
	// Only what math gives can be past the limits, and is brought within them.
	clamp := strings.Contains(raw, "(")
	var ok bool
	written := raw // before its ems are made pixels
	// Math containing anchor queries needs the laid-out anchor.
	query := strings.Contains(raw, "anchor(") || strings.Contains(raw, "anchor-size(")
	if !query || strings.Contains(raw, "sibling-") {
		if raw, ok = a.numbersFor(c, parent, root, d.Name, raw, d.Sheet); !ok {
			return
		}
	}
	if clamp && (d.Name == "orphans" || d.Name == "widows" || d.Name == "column-count") {
		if x, err := value.Number(raw); err == nil && x < 1 {
			raw = "1"
		}
	}
	if clamp && strings.HasPrefix(d.Name, "grid-") && strings.Contains(raw, "span") {
		raw = grid.WholeSpans(raw)
	}
	if angle, found := strings.CutPrefix(raw, "oblique "); found && clamp && d.Name == "font-style" {
		if x, ok := value.Degrees(angle); ok {
			raw = "oblique " + value.FormatNumber(max(-90, min(90, x))) + "deg"
		}
	}
	d.Name = c.overflowAxis(d.Name)

	a.recordTimeline(c, d)
	if strings.HasPrefix(d.Name, "scroll-") {
		if clamp && strings.HasPrefix(d.Name, "scroll-padding") && strings.Contains(raw, "-") {
			// No side can be less than nothing, as a sum may come to.
			raw = negativeSides.ReplaceAllString(raw, "${1}0px")
		}
		list := c.scrollSides(d.Name, raw)
		if list == nil {
			list = []parser.Declaration{{Name: d.Name, Value: raw}}
		}
		for _, side := range list {
			if c.declared != nil {
				c.declared.add(side.Name, side.Value)
			}
			c.scrollProperty(side.Name, side.Value, parent, root)
		}
		return
	}
	if c.declared != nil {
		kept := raw
		if clamp && strings.HasSuffix(d.Name, "-timing-function") {
			// What a sum in an easing gives is brought within its own limits.
			kept = anim.UsedEasing(raw, true, 0)
		}
		c.declared.add(d.Name, kept)
	}
	rtl := c.RTL
	if d.Name == "float" || d.Name == "clear" {
		rtl = c.blockRTL
	}
	if rtl && !(c.Sideways && c.UprightText && !c.SidewaysMode) {
		d.Name, raw = turned(d.Name, raw)
	}
	if c.Sideways {
		d.Name, raw = c.verticalProperty(d.Name, raw)
	}
	if parent != nil && strings.EqualFold(raw, "inherit") {
		switch d.Name {
		case "translate":
			raw = cmp.Or(parent.Translate, "none")
		case "rotate":
			raw = cmp.Or(parent.Rotate, "none")
		case "scale":
			raw = cmp.Or(parent.Scale, "none")
		default:
			if properties[d.Name].SVGInitial != "" {
				raw = parent.computedLine(d.Name)
			}
		}
	}
	if parent != nil && parent.Anchor != nil && strings.EqualFold(raw, "inherit") && (parent.Anchor.QueriesProperty(d.Name) || len(parent.Anchor.Tries) > 0 && tryProperty(d.Name)) {
		c.setAnchorQuery(d.Name, "inherit", root, nil)
	}

	if c.wide(d.Name, raw, parent, &values.browser) {
		return
	}
	if d.Name == "color" && strings.EqualFold(raw, "initial") {
		// The first colour of text is that of text on the canvas.
		c.Colour, _ = colour.System("canvastext", c.Dark)
		c.specifiedColour = colour.LegacyText(color.NRGBA(c.Colour))
		return
	}
	if strings.EqualFold(raw, "inherit") || strings.EqualFold(raw, "unset") || d.Name == "color" && strings.EqualFold(raw, "currentcolor") {
		values.inherit(d.Name, raw)
		return
	}
	if d.Name == "font-family" {
		raw, _ = a.specifiedFont(d.Name, raw)
		if raw != "" {
			apply(c, d.Name, raw, root)
		}
		return
	}
	if c.setGlyphs(a, d.Name, raw) {
		return
	}
	if d.Name == "font-weight" && parent != nil {
		raw = relativeWeight(syntax.ASCIILower(raw), parent.Weight)
		if x, err := value.Number(raw); err == nil && clamp {
			raw = value.FormatNumber(max(1, min(1000, x)))
		}
	}
	if d.Name == "font-variation-settings" {
		if _, ok := typography.VariationSettings(raw); ok {
			c.Settings = raw
		}
		return
	}
	v := syntax.ASCIILower(raw)
	if sizing {
		// Relative keywords step through the same scale as absolute keywords.
		if n := int(parent.sizeKeyword); n > 0 {
			if v == "larger" && n < len(sizeKeywords) {
				v = sizeKeywords[n]
			} else if v == "smaller" && n > 1 {
				v = sizeKeywords[n-2]
			}
		}
		if x, ok := fontSize(v, parent.Size, root, c.viewport); ok {
			c.Size = FontSizes.Clamp(x)
			// A size measured by the parent's is as fixed as the parent's. One in
			// rem is measured by the root's, so it is fixed.
			relative := fontRelative(written, false) || strings.Contains(written, "%") || v == "smaller" || v == "larger"
			c.sizeKeyword = fontKeyword(v)
			c.sizeFixed = c.sizeKeyword == 0 && (!relative || parent.sizeFixed)
		}
		return
	}
	a.applyProperty(values, d, raw, v, query)
}

func (a *resolver) recordTimeline(c *Computed, d cascade.Declaration) {
	if a.scopes != nil && c.declared != nil {
		switch d.Name {
		case "scroll-timeline", "scroll-timeline-name", "view-timeline", "view-timeline-name", "animation", "animation-timeline":
			kind, _, _ := strings.Cut(d.Name, "-")
			if c.timelineTrees == nil {
				c.timelineTrees = map[string][]*html.Node{}
			}
			trees := []*html.Node{}
			for tree := a.anchorTree(d.Sheet); tree != nil; tree = a.scopes[tree.Parent] {
				trees = append(trees, tree)
				if kind != "animation" || tree.Parent == nil {
					break
				}
			}
			c.timelineTrees[kind] = trees
		}
	}
}

func (values *appliedValues) inherit(name, raw string) {
	c, parent, root := values.c, values.parent, values.root
	switch name {
	case "box-sizing":
		c.BorderBox = strings.EqualFold(raw, "inherit") && parent != nil && parent.BorderBox
	case "tab-size":
		c.TabSize, c.TabLength = parent.TabSize, parent.TabLength
	case "quotes":
		c.Quotes = parent.Quotes
	case "content":
		values.content, c.Content, c.Picture, c.Drawn = "", "", ImageSource{}, nil
		if strings.EqualFold(raw, "inherit") {
			values.content, c.Content, c.Picture, c.Drawn = parent.Content, parent.Content, parent.Picture, parent.Drawn
		}
	case "font-size":
		c.Size, c.sizeKeyword, c.sizeFixed = parent.Size, parent.sizeKeyword, parent.sizeFixed
	case "font-family":
		c.Families, c.Mono = parent.Families, parent.Mono
	case "font-weight":
		c.Weight, c.exactWeight, c.Bold = parent.Weight, parent.exactWeight, parent.Bold
	case "float":
		c.Float = ""
		if strings.EqualFold(raw, "inherit") {
			c.Float = parent.Float
		}
	case "text-decoration", "text-decoration-line":
		c.Underline, c.Overline, c.LineThrough = false, false, false
		if name == "text-decoration" {
			c.thickness, c.lineStyle, c.lineColour = Thickness{}, "", ""
		}
	case "-webkit-font-smoothing":
		c.Smoothing = parent.Smoothing
	case "font-kerning":
		c.Kerning = parent.Kerning
	case "text-shadow":
		c.TextShadows = parent.TextShadows
	case "-webkit-text-stroke-color":
		c.TextStrokeColour = parent.TextStrokeColour
	case "-webkit-text-stroke-width":
		c.TextStrokeWidth = parent.TextStrokeWidth
	case "-webkit-text-fill-color":
		c.TextFill = parent.TextFill
	case "font-style":
		c.Italic, c.slope, c.oblique = parent.Italic, parent.slope, parent.oblique
	case "font-variation-settings":
		c.Settings = parent.Settings
	case "fill", "stroke":
		if parent == nil || !strings.EqualFold(raw, "inherit") {
			break
		}
		if name == "stroke" {
			c.SVGStroke = parent.SVGStroke
		} else {
			c.SVGFill = parent.SVGFill
		}
	case "color":
		c.Colour, c.writtenColour, c.specifiedColour, c.spacedColour = parent.Colour, parent.writtenColour, "", parent.spacedColour
		if strings.EqualFold(raw, "currentcolor") {
			c.specifiedColour = "currentcolor"
		}
	case "background-color":
		c.Background, c.writtenBackground, c.currentBackground = color.RGBA{}, color.NRGBA{}, ""
		if strings.EqualFold(raw, "inherit") {
			c.Background, c.writtenBackground, c.currentBackground, c.spacedBackground = parent.Background, parent.writtenBackground, parent.currentBackground, parent.spacedBackground
		}
	default:
		if strings.EqualFold(raw, "inherit") && parent != nil && c.inheritBorder(name, parent) {
			break
		}
		if !c.copyGlyphs(name, parent) {
			apply(c, name, syntax.ASCIILower(raw), root)
		}
	}
}

func (a *resolver) applyProperty(values *appliedValues, d cascade.Declaration, raw, v string, query bool) {
	c, root := values.c, values.root
	switch d.Name {
	case "position-try", "position-try-fallbacks", "position-try-order":
		c.positionTry(d.Name, raw, root, a, a.anchorTree(d.Sheet))
	case "anchor-name", "anchor-scope", "position-anchor", "position-area", "position-visibility":
		c.anchorProperty(d.Name, raw, root, a.anchorTree(d.Sheet))
	case "container-name":
		c.ContainerNames = containerNames(raw)
	case "container-type":
		c.containerType(v)
	case "container":
		names, kind, _ := strings.Cut(raw, "/")
		c.ContainerNames = containerNames(names)
		c.containerType(cmp.Or(strings.TrimSpace(syntax.ASCIILower(kind)), "normal"))
	case "opacity":
		if alpha, ok := transform.ScaleFactor(v); ok {
			// Zero opacity still participates in pointer hit testing.
			c.Fade = 1 - max(0, min(1, alpha))
		}
	case "fill", "stroke":
		if strings.HasPrefix(v, "url(") && localPaint(raw) {
			v = raw // Fragment identifiers are case sensitive.
		} else if _, ok := Colour(v); !ok && v != "none" && v != "currentcolor" {
			return
		} else if ink, system := colour.System(v, c.Dark); system {
			// A system colour is the colour it has in this element's scheme.
			v = colour.LegacyText(color.NRGBA(ink))
		}
		if d.Name == "stroke" {
			c.SVGStroke = v
		} else {
			c.SVGFill = v
		}
	case "zoom", "x", "y", "mask-type", "stroke-width", "stroke-dasharray", "stroke-dashoffset", "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-opacity", "fill-opacity", "vector-effect":
		if v, ok := c.svgLine(d.Name, v, root); ok {
			line := maps.Clone(c.SVGLine)
			if line == nil {
				line = map[string]string{}
			}
			line[d.Name] = v
			c.SVGLine = line
		}
	case "offset", "offset-path", "offset-distance", "offset-position", "offset-anchor", "offset-rotate":
		c.offsetProperty(d.Name, raw, root)
	case "translate":
		if t, ok := c.transforms(root).Translate(v); ok {
			values.individual[0], c.Translate = t, v
		}
	case "rotate":
		if t, text, ok := c.transforms(root).Rotate(v); ok {
			values.individual[1], c.Rotate = t, text
		}
	case "scale":
		if t, ok := c.transforms(root).Scale(v); ok {
			values.individual[2], c.Scale = t, v
		}
	case "will-change":
		c.WillChange = raw // a name keeps its case
	case "list-style", "list-style-type", "list-style-image":
		apply(c, d.Name, raw, root)
		if d.Name != "list-style-type" {
			c.ListImage.Sheet = d.Sheet
		}
		if d.Name != "list-style-image" {
			c.listTree = a.anchorTree(d.Sheet)
		}
	case "text-overflow", "line-clamp", "block-ellipsis", "text-emphasis", "text-emphasis-style":
		apply(c, d.Name, raw, root) // the text that ends the last line keeps its case
	case "counter-reset", "counter-increment", "counter-set":
		apply(c, d.Name, raw, root) // a marker's text and a counter's name keep their case
	case "quotes":
		if v == "match-parent" {
			c.Quotes = v
		} else if v == "auto" || v == "initial" {
			c.Quotes = ""
		} else if _, ok := quotePairs(raw); ok || v == "none" {
			c.Quotes = raw
		}
	case "hyphenate-limit-chars":
		fields := syntax.SplitValues(v, false)
		if len(fields) > 3 {
			return
		}
		var limits [3]int
		for i, field := range fields {
			if field != "auto" && field != "initial" {
				n, err := value.WholeNumber(field)
				if err != nil || n < 1 {
					return
				}
				limits[i] = n
			}
		}
		if len(fields) == 2 {
			limits[2] = limits[1]
		}
		c.HyphenLimits = limits
	case "hyphenate-character", "-webkit-hyphenate-character":
		if v == "auto" || v == "initial" {
			c.HyphenMark = ""
		} else if raw != "" && strings.ContainsRune("\"'", rune(raw[0])) {
			if text, rest, ok := syntax.Quoted(raw); ok && rest == "" {
				c.HyphenMark = syntax.StringText(text)
			}
		}
	case "content":
		// A counter written wrongly leaves the content as it was.
		if strings.Contains(v, "counter") {
			// One declaration is met at each element it applies to,
			// and may be long.
			ok, known := a.counterContent[raw]
			if !known {
				_, ok = Specified("content", raw)
				if a.counterContent == nil {
					a.counterContent = make(map[string]bool)
				}
				a.counterContent[raw] = ok
			}
			if !ok {
				return
			}
		}
		values.content = raw
		c.Content, c.Picture, c.Drawn = raw, ImageSource{Sheet: d.Sheet}, nil
		if strings.HasSuffix(v, ")") {
			if im := c.shapeImage(raw, d.Sheet, root); im != nil {
				c.Drawn = im.Gradient
			}
		}
		if strings.HasPrefix(v, "image-set(") || strings.HasPrefix(v, "-webkit-image-set(") {
			c.Picture.Set(raw)
		} else {
			c.Picture.Src = background.Linked(raw)
		}
	case "clip-path", "shape-outside":
		if im := c.shapeImage(raw, d.Sheet, root); d.Name == "shape-outside" && im != nil {
			c.ShapeOutside, c.ShapeImage = nil, im
			return
		}
		was := c.ClipPath
		apply(c, d.Name, raw, root) // The commands in a path keep their case.
		if c.ClipPath != was && c.ClipPath != nil && c.ClipPath.File.Src != "" {
			c.ClipPath.File.Sheet = d.Sheet
		}
	case "filter":
		if ref, ok := syntax.Address(raw); ok && strings.Contains(ref, "#") {
			c.Filters = []paint.Filter{{Reference: ref, Sheet: d.Sheet}}
		} else if list, ok := c.filters(v, root); ok {
			c.Filters = list
		}
	case "backdrop-filter":
		if v == "none" || v == "initial" || v == "unset" {
			c.Backdrop = nil
		} else if ref, ok := syntax.Address(raw); ok && strings.HasPrefix(ref, "#") {
			c.Backdrop = &paint.Backdrop{Filters: []paint.Filter{{Reference: ref}}}
		} else if list, ok := c.filters(v, root); ok {
			c.Backdrop = &paint.Backdrop{Filters: list}
		}
	case "border-image", "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat":
		c.borderImage(d.Name, raw, d.Sheet, root)
	case "background-position-x":
		c.applyBackgroundAxis(0, raw, root)
	case "background-position-y":
		c.applyBackgroundAxis(1, raw, root)
	case "background-attachment", "background", "background-image", "background-position", "background-size", "background-repeat", "background-origin", "background-clip",
		"-webkit-background-size", "-webkit-background-origin", "-webkit-background-clip":
		c.applyBackground(strings.TrimPrefix(d.Name, "-webkit-"), raw, d.Sheet, root)
	default:
		if name := maskName(d.Name); name != "" {
			c.applyMask(name, raw, d.Sheet, root)
			return
		}
		if strings.HasPrefix(d.Name, "grid-") || d.Name == "grid" {
			v = grid.FoldKeywords(d.Name, raw) // the names of lines and areas keep their case
		}
		if (c.Anchor.Queries() || query || strings.Contains(v, "anchor-center")) && c.anchorProperty(d.Name, raw, root, a.anchorTree(d.Sheet)) {
			return
		}
		apply(c, d.Name, v, root)
	}
}
