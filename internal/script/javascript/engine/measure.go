package engine

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	cssparser "github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/formstate"
	parser "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/control"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (d *dom) sheets() (sheet.Sheets, error) {
	root := d.view()
	if err := parser.CheckTree(root); err != nil {
		return nil, err
	}
	w := d.window
	budget := cssparser.MaxBytes
	return sheet.ResolveWithPolicy(root, d.base, &budget, w.ImportLimit, d.fetched, &d.sheetCache, d.upgrade), nil
}

// fetched finds a sheet that came with the page, with what scripts changed.
func (d *dom) fetched(u *url.URL) *content.Document {
	doc := d.window.Sheets[u.String()]
	if text, ok := d.edited[u.String()]; ok && doc != nil {
		edited := *doc
		edited.Body = []byte(text)
		return &edited
	}
	return doc
}

func (d *dom) computedRows(n *html.Node, pseudo string) (any, error) {
	c, ok, err := d.own(n, pseudo)
	if err != nil {
		return nil, err
	}
	src := ""
	if ok {
		src = c.Resolved()
	} else if generatedBox(pseudo) && d.shown(n) != nil {
		src = "content: none"
	}
	return styleRows(cssparser.Declarations(src)), nil
}

func list(names []string) []any {
	out := []any{}
	for _, name := range names {
		out = append(out, name)
	}
	return out
}

// resolved gives the value of a property that computedRows leaves out.
func (d *dom) resolved(n *html.Node, name, pseudo string) (string, error) {
	read := d.own
	if name == "min-width" || name == "min-height" {
		read = d.computed // the parent's style can matter
	}
	c, ok, err := read(n, pseudo)
	if err != nil || !ok {
		return "", err
	}
	if c.Detached() && c.Anchor != nil && (len(c.Anchor.Tries) > 0 || c.Anchor.QueriesProperty(name)) && (name == "min-width" || name == "min-height" || name == "max-width" || name == "max-height") {
		boxes, err := d.sizes(n, false)
		if err != nil {
			return "", err
		}
		shown := d.shown(n)
		if pseudo != "" {
			shown = d.styles.Generated(shown, strings.TrimPrefix(pseudo, "::"))
		}
		if d.applyTry(shown, &c) && !c.Anchor.QueriesProperty(name) {
			switch name {
			case "min-width":
				if c.MinWidth.Set && !c.MinWidth.Auto {
					return c.MinWidth.CSS(), nil
				}
			case "min-height":
				if c.MinHeight.Set && !c.MinHeight.Auto {
					return c.MinHeight.CSS(), nil
				}
			case "max-width":
				return c.MaxWidth.CSS(), nil
			case "max-height":
				return c.MaxHeight.CSS(), nil
			}
		}
		if v := boxes[shown].AnchorValues; v != nil {
			switch name {
			case "min-width":
				if v.MinWidth != "" && v.MinWidth != "auto" {
					return v.MinWidth, nil
				}
			case "min-height":
				if v.MinHeight != "" && v.MinHeight != "auto" {
					return v.MinHeight, nil
				}
			case "max-width":
				return v.MaxWidth, nil
			case "max-height":
				return v.MaxHeight, nil
			}
		}
	}
	if name == "min-width" && (!c.MinWidth.Set || c.MinWidth.Auto && c.MinWidth.Keyword == 0) || name == "min-height" && (!c.MinHeight.Set || c.MinHeight.Auto && c.MinHeight.Keyword == 0) {
		// It is only kept where it can stand for the size of the content.
		boxed := c.Display != style.None && !c.Contents
		for up := d.shown(n).Parent; boxed && up != nil && up.Type == html.ElementNode; up = up.Parent {
			boxed = d.styles[up].Display != style.None
		}
		if boxed {
			if ratio := c.Declared("aspect-ratio"); ratio != "" && ratio != "auto" {
				return "auto", nil
			}
			if parent := d.styles[d.shown(n).Parent]; !c.Detached() && parent.HoldsItems() {
				return "auto", nil
			}
		}
		return "0px", nil
	}
	text := c.Declared(name)
	if text == "" {
		text = c.ResolvedValue(name)
	}
	if name == "background-image" && text == "" && len(c.Backgrounds.Images) == 1 && d.base != nil {
		if src := c.Backgrounds.Images[0].Src; src != "" && !strings.HasPrefix(src, "#") {
			if u, err := d.base.Parse(src); err == nil {
				return "url(" + syntax.StringText(u.String()) + ")", nil
			}
		}
	}
	if strings.Contains(text, "url(") {
		switch name {
		case "background-image":
			for _, layer := range c.Backgrounds.Images {
				if layer.Src != "" {
					return d.addressed(text, layer.Sheet), nil
				}
			}
		case "border-image-source":
			if c.BorderImage != nil {
				return d.addressed(text, c.BorderImage.Sheet), nil
			}
			return d.addressed(text, nil), nil
		case "list-style-image":
			return d.addressed(text, c.ListImage.Sheet), nil
		}
	}
	return text, nil
}

// addressed completes the relative addresses in the computed value of an
// image, which are read against the address of the sheet that has them. The
// value is empty when that sheet is not one whose address is known here.
func (d *dom) addressed(text string, sheet *html.Node) string {
	base := d.base
	if sheet != nil && sheet.DataAtom == atom.Link {
		href, _ := state.Attr(sheet, "href")
		if base = d.upgrade.Resolve(d.base, href); base == nil {
			return ""
		}
	} else if sheet != nil && sheet.DataAtom != atom.Style {
		return ""
	}
	if base == nil {
		return text
	}
	var out strings.Builder
	for {
		at := strings.Index(text, `url("`)
		if at < 0 {
			break
		}
		end := at + 5
		for end < len(text) && text[end] != '"' {
			if text[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(text) {
			break
		}
		address, ok := syntax.Address(text[at:end+1] + ")")
		u, err := base.Parse(address)
		if !ok || err != nil || address == "" || strings.HasPrefix(address, "#") {
			out.WriteString(text[:end+1])
		} else {
			out.WriteString(text[:at] + "url(" + syntax.StringText(u.String()))
		}
		text = text[end+1:]
	}
	out.WriteString(text)
	return out.String()
}

// used gives a length in pixels where scripts read what layout made of it,
// or nil when the computed value stands.
func (d *dom) used(n *html.Node, name string) (any, error) {
	return d.usedFor(n, name, "")
}

func inlineReplaced(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Legend:
		return n.Parent != nil && n.Parent.DataAtom == atom.Fieldset
	case atom.Caption, atom.Col, atom.Colgroup, atom.Thead, atom.Tbody, atom.Tfoot:
		return true
	case atom.Img, atom.Video, atom.Canvas, atom.Iframe, atom.Input:
		return true
	}
	return false
}

func (d *dom) usedFor(n *html.Node, name, pseudo string) (any, error) {
	if d.root(n) != d.nodes[1] {
		return nil, nil
	}
	// Layout has everything as large as it is zoomed, which scripts don't see.
	by := 1.
	pixels := func(v float64) any { return value.FormatNumber(v/by) + "px" }
	sides := []string{"top", "right", "bottom", "left"}
	property, side, _ := strings.Cut(name, "-")
	i := slices.Index(sides, side)
	edge := property == "margin" || property == "padding"
	if edge && i < 0 {
		return nil, nil
	}
	// Absolute margins and padding are already resolved by the cascade.
	// Percentages and auto margins still need the containing box.
	if d.boxes == nil && edge && pseudo == "" {
		c, ok, err := d.own(n, "")
		if err != nil || !ok {
			return nil, err
		}
		if c.Display == style.None || c.Contents || c.Display == style.Inline && !c.Detached() && !inlineReplaced(n) {
			return nil, nil
		}
		if property == "margin" {
			if m := c.Margin[i]; !m.Auto && !m.DependsOnBase() && !c.Anchor.QueriesProperty(name) && (c.Anchor == nil || len(c.Anchor.Tries) == 0) {
				return pixels(m.Evaluate(0)), nil
			}
		} else if p := c.Padding[i]; !p.DependsOnBase() {
			return pixels(max(0, p.Evaluate(0))), nil
		}
	}
	boxes, err := d.sizes(n, name == "transform")
	if err != nil {
		return nil, err
	}
	shown := d.shown(n)
	if pseudo != "" {
		shown = d.styles.Generated(shown, strings.TrimPrefix(pseudo, "::"))
		if shown == nil {
			return nil, nil
		}
	}
	g, boxed := boxes[shown]
	c := d.styles.Laid(shown)
	by = c.Magnified()
	if name == "transform-origin" || name == "transform" {
		if svgShown := shown.Namespace == "svg" && (!boxed || g.Drawn) && (shown.Data != "svg" || shown.Parent != nil && shown.Parent.Namespace == "svg"); svgShown || name == "transform-origin" && c.Display == style.Inline && !c.Detached() && !inlineReplaced(shown) && shown.DataAtom != atom.Svg {
			if c.Display == style.None {
				return nil, nil
			}
			var r [4]float64
			if svgShown && svgMoves[shown.Data] {
				r = d.referenceBox(shown, c.TransformBox, boxes)
			}
			if name == "transform" {
				return c.TransformText(r[2], r[3]), nil
			}
			x, y := r[2]/2, r[3]/2
			if o := c.Origin; o != nil {
				x, y = o[0].Of(r[2]), o[1].Of(r[3])
			} else if svgShown {
				x, y = 0, 0
			}
			if svgShown && !svgMoves[shown.Data] {
				x, y = 0, 0 // It can't be transformed.
			}
			pos := value.FormatNumber(x) + "px " + value.FormatNumber(y) + "px"
			if c.OriginZ != 0 && (!svgShown || svgMoves[shown.Data]) {
				pos += " " + value.FormatNumber(c.OriginZ) + "px"
			}
			return pos, nil
		}
	}
	if !boxed || g.Drawn || c.Display == style.None || c.Contents {
		return nil, nil
	}
	if name == "line-height" {
		if n.DataAtom == atom.Input && c.Line.Set {
			kind, _ := state.Attr(n, "type")
			switch strings.ToLower(kind) {
			case "", "text", "tel", "url", "search", "email", "password":
				up, down := typography.Faces{}.Line(c.LineStyle())
				return pixels(max(float64(up+down), c.Line.CSSPixels(c.Size))), nil
			}
		}
		return nil, nil
	}
	if name == "transform" {
		return c.TransformText(float64(g.Size.X)/by, float64(g.Size.Y)/by), nil
	}
	switch name {
	case "top", "right", "bottom", "left":
		return d.inset(shown, name), nil
	case "grid-template-columns", "grid-template-rows":
		if g.Tracks == nil {
			return nil, nil
		}
		tracks := g.Tracks[0]
		if name == "grid-template-rows" {
			tracks = g.Tracks[1]
		}
		if by != 1 {
			parts := strings.Split(tracks, " ")
			for i, part := range parts {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(part, "px"), 64); err == nil {
					parts[i] = value.FormatNumber(v/by) + "px"
				}
			}
			tracks = strings.Join(parts, " ")
		}
		return tracks, nil
	case "transform-origin", "perspective-origin":
		// The middle of the box, unless the style says where.
		x, y := float64(g.Size.X)/2, float64(g.Size.Y)/2
		o := c.Origin
		if name == "perspective-origin" {
			o = c.PerspectiveOrigin
		}
		if o != nil {
			x, y = o[0].Pixels+o[0].Share*float64(g.Size.X), o[1].Pixels+o[1].Share*float64(g.Size.Y)
		}
		pos := value.FormatNumber(x/by) + "px " + value.FormatNumber(y/by) + "px"
		if name == "transform-origin" && c.OriginZ != 0 {
			pos += " " + value.FormatNumber(c.OriginZ/by) + "px"
		}
		return pos, nil
	}
	if c.Display == style.Inline && !c.Detached() && !inlineReplaced(n) {
		return nil, nil
	}
	parent := d.holder(shown, func(c style.Computed) bool { return !c.Contents && c.Display != style.Inline })
	width, height := d.contentSize(parent)
	around := parent
	// The margins and padding of an absolute box are shares of the padding
	// box of what it is placed in, which need not be its parent.
	if edge && c.Position == "absolute" {
		block := d.holder(shown, func(s style.Computed) bool { return s.Places() })
		width = d.window.Width
		if block != nil && block.Type == html.ElementNode {
			width = d.boxes[block].Client.Dx()
			around = block
		}
	}
	// Percentages in a grid are shares of an area of it, as it was laid out.
	item := around != nil && (d.styles[around].Display == style.Grid || d.styles[around].Display == style.InlineGrid) && c.Position != "fixed"
	switch property {
	case "margin":
		m := c.Margin[i]
		if c.TableCaption && d.styles[parent].Sideways || c.Anchor.QueriesProperty(name) || c.Anchor != nil && len(c.Anchor.Tries) > 0 || item && !m.Auto && m.DependsOnBase() {
			return pixels(float64(g.Margin[i])), nil
		}
		if m.Auto {
			if c.Detached() || parent != nil && (d.styles[parent].Display == style.Flex || d.styles[parent].Display == style.InlineFlex) {
				return pixels(float64(g.Margin[i])), nil
			}
			switch {
			case side == "left" && parent != nil:
				return pixels(float64(max(0, g.Bounds.Min.X-d.boxes[parent].Client.Min.X-d.pad(parent, 3, width)))), nil
			case side == "right" && parent != nil:
				return pixels(float64(max(0, d.boxes[parent].Client.Max.X-g.Bounds.Max.X-d.pad(parent, 1, width)))), nil
			}
			return "0px", nil
		}
		return pixels(m.Evaluate(float64(width))), nil
	case "padding":
		if item && c.Padding[i].DependsOnBase() {
			return pixels(float64(g.Pad[i])), nil
		}
		return pixels(max(0, c.Padding[i].Evaluate(float64(width)))), nil
	case "width", "height":
		specified, base, box := c.Width, width, g.Size.X
		p, b := c.Padding[1].Pixels(width)+c.Padding[3].Pixels(width), c.Borders.Horizontal()
		if name == "height" {
			specified, base, box = c.Height, height, g.Size.Y
			p, b = c.Padding[0].Pixels(width)+c.Padding[2].Pixels(width), c.Borders.Vertical()
		}
		// The CSS size follows the continuous block. Offset dimensions
		// still enclose all fragments, including the gaps between columns.
		if len(g.Rects) > 1 && !g.Client.Empty() && !c.Sideways && c.Display != style.Inline {
			if name == "width" {
				box = g.Client.Dx() + b
			} else {
				box = g.Client.Dy() + b
			}
		}
		if !c.BorderBox {
			box = max(0, box-p-b)
		}
		// Preserve a loaded picture’s fractional height when its natural
		// ratio, rather than a limit on its size, determined the used height.
		if name == "height" && n.DataAtom == atom.Img && (!specified.Set || specified.Auto) && !c.BorderBox && (c.AspectRatio == 0 || c.AutoRatio) {
			if size := d.natural(n); size.X > 0 && size.Y > 0 {
				content := g.Size.X - c.Borders.Horizontal() - c.Padding[1].Pixels(width) - c.Padding[3].Pixels(width)
				if exact := float64(content) * float64(size.Y) / float64(size.X); math.Abs(exact-float64(box)) < 1 {
					return pixels(exact), nil
				}
			}
		}
		// Boxes are laid out on whole pixels, so keep any fraction.
		if specified.Set && !specified.Auto && !specified.Characters {
			if exact := specified.Evaluate(float64(base)); math.Abs(exact-float64(box)) < 1 {
				return pixels(exact), nil
			}
		}
		// One that fits its content has the size that getBoundingClientRect gives.
		used, whole := g.ExactSize[0], g.Size.X
		if name == "height" {
			used, whole = g.ExactSize[1], g.Size.Y
		}
		if exact := float64(box) + used - float64(whole); used > 0 && box > 0 && exact > 0 && math.Abs(used-float64(whole)) < 1 {
			return pixels(exact), nil
		}
		return pixels(float64(box)), nil
	}
	return nil, nil
}

// holder finds the closest ancestor whose style passes, or the document.
func (d *dom) holder(n *html.Node, holds func(style.Computed) bool) *html.Node {
	n = n.Parent
	for n != nil && n.Type == html.ElementNode && !holds(d.styles[n]) {
		n = n.Parent
	}
	return n
}

// pad is the padding on a side of an element, as layout has it.
func (d *dom) pad(n *html.Node, side, width int) int {
	return d.styles[n].Padding[side].Times(d.styles.Magnified(n)).Pixels(width)
}

// contentSize is the size of an element's content box, or the viewport's.
// Percentages refer to that of the block that holds an element.
func (d *dom) contentSize(n *html.Node) (width, height int) {
	if n == nil || n.Type != html.ElementNode {
		return d.window.Width, d.window.Height
	}
	box, s := d.boxes[n].Client, d.styles.Laid(n)
	w := box.Dx()
	return w - s.Padding[1].Pixels(w) - s.Padding[3].Pixels(w), box.Dy() - s.Padding[0].Pixels(w) - s.Padding[2].Pixels(w)
}

func (d *dom) applyTry(n *html.Node, c *style.Computed) bool {
	// The winning fallback may replace a definite inset with an
	// anchor query or auto. Read it from this layout, not the prior frame.
	if a := c.Anchor; a != nil && len(a.Tries) > 0 {
		if choice := d.nextPositions[d.original(n)]; choice.list == a.TryList && choice.index > 0 && choice.index <= len(a.Tries) {
			axes := d.styles[d.boxes[n].OffsetParent]
			c.ApplyPositionTry(a.Tries[choice.index-1], &axes)
			return true
		}
	}
	return false
}

// inset gives how far a positioned box is from a side of what contains it,
// or nil when the computed value stands.
func (d *dom) inset(n *html.Node, side string) any {
	c, box := d.styles.Laid(n), d.boxes[n].Bounds
	d.applyTry(n, &c)
	if v := d.boxes[n].AnchorValues; v != nil && c.Anchor.QueriesProperty(side) {
		i := slices.Index([]string{"top", "right", "bottom", "left"}, side)
		if i >= 0 && v.Definite[i] {
			return value.FormatNumber(v.Insets[i]/c.Magnified()) + "px"
		}
	}
	own, opposite := c.Top, c.Bottom
	switch side {
	case "right":
		own, opposite = c.Right, c.Left
	case "bottom":
		own, opposite = c.Bottom, c.Top
	case "left":
		own, opposite = c.Left, c.Right
	}
	pixels := func(v float64) any { return value.FormatNumber(v/c.Magnified()) + "px" }
	size := func(width, height int) int {
		if side == "left" || side == "right" {
			return width
		}
		return height
	}
	switch c.Position {
	case "relative":
		block := d.holder(n, func(c style.Computed) bool { return !c.Contents && c.Display != style.Inline })
		base := size(d.contentSize(block))
		if v, ok := own.Used(float64(base)); ok {
			return pixels(v)
		}
		v, _ := opposite.Used(float64(base))
		return pixels(0 - v)
	case "sticky":
		scroller := d.holder(n, func(c style.Computed) bool {
			if side == "left" || side == "right" {
				return c.ScrollsX()
			}
			return c.ScrollsY()
		})
		if v, ok := own.Used(float64(size(d.contentSize(scroller)))); ok {
			return pixels(v)
		}
	case "absolute", "fixed":
		block := d.holder(n, func(s style.Computed) bool {
			// Layout holds fixed boxes in the viewport, even inside a transform.
			return c.Position == "absolute" && s.Places()
		})
		area := image.Rect(0, 0, d.window.Width, d.window.Height)
		if block != nil && block.Type == html.ElementNode {
			// The parts of an inline box and the areas of a grid are not measured.
			if s := d.styles[block]; s.Display == style.Inline && !s.Detached() || s.Display == style.Grid || s.Display == style.InlineGrid {
				return nil
			}
			area = d.boxes[block].Client
		}
		if v, ok := own.Used(float64(size(area.Dx(), area.Dy()))); ok && !c.Anchor.QueriesProperty(side) {
			return pixels(v)
		}
		// Alignment can move the box away from a zero inset. Use the
		// axes on which layout actually found and applied an anchor.
		if d.boxes[n].AnchorInsets[size(0, 1)] {
			return "0px"
		}
		margin := func(i int) int { return int(math.Round(c.Margin[i].Evaluate(float64(area.Dx())))) }
		switch side {
		case "top":
			return pixels(float64(box.Min.Y - margin(0) - area.Min.Y))
		case "right":
			return pixels(float64(area.Max.X - box.Max.X - margin(1)))
		case "bottom":
			return pixels(float64(area.Max.Y - box.Max.Y - margin(2)))
		}
		return pixels(float64(box.Min.X - margin(3) - area.Min.X))
	}
	return nil
}

// variable reads a custom property of an element or a pseudo-element.
// Generated content inherits it from the element when it has no box.
func (d *dom) variable(n *html.Node, name, pseudo string) (any, error) {
	c, ok, err := d.own(n, pseudo)
	if err == nil && !ok && generatedBox(pseudo) {
		c, _, err = d.computed(n, "")
	}
	value := c.Variable(name)
	if strings.Contains(strings.ToLower(value), "url(") {
		if items := c.VariableItems(name, value); len(items) > 0 && (items[0] == "<url>" || items[0] == "<image>") {
			value = absolute(value, d.base)
		}
	}
	return value, err
}

func generatedBox(pseudo string) bool { return pseudo == "::before" || pseudo == "::after" }

// computed is the style of an element or one of its pseudo-elements. It is
// false for one that is not shown, or a pseudo-element that is not valid.
func (d *dom) computed(n *html.Node, pseudo string) (style.Computed, bool, error) {
	if strings.HasPrefix(pseudo, ":") && !selector.PseudoElement(pseudo) {
		return style.Computed{}, false, nil
	}
	name, highlighted := selector.HighlightName(pseudo)
	if d.styles == nil || len(d.restyled) > 0 || highlighted && d.highlights[name] == nil {
		sheets, err := d.sheets()
		if err != nil {
			return style.Computed{}, false, err
		}
		d.restyle(sheets)
		if highlighted {
			// Names are the page's to make up, so keep only a few.
			if d.highlights == nil || len(d.highlights) >= 8 {
				d.highlights = map[string]style.Map{}
			}
			d.highlights[name] = style.ReadHighlight(d.view(), sheets, d.window.Width, d.window.Height, name, d.containerSizes)
		}
	}
	images := d.transitionImages[n]
	n = d.shown(n)
	if highlighted {
		c, ok := d.highlights[name][n]
		return c, ok, nil
	}
	c, ok := d.styles[n]
	if !ok || pseudo == "" {
		return c, ok, nil
	}
	part := syntax.ASCIILower(strings.TrimLeft(pseudo, ":"))
	transition, read := selector.TransitionPseudo(pseudo)
	switch part {
	case "first-line":
		read = c.FirstLine == nil
	case "checkmark", "picker-icon", "file-selector-button", "placeholder", "backdrop", "details-content", "first-letter", "marker", "before", "after":
		read = true
	default:
		if read {
			part = transition
		}
	}
	if read && d.styles.Generated(n, part) == nil {
		if d.containerSizes != nil {
			if d.pseudoStyles == nil {
				sheets, err := d.sheets()
				if err != nil {
					return style.Computed{}, false, err
				}
				d.pseudoStyles = style.CompileWithContainers(d.view(), sheets, d.window.Width, d.window.Height, d.containerSizes)
			}
			c, ok = d.pseudoStyles.ReadSnapshot(n, part, d.faces, images)
			return c, ok, nil
		}
		if d.cascade == nil {
			sheets, err := d.sheets()
			if err != nil {
				return style.Computed{}, false, err
			}
			d.compile(sheets)
		}
		c, ok = d.cascade.ReadSnapshot(n, part, d.faces, images)
		return c, ok, nil
	}
	switch part {
	case "before", "after", "backdrop", "details-content":
		c, ok = d.styles.Pseudo(n, pseudo)
	case "first-letter", "first-line", "marker", "before::marker", "after::marker":
		// An element with no rules for these has its own style there.
		if own, styled := d.styles.Pseudo(n, pseudo); styled {
			c = own
		}
	}
	return c, ok, nil
}

// A synchronous read flushes pending DOM changes once. No new resources
// are fetched by the worker, including for links inserted by a script.
func (d *dom) measure(n *html.Node, key string) (any, error) {
	// The root client rectangle is always the viewport. Reading it doesn't
	// require constructing boxes for the rest of the document.
	if (n.DataAtom == atom.Html || n.DataAtom == atom.Svg) && n.Parent == d.nodes[1] {
		switch key {
		case "clientWidth":
			return d.window.Width, nil
		case "clientHeight":
			return d.window.Height, nil
		case "clientTop", "clientLeft":
			return 0, nil
		}
	}
	switch key {
	case "svgMatrix":
		if err := d.layout(nil); err != nil {
			return nil, err
		}
		n = d.shown(n)
		if n == nil {
			return nil, nil
		}
		root := n
		for root.Parent != nil && root.Parent.Namespace == "svg" {
			root = root.Parent
		}
		bounds := d.boxes[root].Bounds
		m := box.SVGMatrix(box.Page{Root: root, Styles: d.styles}, n, float64(bounds.Dx()), float64(bounds.Dy()))
		return []any{m[0], m[3], m[1], m[4], m[2], m[5]}, nil
	case "characters":
		return d.characters(n)
	case "extent":
		return d.extent(n)
	case "currentSrc":
		return d.imageSource(n), nil
	case "naturalWidth":
		return d.natural(n).X, nil
	case "naturalHeight":
		return d.natural(n).Y, nil
	case "settled":
		if !d.settled {
			// Establish the before-change style before load handlers mutate
			// elements, even if scripts have not read layout yet.
			if d.styles == nil {
				if _, _, err := d.computed(n, ""); err != nil {
					return nil, err
				}
			}
			if d.settled = true; len(d.window.Shapes) > 0 || len(d.window.Images) > 0 {
				d.unplace()
			}
		}
		return nil, nil
	case "pictured":
		// One for a picture that has loaded, minus one for one that could
		// not be, and nothing while it isn't known.
		size, known, _, fluid := d.pictured(n)
		switch {
		case !known:
			return 0, nil
		case fluid || size.X > 0 && size.Y > 0:
			return 1, nil
		}
		return -1, nil
	case "reveal":
		return d.reveal(n)
	case "bodyOverflowPropagates":
		styles, err := d.holdingStyles(n)
		if err != nil {
			return false, err
		}
		body := d.shown(n)
		if body == nil || body.Parent == nil {
			return false, nil
		}
		c, root := styles[body], styles[body.Parent]
		return !c.Confined() && !root.Confined() && !root.ClipX && !root.ClipY, nil
	case "rendered":
		return d.unrendered(n)
	case "innerText":
		// Reading rendered text walks the whole subtree. The ancestor-only
		// styles used by the preceding visibility query are not sufficient.
		if d.styles == nil || len(d.restyled) > 0 {
			sheets, err := d.sheets()
			if err != nil {
				return "", err
			}
			d.restyle(sheets)
		}
		return d.innerText(n), nil
	case "animationSkipped":
		styles, err := d.holdingStyles(n)
		if err != nil {
			return nil, err
		}
		for a := d.shown(n); a != nil && a.Parent != nil; {
			a = a.Parent
			c := styles[a]
			if c.Skipped {
				return true, nil
			}
			if c.Skippable {
				original := d.original(a)
				// A disappearing subtree keeps its box for one more frame,
				// but stops dispatching animation events immediately.
				if d.kept[original] && !d.near[original] || d.skips(a, c) {
					return true, nil
				}
			}
		}
		return false, nil
	case "visibility":
		return d.visibility(n)
	case "zoom":
		styles, err := d.holdingStyles(n)
		if err != nil || d.hiddenBy(n, styles) == "none" {
			return 1, err
		}
		c := styles[d.shown(n)]
		return c.Magnified(), nil
	case "magnified":
		if _, _, err := d.computed(n, ""); err != nil {
			return 1, err
		}
		return d.styles.ScrollZoom(d.shown(n)), nil
	}
	// Detached fragments have no boxes in the document layout.
	boxes := d.boxes
	if d.root(n) == d.nodes[1] {
		var err error
		if key == "offsetHeight" && boxes == nil && n.DataAtom == atom.Input {
			if height, ok := d.rangeProbeHeight(n); ok {
				return height, nil
			}
		}
		if boxes == nil {
			switch key {
			case "bounds", "rects", "offsetWidth", "offsetHeight", "offsetTop", "offsetLeft":
				boxes, err = d.sampleTable(n)
				if err != nil {
					return nil, err
				}
			}
		}
		if boxes == nil {
			if boxes, err = d.sizes(n, key == "offsetWidth" || key == "offsetHeight" || key == "clientWidth" || key == "clientHeight"); err != nil {
				return nil, err
			}
		}
	}
	g := boxes[d.shown(n)]
	x, y := d.scrolledBy(d.shown(n))
	rect := func(r image.Rectangle) []any {
		return []any{float64(r.Min.X) - x, float64(r.Min.Y) - y, r.Dx(), r.Dy()}
	}
	clientRect := func(bounds image.Rectangle) []any {
		r := rect(bounds)
		if len(g.Rects) == 1 && !g.Turned && g.ExactSize != [2]float64{} {
			for i, v := range g.ExactSize {
				r[i], r[i+2] = r[i].(float64)+g.Fraction[i], v
			}
		} else if len(g.Rects) == 1 && g.Turned && g.ExactSize != [2]float64{} {
			for i := range 2 {
				r[i], r[i+2] = r[i].(float64)+g.Seen[i], g.Seen[i+2]
			}
		}
		return r
	}
	// These are in the pixels of the element's own zoom, but the page's are not.
	own := func(length int) int { return length }
	if zoom := d.styles.ScrollZoom(d.shown(n)); zoom != 1 {
		own = func(length int) int { return int(math.Round(float64(length) / zoom)) }
	}
	switch key {
	case "anchorScrollAxes":
		if g.AnchorValues != nil {
			return g.AnchorValues.ScrollAxes, nil
		}
		return 0, nil
	case "timelineBounds":
		return rect(g.TimelineBounds()), nil
	case "scrollTarget", "bounds":
		bounds := g.Bounds
		if key == "scrollTarget" {
			bounds = bounds.Sub(g.StickyOffset)
		}
		return clientRect(bounds), nil
	case "fitted":
		if !parser.Drawing(n) {
			return nil, nil
		}
		r, by := d.fitted(n, d.shown(n), g), d.styles.Magnified(d.shown(n))
		return []any{float64(r.Min.X) / by, float64(r.Min.Y) / by, float64(r.Dx()) / by, float64(r.Dy()) / by}, nil
	case "rects":
		result := make([]any, len(g.Rects))
		for i, r := range g.Rects {
			result[i] = clientRect(r)
		}
		return result, nil
	case "offsetParent":
		return d.id(d.original(g.OffsetParent)), nil
	case "clientWidth":
		return own(max(0, g.Inside.X)), nil
	case "clientHeight":
		return own(max(0, g.Inside.Y)), nil
	case "scrollWidth":
		return own(g.Scroll.X), nil
	case "scrollHeight":
		return own(g.Scroll.Y), nil
	case "scrollRange":
		least, most := image.Point{}, image.Pt(max(0, own(g.Scroll.X)-own(g.Inside.X)), max(0, own(g.Scroll.Y)-own(g.Inside.Y)))
		shown := d.shown(n)
		c := d.styles[shown]
		c.PrincipalFlow(shown, d.styles)
		if across, down := c.Moves(); n.DataAtom != atom.Html && !formstate.TextField(n) { // whose text scrolls, whatever its style
			if !across {
				most.X = 0
			}
			if !down {
				most.Y = 0
			}
		}
		if left, up := c.ScrollsBack(); left || up {
			if left {
				least.X, most.X = -most.X, 0
			}
			if up {
				least.Y, most.Y = -most.Y, 0
			}
		}
		return []any{least.X, most.X, least.Y, most.Y}, nil
	case "offsetWidth":
		return own(g.Size.X), nil
	case "offsetHeight":
		return own(g.Size.Y), nil
	case "clientTop", "clientLeft":
		if g.Client == (image.Rectangle{}) || n.DataAtom == atom.Html {
			return 0, nil
		}
		edge := g.Client.Min.Sub(g.Bounds.Min)
		if key == "clientTop" {
			return own(edge.Y), nil
		}
		return own(edge.X), nil
	case "offsetTop":
		return own(g.Offset.Y), nil
	case "offsetLeft":
		return own(g.Offset.X), nil
	}
	return nil, errors.New("unknown geometry property")
}

func (d *dom) svgGeometry(n *html.Node, op, arg string) (any, error) {
	if _, _, err := d.computed(n, ""); err != nil {
		return nil, err
	}
	n = d.shown(n)
	if n == nil {
		return nil, nil
	}
	shape := box.SVGGeometry(box.Page{Root: n, Styles: d.styles}, n)
	if op == "enclose" || op == "intersect" {
		var rect [4]float64
		if count, _ := fmt.Sscanf(arg, "%f,%f,%f,%f", &rect[0], &rect[1], &rect[2], &rect[3]); count != 4 {
			return false, nil
		}
		return box.SVGRegion(box.Page{Root: n, Styles: d.styles}, n, shape, rect, op == "enclose"), nil
	}
	if op == "stroke" || op == "fill" {
		x, y, _ := strings.Cut(arg, ",")
		a, _ := strconv.ParseFloat(x, 64)
		b, _ := strconv.ParseFloat(y, 64)
		if op == "stroke" {
			shape.Fill = false
		} else {
			shape.Reach = 0
		}
		return shape.Contains(a, b), nil
	}
	distance, _ := strconv.ParseFloat(arg, 64)
	var total float64
	var end [2]float64
	for _, line := range shape.Lines {
		for i, p := range line {
			if i > 0 {
				dx, dy := p[0]-end[0], p[1]-end[1]
				length := math.Hypot(dx, dy)
				if op == "point" && length > 0 && distance <= total+length {
					t := max(0, (distance-total)/length)
					return []any{end[0] + t*dx, end[1] + t*dy}, nil
				}
				total += length
			}
			end = p
		}
	}
	if op == "length" {
		return total, nil
	}
	if len(shape.Lines) == 0 {
		return nil, nil
	}
	return []any{end[0], end[1]}, nil
}

// characters gives SVG character positions, advances and vertical extents.
func (d *dom) characters(n *html.Node) (any, error) {
	if _, _, err := d.computed(n, ""); err != nil {
		return nil, err
	}
	n = d.shown(n)
	text := n
	for text != nil && text.Data != "text" {
		text = text.Parent
	}
	found := []any{}
	if text == nil || text.Parent == nil || d.root(n) == nil {
		return found, nil
	}
	for up := n; up != nil; up = up.Parent {
		if c, ok := d.styles[up]; up.Type == html.ElementNode && (!ok || c.Display == style.None) {
			return found, nil
		}
	}
	for _, c := range box.Characters(box.Page{Root: text, Styles: d.styles}, text) {
		for up := c.Node; up != nil; up = up.Parent {
			if up == n {
				found = append(found, []any{c.X, c.Y, c.EndX, c.Up, c.Down})
				break
			}
		}
	}
	return found, nil
}

// svgMoves has the elements of an SVG that can be transformed.
var svgMoves = map[string]bool{
	"g": true, "a": true, "switch": true, "svg": true, "use": true, "text": true, "image": true, "foreignObject": true, "path": true,
	"rect": true, "circle": true, "ellipse": true, "line": true, "polyline": true, "polygon": true, "clipPath": true,
}

// referenceBox is what the percentages of a transform in an SVG are of.
func (d *dom) referenceBox(n *html.Node, name string, boxes map[*html.Node]layout.Geometry) [4]float64 {
	if name != "" && name != "view-box" {
		r, _ := box.Reference(box.Page{Root: n, Styles: d.styles}, n, name)
		return r
	}
	up := n.Parent
	for up != nil && up.Data != "svg" {
		up = up.Parent
	}
	if up == nil {
		return [4]float64{}
	}
	attribute := func(key string) string {
		v, _ := state.Attr(up, key)
		return strings.TrimSpace(v)
	}
	if view, ok := value.ViewBoxNumbers(attribute("viewBox")); ok && len(view) == 4 {
		return [4]float64{2: view[2], 3: view[3]}
	}
	if up.Parent == nil || up.Parent.Namespace != "svg" {
		by := d.styles.Laid(up)
		size := boxes[up].Size
		return [4]float64{2: float64(size.X) / by.Magnified(), 3: float64(size.Y) / by.Magnified()}
	}
	out := d.referenceBox(up, "", boxes)
	for i, key := range []string{"width", "height"} {
		raw := attribute(key)
		if share, ok := strings.CutSuffix(raw, "%"); ok {
			if v, err := strconv.ParseFloat(share, 64); err == nil {
				out[2+i] *= v / 100
			}
		} else if v, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64); err == nil {
			out[2+i] = v
		}
	}
	return out
}

// extent is the box around an element of an SVG in its own coordinates.
func (d *dom) extent(n *html.Node) (any, error) {
	if _, _, err := d.computed(n, ""); err != nil {
		return nil, err
	}
	n = d.shown(n)
	if n == nil || d.root(n) == nil || hides(d.styles, n) {
		return []any{0, 0, 0, 0}, nil
	}
	r, _ := box.Extent(box.Page{Root: n, Styles: d.styles}, n)
	return []any{r[0], r[1], r[2], r[3]}, nil
}

// sized stands for a loaded image, of which the worker has only the size.
type sized struct {
	image.Uniform
	size image.Point
}

func (s *sized) Bounds() image.Rectangle { return image.Rectangle{Max: s.size} }

// loadedPicture stands for a picture of a size, or is nil if it has none.
func loadedPicture(size image.Point, ratio float64, fluid bool) image.Image {
	blank := &image.RGBA{Rect: image.Rectangle{Max: size}}
	switch {
	case fluid && (size.X == 0 || size.Y == 0):
		return &svg.Scalable{RGBA: blank, Natural: svg.Natural{Width: float64(size.X), Height: float64(size.Y), Ratio: ratio, Empty: [2]bool{size.X == 0, size.Y == 0}}}
	case size == image.Point{}:
		return nil
	case fluid:
		return &svg.Scalable{RGBA: blank, Ratio: ratio, Fluid: [2]bool{ratio == 0, ratio == 0}}
	}
	return &sized{size: size}
}

// pictures finds the images on the page that have loaded.
func (d *dom) pictures(root *html.Node, broken map[*html.Node]bool) map[*html.Node]image.Image {
	found := map[*html.Node]image.Image{}
	for n := range root.Descendants() {
		if n.DataAtom == atom.Svg && (n.Parent == nil || n.Parent.Namespace != "svg") {
			found[n] = svg.Outline(func(key string) string {
				v, _ := state.Attr(n, key)
				return v
			}, d.styles[n].Size)
			continue
		}
		if n.DataAtom == atom.Video {
			size := d.videoSizes[d.original(n)]
			if poster, _ := state.Attr(n, "poster"); poster != "" && size.X == 0 {
				size = d.window.Images[d.imageKey(poster)]
			}
			if size.X > 0 {
				found[n] = &sized{size: size}
			}
			continue
		}
		if n.DataAtom != atom.Img && parser.Embedded(n) == "" {
			continue
		}
		if !d.settled && n.DataAtom == atom.Img {
			loading, _ := state.Attr(n, "loading")
			if strings.EqualFold(loading, "lazy") || n.Parent != nil && n.Parent.DataAtom == atom.Picture {
				continue
			}
		}
		size, known, ratio, fluid := d.pictured(n)
		// Keep naturalWidth and naturalHeight oriented. Only layout
		// ignores the orientation of an available same-origin picture.
		if known && d.styles[n].Unturned {
			if doc := d.window.CanvasSources[d.imageKey(d.imageSource(n))]; doc != nil && d.mayRead(n, doc) {
				size = content.TurnedSize(size, content.Orientation(doc.Body, doc.MediaType))
			}
		}
		if known && fluid && (size.X == 0 || size.Y == 0) {
			found[n] = loadedPicture(size, ratio, fluid)
			continue
		}
		if known && size == (image.Point{}) && (n.DataAtom == atom.Img && d.imageSource(n) != "" || n.DataAtom == atom.Input) {
			broken[n] = true
		}
		if img := loadedPicture(size, ratio, fluid); img != nil {
			found[n] = img
		}
	}
	// Generated images are children of pseudo-elements, outside the DOM
	// walk above. Their intrinsic sizes still contribute to layout.
	if len(d.window.Images) != 0 {
		for n := range d.styles {
			if n.DataAtom != atom.Img || n.Parent == nil || !strings.HasPrefix(n.Parent.Data, "::") {
				continue
			}
			if size := d.window.Images[d.styles[n].Picture.Src]; size.X > 0 && size.Y > 0 {
				found[n] = &sized{size: size}
			}
		}
	}
	return found
}

// shapes returns the pictures that floats take their shapes from, once the page
// has loaded.
func (d *dom) shapes(sheets sheet.Sheets) map[style.ImageSource]image.Image {
	if len(d.window.Shapes) == 0 || !d.settled {
		return nil
	}
	found := map[style.ImageSource]image.Image{}
	for _, c := range d.styles {
		if c.ShapeImage == nil || c.ShapeImage.Src == "" {
			continue
		}
		source, base := c.ShapeImage.ImageSource, d.base
		if sheet := sheets[source.Sheet]; sheet != nil {
			base = sheet.URL
		}
		u := weburl.DataURL(strings.TrimSpace(source.Src))
		if u == nil {
			u = d.upgrade.Resolve(base, source.Src)
		}
		if u == nil {
			continue
		}
		if img := d.window.Shapes[u.String()].Image(); img != nil {
			found[source] = img
		}
	}
	return found
}

// natural returns an image's own size, or zero if it has not loaded.
func (d *dom) natural(n *html.Node) image.Point {
	size, _, _, _ := d.pictured(n)
	return size
}

// The script window exposes a device pixel ratio of one.
func (d *dom) imageSource(n *html.Node) string {
	src, _ := state.Attr(n, "src")
	return srcset.Source(n, src, d.window.Width, d.window.Height, 1).URL
}

// imageKey is what a picture is known by, as another element may write its
// address in another way.
func (d *dom) imageKey(src string) string {
	if _, known := d.window.Images[src]; known || src == "" || strings.HasPrefix(src, "data:") {
		return src
	}
	whole := func(src string) string {
		if u := d.upgrade.Resolve(d.base, src); u != nil {
			return u.String()
		}
		return ""
	}
	if d.imagesKeyed != len(d.window.Images) {
		d.imageKeys, d.imagesKeyed = map[string]string{}, len(d.window.Images)
		for key := range d.window.Images {
			if !strings.HasPrefix(key, "data:") {
				d.imageKeys[whole(key)] = key
			}
		}
	}
	if at := whole(src); at != "" && d.imageKeys[at] != "" {
		return d.imageKeys[at]
	}
	return src
}

// pictured is the size of an image's picture, and whether the page has been
// told of it. A picture that could not be loaded has no size.
func (d *dom) pictured(n *html.Node) (image.Point, bool, float64, bool) {
	src := d.imageSource(n)
	if src != "" && d.pendingImages[d.original(n)] == src {
		return image.Point{}, false, 0, false
	}
	if embedded := parser.Embedded(n); embedded != "" {
		src = embedded
	}
	size, known := d.window.Images[d.imageKey(src)]
	_, changed := state.Attr(n, state.FrameMark)
	if !known && (n.DataAtom == atom.Img || changed) {
		data := d.blobImages[n]
		if changed {
			data = src
		}
		if data == "" && strings.HasPrefix(src, "data:image/") && !strings.HasPrefix(src, "data:image/svg+xml") && len(src) <= 4*content.MaxImagePixels {
			u, err := url.Parse(src)
			self, _ := url.Parse(d.window.URL)
			if err == nil && csp.Parse(d.window.Policies).Load(self, u, "img-src", "default-src") {
				data = src
			}
		}
		if data != "" {
			if u, err := url.Parse(data); err == nil {
				if doc := content.InlineImage(u); doc != nil {
					if doc.MediaType == "image/svg+xml" {
						size, ratio, fluid := svg.Dimensions(doc.Body)
						return size, true, ratio, fluid
					}
					if cfg, format, err := image.DecodeConfig(bytes.NewReader(doc.Body)); err == nil {
						size = content.TurnedSize(image.Pt(cfg.Width, cfg.Height), content.Orientation(doc.Body, "image/"+format))
					}
				}
			}
			return size, true, 0, false
		}
	}
	// A script can create an SVG data URL after the broker collected the
	// document's images. It needs no network or raster buffer to measure.
	if !known && len(src) <= 2*content.MaxSVGBytes && strings.HasPrefix(src, "data:image/svg+xml") {
		u, err := url.Parse(src)
		if err != nil {
			return image.Point{}, true, 0, false
		}
		if len(d.window.Policies) > 0 {
			self, err := url.Parse(d.window.URL)
			directive := "img-src"
			if n.DataAtom == atom.Object || n.DataAtom == atom.Embed {
				directive = "object-src"
			}
			if err != nil || !csp.Parse(d.window.Policies).Load(self, u, directive, "default-src") {
				return image.Point{}, true, 0, false
			}
		}
		if doc := content.InlineImage(u); doc != nil && doc.MediaType == "image/svg+xml" {
			size, ratio, fluid := svg.Dimensions(doc.Body)
			return size, true, ratio, fluid
		}
		return image.Point{}, true, 0, false
	}
	if !known && d.settled && d.window.StaticImages && !strings.HasPrefix(src, "data:") {
		if path, _, query := strings.Cut(src, "?"); query {
			size, known = d.window.Images[path]
		}
	}
	ratio, fluid := d.window.SVGAspect[src]
	return size, known, ratio, fluid
}

// maxGlances is how many elements are styled alone before it's likely to be
// quicker to style the whole page once.
const maxGlances = 16

// glance styles only an element and what holds it, unless the whole page has
// been styled or has to be. Scripts often change the page and then measure
// something hidden, again and again.
func (d *dom) glance(n *html.Node, sheets sheet.Sheets) (style.Map, bool) {
	if d.styles != nil || n == nil || d.glances >= maxGlances {
		return nil, false
	}
	d.glances++
	d.compile(sheets)
	held, rules := d.cascade.Holding(n)
	if held.FontMetricsChanged(d.fonts(held, rules, sheets)) {
		return nil, false // Its lengths are in a unit of a font.
	}
	for _, c := range held {
		if c.SizeContainer || c.AnchorContainer || c.StateContainer || c.SelfScrollTimeline {
			return nil, false // The size of these can change the rest.
		}
	}
	return held, true
}

// hides is whether an element or anything that holds it isn't displayed.
func hides(styles style.Map, n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if c, ok := styles[n]; ok && c.Display == style.None {
			return true
		}
	}
	return false
}

// own is computed for a caller that needs no other element's style.
func (d *dom) own(n *html.Node, pseudo string) (style.Computed, bool, error) {
	for up := n; up != nil && up.Parent != nil; up = up.Parent {
		if up.Parent.DataAtom == atom.Audio || up.Parent.DataAtom == atom.Video {
			return style.Computed{}, false, nil
		}
	}
	if pseudo == "" && d.styles == nil {
		sheets, err := d.sheets()
		if err != nil {
			return style.Computed{}, false, err
		}
		if held, ok := d.glance(d.shown(n), sheets); ok {
			c, ok := held[d.shown(n)]
			return c, ok, nil
		}
	}
	return d.computed(n, pseudo)
}

// Measure a table without allocating a style, box and fragment for
// every empty row. Only the queried element has guaranteed geometry.
func (d *dom) sampleTable(n *html.Node) (map[*html.Node]layout.Geometry, error) {
	switch n.DataAtom {
	case atom.Table, atom.Tr, atom.Tbody, atom.Td, atom.Th:
	default:
		return nil, nil
	}
	root := d.nodes[1]
	if d.hiddenFrame || d.outer != nil || len(d.window.Sheets) != 0 || d.view() != root {
		return nil, nil
	}
	if err := parser.CheckTree(root); err != nil {
		return nil, err
	}
	buf := new(box.StyleBuffer)
	tree, selected := buf.SampleRows(root, n)
	if selected == nil {
		return nil, nil
	}
	p := layout.Prepared{Page: &document.Page{DOM: tree, BaseURL: d.base}}
	p.Reuse(buf)
	w, h := d.window.Width, d.window.Height
	p.EnsureViewport(w, h)
	p.Styles.BindFonts(d.fonts(p.Styles, nil, nil))
	boxes, err := p.Measure(w, h)
	return map[*html.Node]layout.Geometry{n: boxes[selected]}, err
}

// Feature tests temporarily attach an out-of-flow control to the root.
// Its intrinsic height needs no document boxes when CSS leaves it alone.
func (d *dom) rangeProbeHeight(n *html.Node) (int, bool) {
	if d.hiddenFrame || d.styles != nil || d.sized != nil || d.outer != nil || control.InputKind(n) != "range" {
		return 0, false
	}
	if n.Parent == nil || d.view() != d.nodes[1] {
		return 0, false
	}
	if n.Parent.DataAtom != atom.Html && n.Parent.DataAtom != atom.Body {
		return 0, false
	}
	sheets, err := d.sheets()
	if err != nil {
		return 0, false
	}
	held, ok := d.glance(n, sheets)
	if !ok {
		return 0, false
	}
	if hides(held, n) {
		return 0, true
	}
	for up := range n.Ancestors() {
		if up.Type == html.ElementNode {
			a := held[up]
			if a.Display != style.Block || a.Sideways || a.Confined() || a.ColumnCount > 0 || a.ColumnWidth.Set || a.Contents || a.Removed {
				return 0, false
			}
		}
	}
	c, ok := held[n]
	if !ok || !c.Detached() || c.Display != style.InlineBlock || c.Contents || c.Removed || c.Confined() || c.Sideways {
		return 0, false
	}
	if c.Magnified() != 1 || c.Anchor != nil || c.NoAppearance || c.FieldContent || c.AspectRatio != 0 || c.Animated() {
		return 0, false
	}
	if c.Height.Set || c.MinHeight.Set || c.MaxHeight.Set || c.Top.Set && c.Bottom.Set {
		return 0, false
	}
	if c.Padding[0].Set || c.Padding[2].Set || c.Borders[0].Width() != 0 || c.Borders[2].Width() != 0 {
		return 0, false
	}
	size, ok := control.Input(n, &c, nil)
	return size.Y, ok
}

// sizes gives the boxes of the page. Those from before some elements were only
// moved do for a caller that needs no more than the sizes, without transforms.
func (d *dom) sizes(n *html.Node, enough bool) (map[*html.Node]layout.Geometry, error) {
	if !enough || d.boxes != nil || d.sized == nil || d.styles == nil {
		err := d.layout(n)
		return d.boxes, err
	}
	sheets, err := d.sheets()
	if err != nil {
		return nil, err
	}
	d.restyle(sheets)
	if hides(d.styles, d.shown(n)) {
		return nil, nil
	}
	return d.sized, nil
}

// unplace drops where everything is.
func (d *dom) unplace() { d.boxes, d.sized, d.scrollPositions, d.scrolling = nil, nil, nil, false }

// shifts is whether two styles of an element differ only in where it is drawn
// and how opaque it is, so that every box keeps its size.
func (d *dom) shifts(n *html.Node, from, to string) bool {
	split := func(text string) (others []cssparser.Declaration, holds bool) {
		others = slices.DeleteFunc(cssparser.Declarations(text), func(d cssparser.Declaration) bool {
			switch d.Name {
			case "transform", "translate", "rotate", "scale":
				holds = strings.Contains(d.Value, "(") && !strings.Contains(d.Value, "var(") && d.Name == "transform" || holds
				return true
			}
			return d.Name == "opacity"
		})
		return others, holds
	}
	old, held := split(from)
	now, holds := split(to)
	if !slices.Equal(old, now) {
		return false
	}
	// A transform can make it what others are placed in, unless it was already.
	if held && holds {
		return true
	}
	for k := range n.Descendants() {
		if c, ok := d.styles[k]; ok && c.Detached() {
			return false
		}
	}
	return true
}

// layout measures the document unless its boxes are current.
func (d *dom) layout(target *html.Node) error {
	if d.hiddenFrame || d.boxes != nil {
		return nil
	}
	root, w := d.view(), d.window
	if d.outer != nil {
		w.Width = max(1, w.Width)
		w.Height = max(1, w.Height)
	}
	sheets, err := d.sheets()
	if err != nil {
		return err
	}
	// A script may be probing the size of a hidden element. It has no
	// geometry, but later reads of other elements still need a layout.
	if held, ok := d.glance(d.shown(target), sheets); ok && hides(held, d.shown(target)) {
		return nil
	}
	d.restyle(sheets)
	if hides(d.styles, d.shown(target)) {
		return nil
	}
	broken := map[*html.Node]bool{}
	pageURL, _ := url.Parse(w.URL)
	p := layout.Prepared{Page: &document.Page{DOM: root, URL: pageURL, BaseURL: d.base}, Sheets: sheets, Styles: d.styles, Images: d.pictures(root, broken), Broken: broken, Shapes: d.shapes(sheets), Width: w.Width, ViewportHeight: w.Height, SkipDistant: w.SkipDistant, Hits: d.hits}
	d.nextPositions = nil
	p.AnchorMotion = d.motion
	p.PositionChoice = d.positionChoice
	priorPositions := d.lastPositions
	if d.scrolling {
		priorPositions = d.scrollPositions
	}
	if len(priorPositions) > 0 {
		p.PreferredPosition = func(n *html.Node, a *style.Anchoring) int {
			prior := priorPositions[d.original(n)]
			if prior.matches(a) {
				return prior.index
			}
			return 0
		}
	}
	if w.SkipDistant {
		for n := range d.anchorHolders {
			if shown := d.shown(n); d.styles[shown].Skippable {
				if p.Shown == nil {
					p.Shown = map[*html.Node]bool{}
				}
				p.Shown[shown] = true
			}
		}
		d.anchorHolders = nil
		p.ExternalAnchor = func(n *html.Node) {
			if d.anchorHolders == nil {
				d.anchorHolders = map[*html.Node]bool{}
			}
			d.anchorHolders[d.original(n)] = true
		}
	}
	for n := range d.kept {
		if p.Shown == nil {
			p.Shown = map[*html.Node]bool{}
		}
		p.Shown[d.shown(n)] = true
	}
	if layoutMemoryPressure() {
		d.scratch = nil
	}
	if d.scratch == nil {
		d.scratch = new(box.StyleBuffer)
	}
	for n := range d.lockedScroll {
		if !d.styles[n].Skipped {
			delete(d.lockedScroll, n)
		}
	}
	p.LockedScroll = func(n *html.Node, inside, scroll image.Point) image.Point {
		if prior, ok := d.lockedScroll[n]; ok {
			return image.Pt(max(inside.X, prior.X), max(inside.Y, prior.Y))
		}
		if d.lockedScroll == nil {
			d.lockedScroll = map[*html.Node]image.Point{}
		}
		d.lockedScroll[n] = scroll
		return scroll
	}
	p.Reuse(d.scratch)
	reclaimLayoutMemory()
	d.boxes, err = p.MeasureWithCleanup(w.Width, w.Height, reclaimLayoutMemory)
	// A frame with no earlier geometry reads is laid out lazily. Commit
	// its first layout once, including a return to the base position.
	if err == nil && d.pendingPositionFrame {
		d.lastPositions = d.nextPositions
		d.pendingPositionFrame = false
	}
	reclaimLayoutMemory()
	return err
}

// scrolled returns how far a script has scrolled the page.
func scrolled(page *html.Node) image.Point {
	by, _ := state.Scrolled(page, 1)
	return by
}

// scrolledBy returns how far the scrolling of the page has moved an element
// of the view. A fixed box stays where it is, and layout has already moved
// what is in a box that scrolls.
func (d *dom) scrolledBy(n *html.Node) (x, y float64) {
	for p := n; p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		if d.styles[p].Position == "fixed" {
			return 0, 0
		}
		if p.Parent != nil && p.Parent.Type == html.DocumentNode {
			x, y, _ = state.ScrollOffset(p)
		}
	}
	return x, y
}

type positionChoice struct {
	list  string
	index int
	rule  style.PositionTry
}

func (p positionChoice) matches(a *style.Anchoring) bool {
	return p.list == a.TryList && p.index > 0 && p.index <= len(a.Tries) && p.rule.SameRule(a.Tries[p.index-1])
}

// A style read between two mutations can force an intermediate layout.
// Only carry the final layout across the frame boundary.
func (d *dom) commitPositions() error {
	// A target may have stopped generating a box for this frame without
	// a geometry read. Don't carry its old fallback across redisplay.
	if d.boxes == nil && len(d.lastPositions) != 0 {
		if err := d.layout(nil); err != nil {
			return err
		}
	}
	d.pendingPositionFrame = d.boxes == nil
	d.scrolling = false
	if d.boxes != nil {
		d.lastPositions = d.nextPositions
		d.scrollPositions = nil
	}
	for _, frame := range d.framed {
		if err := frame.commitPositions(); err != nil {
			return err
		}
	}
	return nil
}

func (d *dom) previousChoice(n *html.Node, list string) int {
	if last := d.lastPositions[n]; last.list == list {
		return last.index
	}
	return 0
}

func (d *dom) positionChoice(node *html.Node, a *style.Anchoring, index int) int {
	n := d.original(node)
	if n == nil {
		return 0
	}
	if index < 0 {
		index = 0
		if last, ok := d.lastPositions[n]; ok && last.matches(a) {
			index = last.index
		}
	}
	if index > 0 {
		if d.nextPositions == nil {
			d.nextPositions = make(map[*html.Node]positionChoice)
		}
		d.nextPositions[n] = positionChoice{a.TryList, index, a.Tries[index-1]}
	} else {
		delete(d.nextPositions, n)
	}
	return index
}

func (d *dom) matchContainer(n *html.Node, query string) (bool, error) {
	sheets, err := d.sheets()
	if err != nil {
		return false, err
	}
	d.restyle(sheets)
	p := layout.Prepared{Page: &document.Page{DOM: d.view(), BaseURL: d.base}, Sheets: sheets, ViewportHeight: d.window.Height, Fonts: d.faces}
	metrics := d.containerSizes
	if metrics == nil {
		metrics = p.ContainerMetrics(d.window.Width, d.styles)
	}
	return style.MatchContainer(d.shown(n), query, d.styles, metrics, d.window.Width, d.window.Height), nil
}
