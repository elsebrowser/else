package style

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// wide applies inherit, initial, unset and revert to the properties whose whole
// value is a copy of another style's.
func (c *Computed) wide(name, value string, parent, before *Computed) bool {
	var from *Computed
	switch syntax.ASCIILower(value) {
	case "inherit":
		from = parent
	case "revert":
		from = before // the browser's own style
	case "initial", "unset":
		from = &Computed{Inherited: Initial(), FlexStyle: FlexStyle{Shrink: 1}, Outline: Outline{Width: 3}}
	}
	if from == nil {
		return false
	}
	name = cascade.PhysicalName(standardName(name))
	if strings.HasPrefix(name, "border-image") {
		c.copyBorderImage(name, from.BorderImage)
		return true
	}
	if strings.HasPrefix(name, "border-") && (value == "initial" || value == "unset") {
		for i := range from.Borders {
			from.Borders[i].SpecifiedWidth = 3
		}
	}
	if strings.HasPrefix(name, "border-") && c.inheritBorder(name, from) {
		return true
	}
	if from == before || strings.EqualFold(value, "initial") && slices.Contains([]string{"font-size", "font-weight", "font-style"}, name) {
		switch name {
		case "font-size":
			c.Size, c.sizeKeyword, c.sizeFixed = from.Size, from.sizeKeyword, from.sizeFixed
			return true
		case "font-weight":
			c.Weight, c.exactWeight, c.Bold = from.Weight, from.exactWeight, from.Bold
			return true
		case "font-style":
			c.Italic, c.slope, c.oblique = from.Italic, from.slope, from.oblique
			return true
		case "color":
			c.Colour, c.writtenColour, c.specifiedColour, c.spacedColour = from.Colour, from.writtenColour, from.specifiedColour, from.spacedColour
			return true
		case "background-color":
			c.Background, c.writtenBackground, c.currentBackground, c.spacedBackground = from.Background, from.writtenBackground, from.currentBackground, from.spacedBackground
			return true
		}
	}
	if strings.HasPrefix(name, "list-style") {
		if strings.EqualFold(value, "unset") {
			from = parent // it is inherited
		}
		if name != "list-style-position" && name != "list-style-image" {
			c.ListStyle, c.listTree = from.ListStyle, from.listTree
		}
		if name != "list-style-position" && name != "list-style-type" {
			c.ListImage = from.ListImage
		}
		if name != "list-style-image" && name != "list-style-type" {
			c.ListInside = from.ListInside
		}
		return true
	}
	inherited := from
	if strings.EqualFold(value, "unset") && parent != nil {
		inherited = parent
	}
	if name == "box-shadow" {
		c.Shadows = from.Shadows
		return true
	}
	if name == "table-layout" {
		c.TableFixed = from.TableFixed
		return true
	}
	if c.copyInherited(name, inherited) {
		return true
	}
	prop, side, _ := strings.Cut(name, "-")
	switch prop {
	case "margin", "padding":
		to, source := &c.Margin, from.Margin
		if prop == "padding" {
			to, source = &c.Padding, from.Padding
		}
		for _, i := range sides(side) {
			to[i] = source[i]
			to[i].Set = to[i].Set || from != before
		}
		return true
	case "border":
		if side == "radius" || strings.HasSuffix(side, "-radius") {
			c.copyCorners(name, from.Corners, from == before)
			return true
		}
		if side != "" && !slices.Contains([]string{"top", "right", "bottom", "left"}, side) {
			return false
		}
		for _, i := range sides(side) {
			c.Borders[i] = from.Borders[i]
		}
		return true
	}
	if mask := maskName(name); mask != "" {
		c.setMask(mask, from.Mask)
		return true
	}
	switch name {
	case "display":
		if from == before {
			c.copyDisplay(from)
		} else {
			c.setDisplay(displays[from.display])
		}
	case "display-visibility":
		c.Removed = from.Removed
	case "unicode-bidi":
		c.Bidi = from.Bidi
	case "filter":
		c.Filters = from.Filters
	case "background":
		c.Background, c.writtenBackground, c.currentBackground, c.Backgrounds, c.spacedBackground = from.Background, from.writtenBackground, from.currentBackground, from.Backgrounds, from.spacedBackground
	case "background-attachment":
		c.Backgrounds.Fixed = from.Backgrounds.Fixed
	case "opacity":
		c.Fade = from.Fade
	case "background-position-x", "background-position-y":
		axis := 0
		if name == "background-position-y" {
			axis = 1
		}
		var offsets []Length
		for _, pos := range from.Backgrounds.Positions {
			offsets = append(offsets, pos[axis])
		}
		if len(offsets) == 0 {
			origin, _ := c.parsePosition("0% 0%", c.Size)
			offsets = []Length{origin[axis]}
		}
		c.Backgrounds.SetAxis(axis, offsets)
		c.Backgrounds.Logical[axis] = from.Backgrounds.Logical[axis]
	case "background-image":
		c.Backgrounds.Images = from.Backgrounds.Images
	case "background-position":
		c.Backgrounds.Positions = from.Backgrounds.Positions
		c.Backgrounds.Logical = from.Backgrounds.Logical
	case "background-size", "-webkit-background-size":
		c.Backgrounds.Sizes = from.Backgrounds.Sizes
	case "background-repeat":
		c.Backgrounds.Repeats, c.Backgrounds.Fits = from.Backgrounds.Repeats, from.Backgrounds.Fits
	case "background-origin", "-webkit-background-origin":
		c.Backgrounds.Origins = from.Backgrounds.Origins
	case "background-clip", "-webkit-background-clip":
		c.Backgrounds.Clips = from.Backgrounds.Clips
	case "width":
		c.Width = from.Width
	case "block-step-size":
		c.BlockStep = from.BlockStep
	case "height":
		c.Height = from.Height
	case "max-width":
		c.MaxWidth = from.MaxWidth
	case "min-height":
		c.MinHeight = from.MinHeight
	case "max-height":
		c.MaxHeight = from.MaxHeight
	case "will-change":
		c.WillChange = from.WillChange
	case "position":
		c.Position = from.Position
	case "top", "inset-block-start":
		c.Top = from.Top
	case "right", "inset-inline-end":
		c.Right = from.Right
	case "bottom", "inset-block-end":
		c.Bottom = from.Bottom
	case "left", "inset-inline-start":
		c.Left = from.Left
	case "inset":
		c.Top, c.Right, c.Bottom, c.Left = from.Top, from.Right, from.Bottom, from.Left
	case "inset-block":
		c.Top, c.Bottom = from.Top, from.Bottom
	case "inset-inline":
		c.Left, c.Right = from.Left, from.Right
	case "object-position":
		c.ObjectPosition = from.ObjectPosition
	case "object-view-box":
		c.ViewBox = from.ViewBox
	case "shape-outside":
		c.ShapeOutside, c.ShapeImage = from.ShapeOutside, from.ShapeImage
	case "shape-margin":
		c.ShapeMargin = from.ShapeMargin
	case "shape-image-threshold":
		c.ShapeThreshold = from.ShapeThreshold
	case "clip-path":
		c.ClipPath = from.ClipPath
	case "transform-style":
		c.Preserve3D = from.Preserve3D
	case "backface-visibility":
		c.OneSided = from.OneSided
	case "perspective":
		c.Perspective = from.Perspective
	case "transform":
		c.Transform = from.list
	case "transform-origin":
		c.Origin, c.OriginZ = from.Origin, from.OriginZ
	case "perspective-origin":
		c.PerspectiveOrigin = from.PerspectiveOrigin
	case "clip":
		c.EmptyClip, c.ClipRect = from.EmptyClip, from.ClipRect
	case "text-indent":
		if syntax.ASCIILower(value) == "unset" && parent != nil {
			from = parent
		}
		c.TextIndent, c.IndentHanging, c.IndentEachLine = from.TextIndent, from.IndentHanging, from.IndentEachLine
	case "counter-reset", "counter-increment", "counter-set":
		i := slices.Index([]string{"counter-reset", "counter-increment", "counter-set"}, name)
		c.counters[i] = from.counters[i]
	case "text-decoration-inset":
		c.decorationInset = from.decorationInset
	case "text-decoration-thickness":
		c.thickness = from.thickness
	case "text-decoration-style":
		c.lineStyle = from.lineStyle
	case "text-decoration-color":
		c.lineColour = from.lineColour
	case "text-underline-offset":
		c.UnderlineOffset = inherited.UnderlineOffset
	case "text-decoration-skip-spaces":
		c.SkipSpaces = inherited.SkipSpaces
	case "text-decoration-skip-ink":
		c.SkipInk = inherited.SkipInk
	case "mix-blend-mode":
		c.Blend = from.Blend
	case "user-select", "-webkit-user-select":
		c.UserSelect = from.UserSelect
	case "field-sizing":
		c.FieldContent = from.FieldContent
	case "scrollbar-width":
		c.ScrollbarWidth = from.ScrollbarWidth
	case "resize":
		c.Resize = from.Resize
	case "text-box":
		c.TrimStart, c.TrimEnd, c.TextEdge = from.TrimStart, from.TrimEnd, from.TextEdge
	case "text-box-trim":
		c.TrimStart, c.TrimEnd = from.TrimStart, from.TrimEnd
	case "text-box-edge":
		c.TextEdge = inherited.TextEdge
	case "text-underline-position":
		c.UnderlineFrom = inherited.UnderlineFrom
	case "ruby-position":
		c.RubyUnder = inherited.RubyUnder
	case "text-combine-upright":
		c.Combine = inherited.Combine
	case "text-orientation":
		c.SidewaysText, c.UprightText = inherited.SidewaysText, inherited.UprightText
	case "writing-mode":
		c.SidewaysMode = inherited.SidewaysMode
		c.Sideways = inherited.Sideways
		c.VerticalRL, c.BottomUp = inherited.VerticalRL, inherited.BottomUp
	case "container-name":
		c.ContainerNames = from.ContainerNames
	case "container-type":
		c.AnchorContainer = from.AnchorContainer
		c.SizeContainer, c.BlockContainer, c.StateContainer = from.SizeContainer, from.BlockContainer, from.StateContainer
	case "reading-flow":
		c.readingFlow = from.readingFlow
	case "contain":
		c.Contain = from.Contain
	case "content-visibility":
		c.Visibility = from.Visibility
	case "contain-intrinsic-width":
		c.IntrinsicWidth, c.RememberWidth = from.IntrinsicWidth, from.RememberWidth
	case "contain-intrinsic-height":
		c.IntrinsicHeight, c.RememberHeight = from.IntrinsicHeight, from.RememberHeight
	case "contain-intrinsic-size":
		c.IntrinsicWidth, c.RememberWidth = from.IntrinsicWidth, from.RememberWidth
		c.IntrinsicHeight, c.RememberHeight = from.IntrinsicHeight, from.RememberHeight
	case "reading-order":
		c.readingOrder = from.readingOrder
	case "z-index":
		c.ZIndex, c.ZSet = from.ZIndex, from.ZSet
	case "min-width":
		c.MinWidth = from.MinWidth
	case "line-clamp", "-webkit-line-clamp":
		c.LineClamp, c.ClampAny, c.ClampAuto = from.LineClamp, from.ClampAny, from.ClampAuto
		if name == "line-clamp" {
			c.ClampText, c.ClampBare = from.ClampText, from.ClampBare
		}
	case "text-overflow":
		c.Ellipsis = from.Ellipsis
	case "overflow":
		c.ClipX, c.hardX, c.ScrollX = from.ClipX, from.hardX, from.ScrollX
		c.AlwaysBarX = from.AlwaysBarX
		c.ClipY, c.hardY, c.ScrollY = from.ClipY, from.hardY, from.ScrollY
		c.AlwaysBarY = from.AlwaysBarY
		c.Spills = from.Spills || from != parent && from != before
	case "overflow-clip-margin":
		c.ClipMargin, c.ClipEdge = from.ClipMargin, from.ClipEdge
	case "overflow-x":
		c.ClipX, c.hardX, c.ScrollX = from.ClipX, from.hardX, from.ScrollX
		c.AlwaysBarX = from.AlwaysBarX
	case "overflow-y":
		c.ClipY, c.hardY, c.ScrollY = from.ClipY, from.hardY, from.ScrollY
		c.AlwaysBarY = from.AlwaysBarY
	case "clear":
		c.Clear = from.Clear
	case "dominant-baseline":
		c.DominantBaseline = inherited.DominantBaseline
	case "alignment-baseline":
		c.Vertical = from.Vertical
	case "initial-letter":
		c.InitialSize, c.InitialSink = from.InitialSize, from.InitialSink
	case "baseline-source":
		c.BaselineSource = from.BaselineSource
	case "vertical-align":
		c.Vertical, c.BaselineSource = from.Vertical, from.BaselineSource
		fallthrough
	case "baseline-shift":
		c.BaselineShift, c.Raise = from.BaselineShift, from.Raise
	case "aspect-ratio":
		c.AspectRatio, c.AutoRatio = from.AspectRatio, from.AutoRatio
	case "row-gap", "grid-row-gap":
		c.RowGap = from.RowGap
	case "column-gap", "grid-column-gap":
		c.ColumnGap = from.ColumnGap
	case "gap", "grid-gap":
		c.RowGap, c.ColumnGap = from.RowGap, from.ColumnGap
	case "column-count":
		c.ColumnCount = from.ColumnCount
	case "column-width":
		c.ColumnWidth = from.ColumnWidth
	case "column-fill":
		c.FillAuto = from.FillAuto
	case "column-height":
		c.ColumnHeight = from.ColumnHeight
	case "column-wrap":
		c.ColumnWrap = from.ColumnWrap
	case "column-span":
		c.SpanAll = from.SpanAll
	case "accent-color":
		if value == "unset" {
			from = parent
		}
		c.accent = from.accent
	case "outline":
		offset, inset := c.Outline.Offset, c.Outline.Inset
		c.Outline = from.Outline
		c.Outline.Offset, c.Outline.Inset = offset, inset
	case "outline-offset":
		c.Outline.Offset, c.Outline.Inset = from.Outline.Offset, from.Outline.Inset
	case "outline-width":
		c.Outline.Width = from.Outline.Width
	case "outline-style":
		c.Outline.Style, c.Outline.Focus = from.Outline.Style, from.Outline.Focus
	case "outline-color":
		c.Outline.Current = from.Outline.Current
		c.Outline.Colour, c.Outline.written = from.Outline.Colour, from.Outline.written
	case "column-rule-width", "column-rule-style", "column-rule-color":
		dst, src := &c.ColumnRule, from.ColumnRule
		if src == (border{}) {
			src.SpecifiedWidth = 3
		}
		if *dst == (border{}) {
			dst.SpecifiedWidth = 3
		}
		switch name {
		case "column-rule-width":
			dst.SpecifiedWidth = src.SpecifiedWidth
		case "column-rule-style":
			dst.Style = src.Style
		case "column-rule-color":
			dst.Colour, dst.Written, dst.Explicit = src.Colour, src.Written, src.Explicit
		}
	case "column-rule":
		c.ColumnRule = from.ColumnRule
	case "break-before":
		c.BreakBefore = from.BreakBefore
	case "break-after":
		c.BreakAfter = from.BreakAfter
	case "break-inside":
		c.Unbroken = from.Unbroken
		c.AvoidPage = from.AvoidPage
	default:
		return c.FlexStyle.Copy(name, &from.FlexStyle, from == parent) || c.GridStyle.Copy(name, &from.GridStyle)
	}
	return true
}

func sides(name string) []int {
	switch name {
	case "top", "block-start":
		return []int{0}
	case "right", "inline-end":
		return []int{1}
	case "bottom", "block-end":
		return []int{2}
	case "left", "inline-start":
		return []int{3}
	case "block":
		return []int{0, 2}
	case "inline":
		return []int{1, 3}
	case "":
		return []int{0, 1, 2, 3}
	}
	return nil
}

// copyInherited copies one of the properties that are inherited, and reports
// whether the name is one it knows.
func (c *Computed) copyInherited(name string, from *Computed) bool {
	switch name {
	case "line-height":
		c.Line = from.Line
	case "text-emphasis", "text-emphasis-style":
		c.EmphasisMark, c.EmphasisStyle = from.EmphasisMark, from.EmphasisStyle
		if name == "text-emphasis" {
			c.EmphasisColour = from.EmphasisColour
		}
	case "text-emphasis-color":
		c.EmphasisColour = from.EmphasisColour
	case "text-emphasis-position":
		c.EmphasisUnder, c.EmphasisLeft = from.EmphasisUnder, from.EmphasisLeft
		c.emphasisPosition = from.emphasisPosition
	case "scrollbar-color":
		c.scrollbarColor = from.scrollbarColor
	case "tab-size":
		c.TabSize, c.TabLength = from.TabSize, from.TabLength
	case "letter-spacing":
		c.LetterSpacing = from.LetterSpacing
		c.relativeLetterSpacing = from.relativeLetterSpacing
	case "word-spacing":
		c.WordSpacing = from.WordSpacing
		c.relativeWordSpacing = from.relativeWordSpacing
	case "text-transform":
		c.TextTransform = from.TextTransform
	case "white-space":
		c.Space, c.NoWrap, c.BreakSpaces = from.Space, from.NoWrap, from.BreakSpaces
	case "text-align", "text-align-all":
		c.Align, c.markup = from.Align, from.markup
	case "direction":
		// chooseDirection has done it.
	case "text-justify":
		c.TextJustify = from.TextJustify
	case "text-align-last":
		c.AlignLast, c.matchLast = from.AlignLast, from.matchLast
	case "word-break":
		c.WordBreak = from.WordBreak
	case "overflow-wrap":
		c.OverflowWrap = from.OverflowWrap
	case "text-wrap":
		c.NoWrap, c.Balance, c.WrapStyle = from.NoWrap, from.Balance, from.WrapStyle
	case "text-wrap-mode":
		c.NoWrap = from.NoWrap
	case "text-wrap-style":
		c.Balance, c.WrapStyle = from.Balance, from.WrapStyle
	case "text-shadow":
		c.TextShadows = from.TextShadows
	case "line-break":
		c.LineBreak = from.LineBreak
	case "orphans":
		c.Orphans = from.Orphans
	case "widows":
		c.Widows = from.Widows
	case "hyphens":
		c.Hyphens = from.Hyphens
	case "hyphenate-limit-chars":
		c.HyphenLimits = from.HyphenLimits
	case "hyphenate-character", "-webkit-hyphenate-character":
		c.HyphenMark = from.HyphenMark
	case "text-autospace":
		c.Autospace = from.Autospace
	case "text-autospace-size":
		c.AutospaceSize = from.AutospaceSize
	case "text-spacing-trim":
		c.SpacingTrim = from.SpacingTrim
	case "text-spacing":
		c.SpacingTrim, c.Autospace = from.SpacingTrim, from.Autospace
	case "word-space-transform":
		c.WordSpace = from.WordSpace
	case "visibility":
		c.Invisible, c.Collapsed = from.Invisible, from.Collapsed
	case "cursor":
		c.Cursor = from.Cursor
	case "pointer-events":
		c.Untouchable, c.PointerOn = from.Untouchable, from.PointerOn
	case "border-collapse":
		c.CollapseBorders = from.CollapseBorders
	case "border-spacing":
		c.BorderSpacing = from.BorderSpacing
	case "caption-side":
		c.CaptionBottom = from.CaptionBottom
	case "empty-cells":
		c.EmptyHidden = from.EmptyHidden
	case "image-orientation":
		c.Unturned = from.Unturned
	case "image-resolution":
		c.ImageResolution = from.ImageResolution
	case "image-rendering":
		c.Pixelated = from.Pixelated
	default:
		return false
	}
	return true
}

// inheritBorder copies the colour, style or width of one border or of all four.
func (c *Computed) inheritBorder(name string, parent *Computed) bool {
	rest, ok := strings.CutPrefix(name, "border-")
	if !ok {
		return false
	}
	side, part, ok := strings.Cut(physicalBorder(rest), "-")
	if !ok {
		side, part = "", rest
	}
	if side != "" && !slices.Contains([]string{"top", "right", "bottom", "left"}, side) {
		return false
	}
	for _, i := range sides(side) {
		b, from := &c.Borders[i], parent.Borders[i]
		switch part {
		case "style":
			b.Style = from.Style
		case "width":
			b.SpecifiedWidth = from.SpecifiedWidth
		case "color":
			b.Colour, b.Written, b.Explicit = from.Colour, from.Written, from.Explicit
			// Only the currentcolor component of an interpolated border
			// follows the inheriting element's own text colour.
			if w := from.CurrentWeight; w != 0 && from.Colour.A == 255 {
				b.CurrentWeight = w
				old, now := parent.currentColour(), c.currentColour()
				adjust := func(v, x, y uint8) uint8 {
					return uint8(max(0, min(255, math.Round(float64(v)+w*(float64(y)-float64(x))))))
				}
				b.Colour.R = adjust(b.Colour.R, old.R, now.R)
				b.Colour.G = adjust(b.Colour.G, old.G, now.G)
				b.Colour.B = adjust(b.Colour.B, old.B, now.B)
				b.Written.R, b.Written.G, b.Written.B = b.Colour.R, b.Colour.G, b.Colour.B
			}
		default:
			return false
		}
	}
	return true
}
