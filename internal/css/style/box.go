package style

import (
	"image/color"
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

type FlexStyle = box.FlexStyle

// Edges are ordered clockwise from the top, like CSS shorthands.
type Edges [4]Length

type cornerShape uint8

const (
	roundCorner cornerShape = iota
	bevelCorner
	squareCorner
	scoopCorner
)

type Box struct {
	AspectRatio            float64
	AutoRatio              bool
	ClipX, ClipY           bool
	ClipMargin             float64
	ClipEdge               string
	ScrollX, ScrollY       bool
	AlwaysBarX, AlwaysBarY bool
	hardX, hardY           bool // clipped without being a scroll container
	Contained
	Corners                 *Corners
	cornerShapes            [4]cornerShape
	Shadows                 []Shadow
	MinHeight, MaxHeight    Length
	ObjectFit               string
	Spills                  bool       // the page set its overflow to visible, so a picture isn't kept in its box
	Sized                   *html.Node // the source of a picture whose width and height attributes it takes
	ObjectPosition          ObjectPosition
	ViewBox                 *Shape // the part of a picture to show, always an inset
	Width, MaxWidth, Height Length
	Padding, Margin         Edges
	Borders                 Borders
	BorderBox               bool
	MultiColumn
	LineClamp int
	Ellipsis  string // marker at the end of an overflowing line, empty for clip
	ListItem  bool
	// LegacyBox is display: -webkit-box, and Upright its vertical direction.
	// Together they let -webkit-line-clamp work.
	LegacyBox, Upright bool
	LegacyAlign        string
	// ClampAny is set by line-clamp, which needs neither.
	ClampAny bool
	// ClampAuto keeps the lines that fit in the height of the box.
	ClampAuto bool
	// ClampText ends the last line in place of an ellipsis, and ClampBare
	// leaves it as it is.
	ClampText string
	ClampBare bool
}

// MultiColumn is how a block's content is split into columns.
type MultiColumn struct {
	PageHeight  int // available page area for auto-height columns in print
	ColumnCount int // 0 for auto
	ColumnWidth Length
	// ColumnHeight is how tall each column is, if set. Columns that are wrapped
	// go on in another row below, and otherwise to the side. They wrap if they
	// have a height, unless column-wrap says.
	ColumnHeight Length
	BlockStep    Length
	ColumnWrap   string // wrap or nowrap, or empty for auto
	Unbroken     bool   // break-inside keeps the box in one column
	FillAuto     bool   // column-fill fills each column before the next
	SpanAll      bool   // column-span goes across every column
	// ColumnRule is the line between columns, given as a left border.
	ColumnRule border
	// BreakBefore and BreakAfter are what a box asks of the columns around it.
	BreakBefore, BreakAfter          Break
	PageBefore, PageAfter, AvoidPage bool
	PageName                         string
	Snap, ColumnSnap                 *ScrollSnap
}

// Break is whether a column ends at one side of a box.
type Break uint8

const (
	BreakAuto Break = iota
	BreakAvoid
	BreakForced
)

// columnBreak reads break-before or break-after. A page break means nothing
// to a column, except that avoiding one avoids both.
func columnBreak(name, v string) Break {
	switch v {
	case "avoid", "avoid-column":
		return BreakAvoid
	case "column", "all":
		return BreakForced
	case "always":
		if !strings.HasPrefix(name, "page-") {
			return BreakForced
		}
	}
	return BreakAuto
}

// columnRule reads the shorthand or one longhand of the line between columns.
// In relief it looks like a groove or a ridge.
func (c *Computed) columnRule(name, v string, root float64) {
	side := Computed{Inherited: c.Inherited}
	if side.Borders[3] = c.ColumnRule; side.Borders[3] == (border{}) {
		side.Borders[3].SpecifiedWidth = 3
	}
	fields := syntax.SplitValues(v, false)
	for i, f := range fields {
		switch f {
		case "inset":
			fields[i] = "ridge"
		case "outset":
			fields[i] = "groove"
		}
	}
	side.borderProperty("border-left"+strings.TrimPrefix(name, "column-rule"), strings.Join(fields, " "), root)
	c.ColumnRule = side.Borders[3]
}

// Clamped returns the number of lines a block is cut down to, or 0.
func (c *Computed) Clamped() int {
	if c.ClampAny || c.LegacyBox && c.Upright {
		return c.LineClamp
	}
	return 0
}

// OutlineInk resolves auto on the element that paints the ring, after inheritance.
func (c *Computed) OutlineInk() color.RGBA {
	o := c.Outline
	if o.Colour != nil {
		return *o.Colour
	}
	if o.Style == "auto" && !o.Current && c.accent != nil {
		return *c.accent
	}
	return c.Colour
}

// outline reads the shorthand or one longhand. An invalid value is ignored.
func (c *Computed) outline(name, value string, root float64) {
	o := c.Outline
	o.Focus = false
	switch name {
	case "outline":
		o = Outline{Width: 3, Offset: o.Offset, Inset: o.Inset}
	case "outline-color":
		if strings.EqualFold(value, "auto") {
			c.Outline.Colour = nil
			c.Outline.Current = false
			return
		}
	case "outline-offset":
		if strings.EqualFold(value, "inset") {
			c.Outline.Inset = true
			c.Outline.Offset = 0
			return
		}
		if d, ok := c.extent(strings.ToLower(value), root); ok && d.Share == 0 {
			c.Outline.Offset = d.Pixels
			c.Outline.Inset = false
		}
		return
	}
	for _, v := range syntax.SplitValues(strings.ToLower(value), false) {
		kind := ""
		switch v {
		case "auto", "none", "solid", "double", "dashed", "dotted", "ridge", "outset", "groove", "inset":
			kind = "outline-style"
			if o.Style = v; v == "none" {
				o.Style = ""
			}
		case "hairline", "thin", "medium", "thick":
			kind = "outline-width"
			o.Width = map[string]float64{"hairline": 1, "thin": 1, "medium": 3, "thick": 5}[v]
		default:
			if d, ok := length(v, c.Size, root, c.viewport); ok && !d.Percent {
				kind = "outline-width"
				if d.Evaluate(0) < 0 {
					return
				}
				o.Width = d.CSSPixels(0)
			} else if col, written, ok := colour.ParseWritten(v); ok {
				kind = "outline-color"
				o.Colour, o.written, o.Current = &col, written, false
			} else if v == "currentcolor" {
				kind = "outline-color"
				o.Colour = nil
				o.Current = true
			}
		}
		if kind == "" || name != "outline" && name != kind {
			return
		}
	}
	c.Outline = o
}

func (c *Computed) boxProperty(name, v string, root float64) {
	dim := func(x string, auto bool) (Length, bool) {
		if raw, neg := strings.CutPrefix(x, "-"); neg && (name == "margin" || strings.HasPrefix(name, "margin-")) {
			d, ok := value.ParseViewportLength(raw, c.Size, root, c.viewport, c.viewportHeight)
			d.Value = -d.Value
			return d, ok
		}
		if x == "auto" && auto {
			return Length{Auto: true, Set: true}, true
		}
		d, ok := value.ParseViewportLength(x, c.Size, root, c.viewport, c.viewportHeight)
		d.Signed = (name == "margin" || strings.HasPrefix(name, "margin-")) && strings.Contains(x, "(")
		return d, ok
	}
	switch name {
	case "border-collapse":
		if v == "collapse" || v == "separate" {
			c.CollapseBorders = v == "collapse"
		}
	case "caption-side":
		if v == "top" || v == "bottom" {
			c.CaptionBottom = v == "bottom"
		}
	case "empty-cells":
		if v == "show" || v == "hide" {
			c.EmptyHidden = v == "hide"
		}
	case "table-layout":
		if v == "auto" || v == "fixed" {
			c.TableFixed = v == "fixed"
		}
	case "border-spacing":
		fields := syntax.SplitValues(v, false)
		if len(fields) < 1 || len(fields) > 2 {
			return
		}
		var spacing [2]Length
		for i := range spacing {
			d, ok := dim(fields[i%len(fields)], false)
			if !ok || d.Percent || d.Value < 0 {
				return
			}
			spacing[i] = d
		}
		c.BorderSpacing = spacing
	case "overflow-clip-margin":
		if text, ok := Specified(name, v); ok {
			c.ClipMargin, c.ClipEdge = 0, ""
			for _, part := range syntax.SplitValues(text, false) {
				switch part {
				case "content-box", "padding-box", "border-box":
					c.ClipEdge = part
				default:
					if l, ok := length(part, c.Size, root, c.viewport); ok {
						c.ClipMargin = l.CSSPixels(0)
					}
				}
			}
		}
	case "overflow", "overflow-x", "overflow-y":
		fields := strings.Fields(v)
		if len(fields) < 1 || len(fields) > 2 || name != "overflow" && len(fields) != 1 {
			return
		}
		for _, value := range fields {
			switch value {
			case "visible", "hidden", "clip", "scroll", "auto":
			default:
				return
			}
		}
		c.Spills = fields[0] == "visible" && fields[len(fields)-1] == "visible"
		if name != "overflow-y" {
			c.ClipX, c.hardX = fields[0] != "visible", fields[0] == "clip"
			c.AlwaysBarX = fields[0] == "scroll"
			c.ScrollX = fields[0] == "auto" || fields[0] == "scroll"
		}
		if name != "overflow-x" {
			last := fields[len(fields)-1]
			c.ClipY, c.hardY = last != "visible", last == "clip"
			c.AlwaysBarY = last == "scroll"
			c.ScrollY = last == "auto" || last == "scroll"
		}
	case "corner-shape", "corner-top-left-shape", "corner-top-right-shape", "corner-bottom-right-shape", "corner-bottom-left-shape":
		fields := strings.Fields(v)
		if len(fields) < 1 || len(fields) > 4 || name != "corner-shape" && len(fields) != 1 {
			return
		}
		var shapes [4]cornerShape
		for i, field := range fields {
			switch field {
			case "round":
				shapes[i] = roundCorner
			case "bevel":
				shapes[i] = bevelCorner
			case "square":
				shapes[i] = squareCorner
			case "scoop":
				shapes[i] = scoopCorner
			default:
				return
			}
		}
		for i, side := range [4]string{"corner-top-left-shape", "corner-top-right-shape", "corner-bottom-right-shape", "corner-bottom-left-shape"} {
			if name == "corner-shape" || name == side {
				c.cornerShapes[i] = shapes[box.EdgeOrder[len(fields)-1][i]]
			}
		}
	case "border-radius", "border-top-left-radius", "border-top-right-radius", "border-bottom-left-radius", "border-bottom-right-radius":
		c.radius(name, v, root)
	case "box-shadow":
		c.shadows(v, root, false)
	case "object-fit":
		switch v {
		case "cover scale-down", "scale-down cover":
			c.ObjectFit = "cover scale-down"
		case "scale-down contain", "contain scale-down":
			c.ObjectFit = "scale-down"
		case "cover", "contain", "fill", "none", "scale-down":
			c.ObjectFit = v
		}
	case "object-view-box":
		if v == "none" || v == "initial" || v == "unset" {
			c.ViewBox = nil
		} else if name, body, ok := strings.Cut(strings.TrimSuffix(v, ")"), "("); ok {
			if s, ok := c.basicShape(name, strings.TrimSpace(body), root); ok && s.Kind == "inset" {
				c.ViewBox = s
			}
		}
	case "image-resolution":
		if d, unit, ok := value.Dimension(v); ok && d > 0 && unit == "dppx" {
			c.ImageResolution = d
		}
	case "image-rendering":
		c.Pixelated = v == "pixelated" || v == "crisp-edges"
	case "image-orientation":
		if v == "none" || v == "from-image" || v == "initial" {
			c.Unturned = v == "none"
		}
	case "object-position":
		if pos, ok := c.parsePosition(v, root); ok {
			c.ObjectPosition = pos
		}
	case "column-count":
		n, err := value.WholeNumber(v)
		if err == nil && n > 0 || v == "auto" {
			if n > 0 {
				n = int(columnCounts.Clamp(float64(n)))
			}
			c.ColumnCount = n
		}
	case "column-width":
		if v == "auto" {
			c.ColumnWidth = Length{}
		} else if d, ok := length(v, c.Size, root, c.viewport); ok && !d.Percent {
			c.ColumnWidth = d
		}
	case "break-inside", "page-break-inside", "-webkit-column-break-inside":
		c.Unbroken = v == "avoid" || v == "avoid-column"
		c.AvoidPage = v == "avoid-page" || v == "avoid" && name != "-webkit-column-break-inside"
	case "break-before", "page-break-before", "-webkit-column-break-before":
		c.BreakBefore = columnBreak(name, v)
		c.PageBefore = v == "page" || v == "always" && name != "-webkit-column-break-before"
	case "break-after", "page-break-after", "-webkit-column-break-after":
		c.BreakAfter = columnBreak(name, v)
		c.PageAfter = v == "page" || v == "always" && name != "-webkit-column-break-after"
	case "page":
		if v == "auto" {
			c.PageName = ""
		} else if name, rest := syntax.Identifier(v); name != "" && rest == "" {
			c.PageName = name
		}
	case "block-step-size":
		if v == "none" {
			c.BlockStep = Length{}
		} else if d, ok := length(v, c.Size, root, c.viewport); ok && !d.Percent && d.Evaluate(0) >= 0 {
			c.BlockStep = d
		}
	case "column-height":
		if v == "auto" {
			c.ColumnHeight = Length{}
		} else if d, ok := length(v, c.Size, root, c.viewport); ok && !d.Percent {
			c.ColumnHeight = d
		}
	case "column-wrap":
		if v, ok := Specified(name, v); ok {
			c.ColumnWrap = strings.TrimPrefix(v, "auto")
		}
	case "column-fill":
		c.FillAuto = v == "auto"
	case "column-span", "-webkit-column-span":
		c.SpanAll = v == "all"
	case "column-rule", "column-rule-width", "column-rule-style", "column-rule-color":
		c.columnRule(name, v, root)
	case "orphans", "widows":
		if n, err := value.WholeNumber(v); err == nil && n > 0 {
			if name == "orphans" {
				c.Orphans = n
			} else {
				c.Widows = n
			}
		}
	case "text-overflow":
		words := syntax.SplitValues(v, false)
		if len(words) == 0 || len(words) > 2 {
			return
		}
		word := words[len(words)-1]
		switch syntax.ASCIILower(word) {
		case "ellipsis":
			c.Ellipsis = "…"
		case "clip":
			c.Ellipsis = ""
		default:
			if text, _, ok := syntax.Quoted(word); ok {
				c.Ellipsis = text
			}
		}
	case "-webkit-line-clamp", "line-clamp", "block-ellipsis":
		// A count of lines, auto for those that fit the height, and what
		// ends the last line: an ellipsis, nothing, or some text of its own.
		count, auto, text, bare, ending, legacy := 0, false, "", false, false, name == "-webkit-line-clamp"
		words := syntax.SplitValues(v, false)
		for i, word := range words {
			lower := syntax.ASCIILower(word)
			n, err := value.WholeNumber(lower)
			switch {
			case name != "line-clamp" && len(words) > 1:
				return
			case lower == "none" && len(words) == 1 && name != "block-ellipsis":
			case err == nil && n > 0 && count == 0 && name != "block-ellipsis":
				count = n
			case lower == "auto" && name == "line-clamp" && !auto:
				auto = true
			case lower == "-webkit-legacy" && name == "line-clamp" && i == len(words)-1 && i > 0:
				legacy = true
			case name == "-webkit-line-clamp" || ending:
				return
			case lower == "ellipsis":
				ending = true
			case lower == "no-ellipsis":
				ending, bare = true, true
			case len(word) > 1 && (word[0] == '"' || word[0] == '\''):
				quoted, _, ok := syntax.Quoted(word)
				if !ok {
					return
				}
				ending, text, bare = true, quoted, quoted == ""
			default:
				return
			}
		}
		if name != "block-ellipsis" {
			// What ends the line alone clamps to the height.
			auto = auto || count == 0 && ending
			c.LineClamp, c.ClampAny, c.ClampAuto = count, !legacy, auto
		}
		if name != "-webkit-line-clamp" {
			c.ClampText, c.ClampBare = text, bare
		}
	case "-webkit-box-align":
		switch v {
		case "start", "end":
			c.LegacyAlign = "flex-" + v
		case "center", "baseline", "stretch":
			c.LegacyAlign = v
		}
	case "-webkit-box-orient":
		c.Upright = v == "vertical" || v == "block-axis"
	case "aspect-ratio":
		if v == "auto" {
			c.AspectRatio, c.AutoRatio = 0, true
			return
		}
		raw, auto := strings.CutPrefix(v, "auto ")
		if !auto {
			raw, auto = strings.CutSuffix(v, " auto")
		}
		a, b, pair := strings.Cut(raw, "/")
		if !pair {
			b = "1"
		}
		w, errW := value.Number(strings.TrimSpace(a))
		h, errH := value.Number(strings.TrimSpace(b))
		ratio := w / h
		switch {
		case errW != nil || errH != nil:
		case w > 0 && h > 0 && ratio > 0 && !math.IsInf(ratio, 0):
			c.AspectRatio, c.AutoRatio = ratio, auto
		default:
			c.AspectRatio, c.AutoRatio = 0, true // one with a zero is as good as none
		}
	case "width", "height", "min-width", "min-height", "max-width", "max-height":
		size := map[string]*Length{"width": &c.Width, "height": &c.Height, "min-width": &c.MinWidth, "min-height": &c.MinHeight, "max-width": &c.MaxWidth, "max-height": &c.MaxHeight}[name]
		limit := strings.HasPrefix(name, "max-")
		if limit && v == "none" {
			*size = Length{}
		} else if d, ok := box.SizeKeyword(v, func(v string) (Length, bool) { return dim(v, false) }); ok {
			*size = d
		} else if strings.HasSuffix(v, "ch") && (name == "width" || name == "max-width") {
			if d, ok := unit(strings.TrimSuffix(v, "ch")+"px", c.Size, root, c.viewport); ok {
				d.Characters = true
				*size = d
			}
		} else if d, ok := dim(v, !limit); ok {
			*size = d
		}
	case "box-sizing":
		switch v {
		case "border-box":
			c.BorderBox = true
		case "content-box":
			c.BorderBox = false
		}
	default:
		if name == "border" || strings.HasPrefix(name, "border-") {
			c.borderProperty(name, v, root)
			return
		}
		prop, side, _ := strings.Cut(name, "-")
		edges := &c.Padding
		if prop == "margin" {
			edges = &c.Margin
		} else if prop != "padding" {
			return
		}
		if side == "inline" || side == "block" {
			fields := syntax.SplitValues(v, false)
			if len(fields) < 1 || len(fields) > 2 {
				return
			}
			first, last := 3, 1
			if side == "block" {
				first, last = 0, 2
			}
			a, ok := dim(fields[0], prop == "margin")
			b, valid := dim(fields[len(fields)-1], prop == "margin")
			if ok && valid {
				edges[first], edges[last] = a, b
			}
			return
		}
		switch side {
		case "inline-start":
			side = "left"
		case "inline-end":
			side = "right"
		case "block-start":
			side = "top"
		case "block-end":
			side = "bottom"
		}
		if side != "" {
			for i, key := range []string{"top", "right", "bottom", "left"} {
				if key == side {
					if d, ok := dim(v, prop == "margin"); ok {
						edges[i] = d
					}
				}
			}
			return
		}
		fields := syntax.SplitValues(v, false)
		if len(fields) < 1 || len(fields) > 4 {
			return
		}
		var values Edges
		for i, x := range fields {
			d, ok := dim(x, prop == "margin")
			if !ok {
				return
			}
			values[i] = d
		}
		for i, index := range box.EdgeOrder[len(fields)-1] {
			d := values[index]
			if prop != "margin" && i%2 == 0 && d.Value < 0 {
				d.Value = 0
			}
			edges[i] = d
		}
	}
}
