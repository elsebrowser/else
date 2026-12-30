// Package style computes browser and author styles for a retained DOM.
package style

import (
	"cmp"
	"image/color"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/selector"
	cssbox "github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// autospaceSize is the first value of text-autospace-size.
const autospaceSize = 0.125

func Initial() Inherited {
	return Inherited{TabSize: 8, Autospace: "no-autospace", AutospaceSize: autospaceSize, Weight: 400, Orphans: 2, Widows: 2, sizeKeyword: 4, Style: typography.Style{Size: value.InitialFontSize}, Colour: color.RGBA{A: 255}}
}

// Outline goes round an element, over its contents, and takes no room.
type Outline struct {
	Style   string      // empty for none
	Colour  *color.RGBA // nil for the text colour
	written color.NRGBA
	Width   float64
	Inset   bool    // offset depends on the final painted width
	Current bool    // explicit currentcolor instead of auto
	Offset  float64 // from the border's outer edge
	Focus   bool    // the ring on a focused element
}

// FocusColour is that of the ring on a focused element.
var FocusColour = color.RGBA{0, 95, 204, 255}

// HTML reuses the h6 style for levels beyond six.
func headingIndex(n *html.Node) int {
	budget := 256
	return min(6, max(1, selector.HeadingLevel(n, &budget))) - 1
}

// defaultMargins fills the margins that no rule set. Some are relative to
// the element's own font size, so apply them once that is known.
func (c *Computed) defaultMargins(n *html.Node) {
	fill := func(value float64, sides ...int) {
		for _, i := range sides {
			if !c.Margin[i].Set {
				c.Margin[i] = Length{Set: true, Value: value}
			}
		}
	}
	blockStart, blockEnd, inlineStart, inlineEnd := 0, 2, 3, 1
	if c.Sideways {
		blockStart, blockEnd, inlineStart, inlineEnd = 1, 3, 0, 2
		if c.BottomUp {
			inlineStart, inlineEnd = 2, 0
		}
	}
	start := func(value float64) {
		if c.RTL {
			fill(value, inlineEnd)
		} else {
			fill(value, inlineStart)
		}
	}
	switch n.DataAtom {
	case atom.Body:
		fill(8, 0, 1, 2, 3)
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		fill([]float64{.67, .83, 1, 1.33, 1.67, 2.33}[headingIndex(n)]*c.Size, blockStart, blockEnd)
	case atom.P, atom.Pre, atom.Xmp, atom.Plaintext, atom.Listing:
		fill(c.Size, blockStart, blockEnd)
	case atom.Dd:
		start(40)
	case atom.Fieldset:
		fill(2, inlineStart, inlineEnd)
		for i, size := range []float64{.35, .75, .625, .75} {
			if !c.Padding[i].Set {
				c.Padding[i] = Length{Set: true, Value: size * c.Size}
			}
		}
	case atom.Hr:
		fill(.5*c.Size, blockStart, blockEnd)
		for _, i := range []int{inlineStart, inlineEnd} {
			if !c.Margin[i].Set {
				c.Margin[i] = Length{Set: true, Auto: true}
			}
		}
	case atom.Blockquote, atom.Figure:
		fill(c.Size, blockStart, blockEnd)
		fill(40, inlineStart, inlineEnd)
	case atom.Ul, atom.Ol, atom.Menu, atom.Dir, atom.Dl:
		if n.DataAtom != atom.Dl {
			side := inlineStart
			if c.RTL {
				side = inlineEnd
			}
			if !c.Padding[side].Set {
				c.Padding[side] = Length{Set: true, Value: 40}
			}
		}
		for a := n.Parent; a != nil; a = a.Parent {
			if a.DataAtom == atom.Ul || a.DataAtom == atom.Ol || a.DataAtom == atom.Menu || a.DataAtom == atom.Dir || a.DataAtom == atom.Dl {
				return
			}
		}
		fill(c.Size, blockStart, blockEnd)
	}
}

func defaults(n *html.Node, parent Inherited) (c Computed) {
	c.reset(n, parent)
	return c
}

// alignAttribute reads the align of a paragraph, heading, division or part of a
// table. In all but a heading it places the blocks inside as well as the text.
func (c *Computed) alignAttribute(n *html.Node) {
	blocks := true
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		blocks = false
	case atom.P, atom.Div, atom.Td, atom.Th, atom.Tr, atom.Thead, atom.Tbody, atom.Tfoot:
	default:
		return
	}
	align, _ := state.Attr(n, "align")
	switch align = strings.ToLower(align); align {
	case "middle":
		c.Align, c.markup = "center", blocks
	case "left", "right", "center":
		c.Align, c.markup = align, blocks
	case "justify":
		c.Align, c.markup = align, false
	}
}

// reset gives an element the style it has before any rule.
func (c *Computed) reset(n *html.Node, parent Inherited) {
	*c = Computed{Inherited: parent, FlexStyle: FlexStyle{Shrink: 1}, Box: Box{Borders: cssbox.DefaultBorders(3, false)}, Outline: Outline{Width: 3}}
	// SVG text starts with the platform serif face unless the drawing
	// inherits a font choice from the surrounding page.
	if n.Namespace == "svg" && n.Data == "svg" && c.Families == "" && !c.Mono {
		c.Families = "Times New Roman"
	}
	// An element whose focus should be shown has a focus ring.
	if ring, _ := state.Attr(n, state.FocusMark); ring == "visible" {
		c.Outline.Style, c.Outline.Colour, c.Outline.Focus = "auto", &FocusColour, true
	}
	if lang, ok := state.Attr(n, "lang"); ok {
		c.Language = lang
	}
	// applyRules adds the lines of the parent to these.
	c.Underline, c.Overline, c.LineThrough, c.Lines = false, false, false, nil
	if n.Data == state.ShadowRoot {
		c.Contents = true
	}
	if n.Namespace != "" {
		// Foreign elements named like HTML controls have no native appearance.
		switch n.DataAtom {
		case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Meter, atom.Progress:
			return
		}
	}
	c.defaultCursor(n)
	c.alignAttribute(n)
	c.dimensionHints(n)
	switch n.DataAtom {
	case atom.Area, atom.Basefont, atom.Datalist, atom.Noembed, atom.Noframes, atom.Param, atom.Head, atom.Title, atom.Link, atom.Meta, atom.Base, atom.Script, atom.Style, atom.Template:
		c.Display = None
	case atom.Slot:
		c.Contents = n.Namespace == ""
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		c.Size *= []float64{2, 1.5, 1.17, 1, .83, .67}[headingIndex(n)]
		c.Bold, c.Weight, c.exactWeight = true, 700, 700
		c.Display = Block
	case atom.Hr:
		c.Display = Block
		c.Colour = color.RGBA{128, 128, 128, 255}
		raw, hasColour := state.Attr(n, "color")
		_, solid := state.Attr(n, "noshade")
		solid = solid || hasColour
		if col, ok := Colour(strings.TrimSpace(raw)); ok && col.A == 255 {
			c.Colour = col
		}
		c.Borders = cssbox.DefaultBorders(1, true)
		if !solid {
			for i := range c.Borders {
				c.Borders[i].Style = "inset"
			}
		}
		if size, ok := cascade.CountAttr(n, "size"); ok && size >= 0 {
			if size <= 1 {
				c.Borders[2].SpecifiedWidth = 0
			} else if solid {
				c.Borders = cssbox.DefaultBorders(size/2, true)
			} else {
				c.Height = Length{Set: true, Value: float64(size - 2)}
			}
		}
		align, _ := state.Attr(n, "align")
		switch strings.ToLower(align) {
		case "left":
			c.Margin[3] = Length{Set: true}
		case "right":
			c.Margin[1] = Length{Set: true}
		}
	case atom.P, atom.Figure, atom.Figcaption:
		c.Display = Block
	case atom.Marquee:
		c.Align = ""
		c.Display = InlineBlock
		c.ClipX, c.ClipY = true, true
	case atom.Search, atom.Hgroup, atom.Details, atom.Summary, atom.Form, atom.Div, atom.Section, atom.Article, atom.Main, atom.Nav, atom.Footer, atom.Header, atom.Aside, atom.Address, atom.Li, atom.Dl, atom.Dt, atom.Dd, atom.Tr, atom.Body, atom.Html:
		c.Display = Block
		if n.DataAtom == atom.Address {
			c.Italic, c.slope, c.oblique = true, font.ItalicAngle, ""
		}
		if c.ListItem = n.DataAtom == atom.Li; c.ListItem {
			c.ListStyle = cmp.Or(listType(n), c.ListStyle)
			c.Align = "match-parent"
		}
		if n.DataAtom == atom.Summary && n.Parent != nil && n.Parent.DataAtom == atom.Details {
			if summary, open := state.Details(n.Parent); summary == n {
				c.ListItem, c.ListInside, c.ListStyle = true, true, "disclosure-closed"
				if open {
					c.ListStyle = "disclosure-open"
				}
				c.counters[1] = "list-item 0"
			}
		}
	case atom.Progress:
		c.Display = InlineBlock
	case atom.Input:
		c.Display = InlineBlock
		c.ownFont()
		kind, _ := state.Attr(n, "type")
		switch strings.ToLower(kind) {
		case "search", "color", "checkbox", "radio":
			c.BorderBox = true
		}
		switch strings.ToLower(kind) {
		case "", "text", "search", "email", "password", "number", "tel", "telephone", "url", "date", "datetime-local", "month", "time", "week":
			c.Display = InlineBlock
			c.Background, c.Borders, c.usualLook = fieldFace, inputBorders, true
			c.Padding[0], c.Padding[2] = Length{Set: true, Value: 1}, Length{Set: true, Value: 1}
			c.Padding[1], c.Padding[3] = Length{Set: true, Value: 2}, Length{Set: true, Value: 2}
		case "submit", "reset", "button":
			c.button()
			c.Align = "center"
		case "color":
			c.Background = buttonFace
			c.borderProperty("border", "2px solid #767676", 16)
		}
	case atom.Br:
		switch side, _ := state.Attr(n, "clear"); strings.ToLower(side) {
		case "left", "right":
			c.Clear = strings.ToLower(side)
		case "all", "both":
			c.Clear = "both"
		}
	case atom.Fieldset:
		c.Display = Block
		c.borderProperty("border", "2px groove #c0c0c0", 16)
	case atom.Legend:
		c.Display = Block
		// The legend's default padding is on its inline edges.
		side := 1
		if parent.Sideways {
			side = 0
		}
		c.Padding[side], c.Padding[side+2] = Length{Set: true, Value: 2}, Length{Set: true, Value: 2}
	case atom.Center:
		c.Display, c.Align, c.markup = Block, "center", true
	case atom.Iframe:
		c.Display = InlineBlock
		_, present := state.Attr(n, "frameborder")
		if width, _ := cascade.CountAttr(n, "frameborder"); present && width == 0 {
			c.borderProperty("border", "0px inset", 16)
		} else {
			c.borderProperty("border", "2px inset", 16)
		}
	case atom.Audio, atom.Meter:
		c.Display = InlineBlock
	case atom.Video:
		c.Width, c.Height = cascade.HTMLDimension(n, "width"), cascade.HTMLDimension(n, "height")
		c.ObjectFit = "contain"
	case atom.Table:
		align, _ := state.Attr(n, "align")
		switch v := strings.ToLower(align); v {
		case "left", "right":
			c.Float = v
		case "center":
			c.Margin[1], c.Margin[3] = Length{Set: true, Auto: true}, Length{Set: true, Auto: true}
		}
		c.TextIndent = Offset{}
		c.Display, c.BorderBox = Block, true
		if c.markup {
			c.Align, c.markup = "", false
		}
		c.Width, c.Height = cascade.HTMLDimension(n, "width"), cascade.HTMLDimension(n, "height")
		if c.Width.Value == 0 {
			c.Width = Length{}
		}
		gap := Length{Set: true, Value: tableNumber(n, "cellspacing", 2)}
		c.BorderSpacing, c.CollapseBorders = [2]Length{gap, gap}, false
		c.tableBorders(n)
	case atom.Th, atom.Td:
		c.Display = Block
		table := tableOf(n)
		for side := range c.Padding {
			c.Padding[side] = Length{Set: true, Value: tableNumber(table, "cellpadding", 1)}
		}
		c.cellBorders(table)
		if n.DataAtom == atom.Th {
			c.Bold, c.Weight, c.exactWeight = true, 700, 700
			if c.Align == "" || c.Align == "start" {
				c.Align, c.markup = "center", false
			}
		}
		c.alignAttribute(n)
		if _, nowrap := state.Attr(n, "nowrap"); nowrap {
			c.NoWrap = true
		}
	case atom.Blockquote:
		c.Display = Block
	case atom.Ol, atom.Ul, atom.Dir, atom.Menu:
		c.Display = Block

		// Each list establishes a marker type even when its enclosing
		// navigation or list item suppresses its own markers.
		c.ListStyle = "decimal"
		if n.DataAtom != atom.Ol {
			c.ListStyle = "disc"
			for a := n.Parent; a != nil; a = a.Parent {
				if a.DataAtom == atom.Ul || a.DataAtom == atom.Ol || a.DataAtom == atom.Menu || a.DataAtom == atom.Dir {
					if c.ListStyle == "circle" {
						c.ListStyle = "square"
						break
					}
					c.ListStyle = "circle"
				}
			}
		}
		c.ListStyle = cmp.Or(listType(n), c.ListStyle)
	case atom.Mark:
		c.Background, c.Colour = color.RGBA{255, 255, 0, 255}, color.RGBA{A: 255}
	case atom.Strong, atom.B:
		typographyProperty(c, "font-weight", relativeWeight("bolder", parent.Weight), 16)
	case atom.Sup, atom.Sub:
		c.Size *= 5. / 6
		c.BaselineShift = "super"
		if n.DataAtom == atom.Sub {
			c.BaselineShift = "sub"
		}
	case atom.Small:
		c.Size /= 1.2
	case atom.Big:
		c.Size *= 1.2
	case atom.Abbr, atom.Acronym:
		if _, ok := state.Attr(n, "title"); ok {
			apply(c, "text-decoration", "underline dotted", 16)
		}
	case atom.Em, atom.I, atom.Var, atom.Cite, atom.Dfn:
		c.Italic, c.slope, c.oblique = true, font.ItalicAngle, ""
	case atom.Dialog:
		// Its look stays as it is closed, which can take time.
		c.Display = None
		_, popover := state.Attr(n, "popover")
		modal := state.Flagged(n, "modal")
		if _, open := state.Attr(n, "open"); open || state.Flagged(n, "popover-open") {
			c.Display = Block
		}
		c.centred(modal || popover)
		if modal {
			// A modal dialog is never larger than the window.
			apply(c, "max-width", "calc(100% - 6px - 2em)", 16)
			apply(c, "max-height", "calc(100% - 6px - 2em)", 16)
		}
		for i := range c.Padding {
			c.Padding[i] = Length{Set: true, Value: 16}
		}
	case atom.Textarea:
		c.ownFont()
		c.Display, c.Space = InlineBlock, PreWrap
		c.Families, c.Mono = "monospace", true
		c.ClipX, c.ClipY, c.Resize = true, true, "both"
		c.Background, c.Borders, c.usualLook = fieldFace, fieldBorders, true
		for i := range c.Padding {
			c.Padding[i] = Length{Set: true, Value: 2}
		}
	case atom.Font:
		if raw, ok := state.Attr(n, "size"); ok {
			raw = strings.TrimSpace(raw)
			if size, err := strconv.ParseInt(raw, 10, 32); err == nil {
				if raw[0] == '+' || raw[0] == '-' {
					size += 3
				}
				c.Size = [...]float64{10, 13, 16, 18, 24, 32, 48}[min(7, max(1, size))-1]
			}
		}
		if raw, ok := state.Attr(n, "face"); ok && strings.TrimSpace(raw) != "" {
			apply(c, "font-family", raw, 16)
		}
		if raw, ok := state.Attr(n, "color"); ok {
			if col, valid := Colour(strings.TrimSpace(raw)); valid {
				c.Colour = col
			}
		}
	case atom.Option, atom.Optgroup:
		c.Display = Block
	case atom.Select:
		c.ownFont()
		c.Display, c.BorderBox = InlineBlock, true
		c.Background, c.Borders, c.usualLook = fieldFace, fieldBorders, true
		if _, multiple := state.Attr(n, "multiple"); multiple {
			apply(c, "vertical-align", "text-bottom", 16)
		}
	case atom.Caption:
		c.Align = "center"
	case atom.Button:
		c.button()
		c.Align = "center"
	case atom.Pre:
		c.Families = "monospace"
		c.Display, c.Space, c.Mono = Block, Pre, true
		c.Autospace = "no-autospace"
	case atom.U, atom.Ins:
		c.Underline = true
	case atom.S, atom.Strike, atom.Del:
		c.LineThrough = true
	case atom.Nobr:
		c.NoWrap = true
	case atom.Rt, atom.Rtc:
		// One in a group is the size of the group.
		if c.NoWrap = true; n.DataAtom == atom.Rtc || n.Parent == nil || n.Parent.DataAtom != atom.Rtc {
			c.Size *= .5
		}
		c.Line, c.EmphasisMark, c.EmphasisStyle = Length{}, "", ""
	case atom.Rp:
		c.Display = None
	case atom.Wbr:
		c.NoWrap = false
	case atom.Code, atom.Kbd, atom.Samp, atom.Tt:
		c.Families = "monospace"
		c.Autospace = "no-autospace"
		c.Mono = true
	case atom.A:
		if _, ok := state.Attr(n, "href"); ok {
			name := "linktext"
			if _, pressed := state.Attr(n, state.ActiveMark); pressed {
				name = "activetext"
			}
			_, c.Colour, _, _ = c.readColour(name)
			c.Underline = true
		}
	}
	switch n.DataAtom {
	case atom.Table, atom.Tr, atom.Td, atom.Th, atom.Body, atom.Thead, atom.Tbody, atom.Tfoot:
		if v, ok := state.Attr(n, "bgcolor"); ok {
			c.Background, _ = Colour(strings.TrimSpace(v))
		}
	}
	if n.DataAtom == atom.Body {
		c.linkColours = nil
		for i, key := range []string{"link", "vlink", "alink"} {
			if v, ok := state.Attr(n, key); ok {
				if ink, valid := htmlColour(v); valid {
					if c.linkColours == nil {
						c.linkColours = new([3]color.RGBA)
					}
					c.linkColours[i] = ink
				}
			}
		}
	}
	if v, ok := state.Attr(n, "text"); ok && n.DataAtom == atom.Body {
		if colour, ok := htmlColour(v); ok {
			c.Colour = colour
		}
	}
	switch n.DataAtom {
	case atom.Tr, atom.Thead, atom.Tbody, atom.Tfoot, atom.Th, atom.Td, atom.Colgroup:
		if n.DataAtom != atom.Td && n.DataAtom != atom.Th {
			c.groupBorders(n)
		}
		if raw, ok := state.Attr(n, "valign"); ok {
			switch v := strings.ToLower(raw); v {
			case "top", "middle", "bottom", "baseline":
				c.Vertical = v
			}
		}
	}
	c.Overlay = state.Flagged(n, "modal") || state.Flagged(n, "popover-open")
	if _, popover := state.Attr(n, "popover"); popover && n.Namespace == "" {
		if open := state.Flagged(n, "popover-open"); !open {
			if _, shown := state.Attr(n, "open"); !shown || n.DataAtom != atom.Dialog {
				c.Display = None
			}
		} else {
			c.Display = Block
		}
		if n.DataAtom != atom.Dialog {
			c.centred(true)
			for i := range c.Padding {
				c.Padding[i] = Length{Set: true, Value: 4}
			}
		}
	}
	if _, hidden := state.Attr(n, "hidden"); hidden {
		switch n.DataAtom {
		case atom.Embed:
			c.Width, c.Height = Length{Set: true}, Length{Set: true}
		case atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Col, atom.Colgroup:
			c.Invisible, c.Collapsed = true, true
		default:
			c.Display = None
		}
	}
	c.defaultDisplay(n)
}

// defaultCursor gives links and controls the cursor that browsers do.
func (c *Computed) defaultCursor(n *html.Node) {
	switch n.DataAtom {
	case atom.A, atom.Area:
		if _, ok := state.Attr(n, "href"); ok {
			c.Cursor = "pointer"
		}
	case atom.Textarea:
		c.Cursor = "text"
	case atom.Button, atom.Select, atom.Label:
		c.Cursor = "default"
	case atom.Input:
		c.Cursor = "text"
		kind, _ := state.Attr(n, "type")
		switch strings.ToLower(kind) {
		case "submit", "reset", "button", "image", "file", "checkbox", "radio", "range", "color":
			c.Cursor = "default"
		}
	}
}

// centred lays out an open dialog or popover as browsers do: over the page and
// in the middle of the viewport, or of the line for a dialog that is not modal.
func (c *Computed) centred(modal bool) {
	auto := Length{Set: true, Auto: true}
	c.Margin = Edges{auto, auto, auto, auto}
	c.Position = "absolute"
	c.Width.Keyword, c.Height.Keyword = value.FitContent, value.FitContent
	c.Width.Set, c.Width.Auto, c.Height.Set, c.Height.Auto = true, true, true, true
	c.Left.Set, c.Right.Set = true, true
	if modal {
		c.Position, c.Top.Set, c.Bottom.Set = "fixed", true, true
		apply(c, "overflow", "auto", 16)
	}
	c.Background, c.Colour = color.RGBA{255, 255, 255, 255}, Initial().Colour
	c.borderProperty("border", "medium solid", 16)
}

func (c *Computed) dimensionHints(n *html.Node) {
	switch n.DataAtom {
	case atom.Hr, atom.Col, atom.Colgroup:
		c.Width = cascade.HTMLDimension(n, "width")
	case atom.Tr, atom.Thead, atom.Tbody, atom.Tfoot:
		c.Height = cascade.HTMLDimension(n, "height")
	case atom.Th, atom.Td:
		if w := cascade.HTMLDimension(n, "width"); w.Value > 0 {
			c.Width = w
		}
		if h := cascade.HTMLDimension(n, "height"); h.Value > 0 {
			c.Height = h
		}
	case atom.Body:
		x, y := cascade.PixelHint(n, "marginwidth"), cascade.PixelHint(n, "marginheight")
		c.Margin[1], c.Margin[3], c.Margin[0], c.Margin[2] = x, x, y, y
		if !x.Set {
			c.Margin[3] = cascade.PixelHint(n, "leftmargin")
			c.Margin[1] = c.Margin[3]
		}
		if !y.Set {
			c.Margin[0] = cascade.PixelHint(n, "topmargin")
			c.Margin[2] = c.Margin[0]
		}
		if root := n.Parent; root != nil && root.Parent != nil && root.Parent.Type == html.DocumentNode {
			if !c.Margin[3].Set {
				x = cascade.PixelHint(root.Parent, "marginwidth")
				c.Margin[1], c.Margin[3] = x, x
			}
			if !c.Margin[0].Set {
				y = cascade.PixelHint(root.Parent, "marginheight")
				c.Margin[0], c.Margin[2] = y, y
			}
		}
	case atom.Input, atom.Img, atom.Object, atom.Embed, atom.Marquee, atom.Iframe:
		if n.DataAtom == atom.Input {
			if kind, _ := state.Attr(n, "type"); !strings.EqualFold(kind, "image") {
				return
			}
		}
		c.Width, c.Height = cascade.HTMLDimension(n, "width"), cascade.HTMLDimension(n, "height")
		if n.DataAtom != atom.Iframe {
			x, y := cascade.HTMLDimension(n, "hspace"), cascade.HTMLDimension(n, "vspace")
			c.Margin[1], c.Margin[3], c.Margin[0], c.Margin[2] = x, x, y, y
		}
		if n.DataAtom == atom.Img || n.DataAtom == atom.Input || n.DataAtom == atom.Object {
			if border := cascade.PixelHint(n, "border"); border.Set {
				c.Borders = cssbox.DefaultBorders(int(border.Value), true)
			}
		}
		if n.DataAtom == atom.Marquee {
			return
		}
		align, _ := state.Attr(n, "align")
		switch v := strings.ToLower(align); v {
		case "left", "right":
			c.Float = v
		case "top":
			apply(c, "vertical-align", "top", 16)
		case "texttop":
			c.Vertical = "text-top"
		case "absbottom":
			apply(c, "vertical-align", "bottom", 16)
		case "absmiddle", "abscenter":
			c.Vertical = "middle"
		case "middle", "center":
			c.Vertical = "-webkit-baseline-middle"
		}
	}
}
