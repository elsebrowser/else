package box

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/control"
)

// pending is a positioned box waiting for its containing block, with its
// static position relative to the fragment that is holding it.
type pending struct {
	box         *Box
	staticWidth unit // available line width at a block placeholder
	at          point
	up          bool // the static position is the bottom edge
	rtl         bool // it ends at that position, as it is right to left there
	// in is the flex or grid container it was written in, whose content box
	// starts at that position and aligns it.
	in *Fragment
	// area is the part of a grid it was placed in, if the grid is its
	// containing block. It is then aligned in that.
	area   *rect
	inline *inlineContainer
}

type inlineContainer struct {
	box   *Box
	edges []InlineRect
}

// home returns the box that a box with no offsets is aligned in.
func (p pending) home() rect {
	if p.area != nil {
		return *p.area
	}
	return rect{Min: p.at, Max: p.at.Add(p.in.inside())}
}

// static returns the origin of the border box of a positioned box that has
// no offsets, given its size and margins.
func (p pending) static(size point, m [4]unit, block rect, container *Box) point {
	at := p.at.Add(pt(m[3], m[0]))
	if p.up {
		at.Y = p.at.Y - m[2] - size.Y
	}
	if p.rtl {
		at.X = p.at.X - m[1] - size.X
	}
	if p.in == nil || p.in.Box.Format == Table {
		// A missing default anchor falls back to center in the static rectangle.
		if a := p.box.Style.Anchor; p.staticWidth > 0 && a != nil && a.Center[0] {
			shift := (p.staticWidth - size.X - m[1] - m[3]) / 2
			if p.rtl {
				shift = -shift
			}
			at.X += shift
		}
		return at
	}
	across, down := p.aligned()
	c := p.in.Box.Style
	switch p.in.Box.Format {
	case FlexRow:
		across, down = alone(across), acrossLine(down, c.WrapReverse)
	case FlexColumn:
		if across, down = acrossLine(across, c.WrapReverse), alone(down); !c.Sideways && (down == "left" || down == "right") {
			down = "start"
		}
	}
	home := p.home()
	if p.area != nil {
		// Safe alignment may overflow the selected grid area as long as
		// the margin box still fits in the grid's padding box.
		safe := func(mode string, lo, hi, first, last, total unit, reverse bool) (string, unit, unit) {
			side, ok := strings.CutPrefix(mode, "safe ")
			if !ok {
				return mode, lo, hi
			}
			a, b := safeArea(side, lo, hi, first, last, reverse)
			if total <= b-a {
				return side, lo, hi
			}
			return "start", first, last
		}
		across, home.Min.X, home.Max.X = safe(across, home.Min.X, home.Max.X, p.in.Border[3], p.in.Size.X-p.in.Border[1], size.X+m[1]+m[3], startsRight(c))
		down, home.Min.Y, home.Max.Y = safe(down, home.Min.Y, home.Max.Y, p.in.Border[0], p.in.Size.Y-p.in.Border[2], size.Y+m[0]+m[2], startsBottom(c))
	}
	// With an outer containing block, the static position supplies the
	// alignment point but the containing block limits safe overflow.
	if p.in.Box != container && (p.in.Box.Format == FlexRow || p.in.Box.Format == FlexColumn) && strings.HasPrefix(p.box.Style.AlignSelf, "safe ") {
		across, down = strings.TrimPrefix(across, "safe "), strings.TrimPrefix(down, "safe ")
		// The containing block determines the physical axis for overflow.
		logicalColumn := c.Column != c.Sideways
		if logicalColumn != container.Style.Sideways {
			home.Min.X, home.Max.X = safeArea(across, home.Min.X, home.Max.X, block.Min.X, block.Max.X, c.RTL)
			if size.X+m[1]+m[3] > home.Max.X-home.Min.X {
				across = "start"
				if startsRight(container.Style) != c.RTL {
					across = "end"
				}
			}
		} else {
			home.Min.Y, home.Max.Y = safeArea(down, home.Min.Y, home.Max.Y, block.Min.Y, block.Max.Y, false)
			if size.Y+m[0]+m[2] > home.Max.Y-home.Min.Y {
				down = "start"
				if startsBottom(container.Style) {
					down = "end"
				}
			}
		}
	}
	wide, room := size.X+m[1]+m[3], home.Max.X-home.Min.X
	left := alignment.Start(across, room-wide)
	if p.in.Columns != nil && p.in.Columns.vertical {
		if c.VerticalRL {
			left = room - wide - left
		}
		tall, space := size.Y+m[0]+m[2], home.Max.Y-home.Min.Y
		top := alignment.Start(down, space-tall)
		if startsBottom(c) {
			top = space - tall - top
		}
		return home.Min.Add(pt(m[3]+left, m[0]+top))
	}
	if c.RTL {
		left = room - wide - alignment.Start(alignment.Mirror(across), room-wide)
	}
	return home.Min.Add(pt(m[3]+left, m[0]+alignment.Start(down, home.Max.Y-home.Min.Y-size.Y-m[0]-m[2])))
}

// safeArea expands the static-position rectangle around its alignment
// point until one edge meets the containing block.
func safeArea(mode string, start, end, low, high unit, reverse bool) (unit, unit) {
	switch mode {
	case "center":
		middle := (start + end) / 2
		radius := max(0, min(middle-low, high-middle))
		return middle - radius, middle + radius
	case "end", "flex-end", "right":
		reverse = !reverse
	}
	if reverse {
		return low, end
	}
	return start, high
}

// alone returns how space is shared about the only item in it.
func alone(mode string) string {
	if mode == "space-around" || mode == "space-evenly" {
		return "center"
	}
	return mode
}

// acrossLine returns how a positioned box is aligned across a flex container.
func acrossLine(mode string, reverse bool) string {
	switch mode {
	case "baseline":
		return "start"
	case "last baseline":
		return "end"
	}
	if reverse {
		return alignment.ReverseCross(mode)
	}
	return mode
}

// aligned returns how the container of a positioned box aligns it, across and
// down.
func (p pending) aligned() (across, down string) {
	c := p.in.Box.Style
	if p.in.Columns != nil && p.in.Columns.vertical {
		return verticalAlignment(p.box.Style, c)
	}
	across, down = p.box.selfSide(cmp.Or(p.box.Style.JustifySelf, c.JustifyItems)), itemAlignment(p.box, c.AlignItems)
	justify := c.Justify
	if c.Reverse {
		justify = alignment.ReverseMain(justify, 1)
	}
	switch p.in.Box.Format {
	case FlexRow:
		return justify, down
	case FlexColumn:
		return down, justify
	}
	if l := c.Lanes; l.On {
		if l.FillReverse && c.RowLanes() || l.TrackReverse && !c.RowLanes() {
			across = alignment.ReverseMain(across, 1)
		}
		if l.FillReverse && !c.RowLanes() || l.TrackReverse && c.RowLanes() {
			down = alignment.ReverseMain(down, 1)
		}
	}
	return across, down
}

// room returns the width a positioned box can take where it was written, in
// a containing block between two edges.
func (p pending) room(left, right unit) unit {
	if p.rtl {
		return p.at.X - left
	}
	if p.in == nil || p.in.Box.Format == Table {
		return right - p.at.X
	}
	// Alignment moves the box, so the room is on the sides it can grow to.
	home := p.home()
	start, end := home.Min.X, home.Max.X
	across, _ := p.aligned()
	if p.in.Box.Style.RTL {
		start, end, left, right = -end, -start, -right, -left
		across = alignment.Mirror(across)
	}
	switch across {
	case "center", "space-around", "space-evenly":
		return (end - start) + 2*min(start-left, right-end)
	case "end", "flex-end", "right":
		return end - left
	}
	return right - start
}

// inside returns the size of a fragment's content box.
func (f *Fragment) inside() point {
	return f.Size.Sub(pt(f.Border[1]+f.Border[3]+f.Pad[1]+f.Pad[3], f.Border[0]+f.Border[2]+f.Pad[0]+f.Pad[2]))
}

// holds reports whether a box is the containing block for absolutely
// positioned descendants.
func holds(b *Box) bool {
	return b.Node != nil && b.Style.Places()
}

// raised reports whether a box is in the top layer, as an open modal dialog or
// popover is. It is placed in the window and goes in front of the page, whatever
// it was written in. One in contents that are never seen isn't seen either.
func (b *Box) raised() bool {
	if !b.Out || b.Node == nil {
		return false
	}
	if !b.Style.Overlay {
		return false
	}
	for a := b.Parent; a != nil; a = a.Parent {
		if a.Node != nil && a.Style.Skipped {
			return false
		}
	}
	return true
}

func (b *Box) topOrder() int {
	if !b.raised() {
		return 0
	}
	n := b.Node
	if (n.Data == "::backdrop" || n.Data == "::picker") && n.Parent != nil {
		n = n.Parent
	}
	raw, _ := state.Attr(n, state.TopLayerMark)
	order, _ := strconv.Atoi(raw)
	return max(order, 1)
}

func offset(o styles.Offset, base unit) (unit, bool) {
	v, ok := o.Used(pixels(base))
	if !ok {
		return 0, false
	}
	return units(v), true
}

func relative(b *Box, w, h unit) point {
	c := b.Style
	var p point
	left, hasLeft := offset(c.Left, w)
	right, hasRight := offset(c.Right, w)
	if hasRight && (!hasLeft || b.Parent != nil && startsRight(b.Parent.Style)) {
		p.X = -right
	} else if hasLeft {
		p.X = left
	}
	// Table content can enlarge a row beyond its specified height. Only
	// the specified parent height is a basis for relative insets.
	if b.Parent != nil && (b.Part == TableCell || b.Part == TableRow || b.Part == TableGroup) {
		h = -1
		if d := b.Parent.Style.Height; definite(d) {
			h = resolve(d, 0)
		}
	}
	// An unresolved percentage makes the entire inset auto, including
	// any fixed component of a calc() expression.
	top, hasTop := offset(c.Top, max(h, 0))
	bottom, hasBottom := offset(c.Bottom, max(h, 0))
	hasTop = hasTop && (h >= 0 || !c.Top.DependsOnBase())
	hasBottom = hasBottom && (h >= 0 || !c.Bottom.DependsOnBase())
	if hasBottom && (!hasTop || b.Parent != nil && startsBottom(b.Parent.Style)) {
		p.Y = -bottom
	} else if hasTop {
		p.Y = top
	}
	return p
}

// gather collects the positioned boxes under f that have not been placed.
// It stops at fragments that are containing blocks themselves, taking only
// the fixed boxes they could not place.
func gather(f *Fragment, at point, top bool) []pending {
	var out []pending
	if !top && holds(f.Box) {
		for _, l := range f.Fixed {
			l.at = l.at.Add(at)
			out = append(out, l)
		}
		return out
	}
	origin := at.Add(pt(f.Border[3]+f.Pad[3], f.Border[0]+f.Pad[0]))
	if !f.continued() {
		for _, o := range f.Box.Outs {
			out = append(out, pending{box: o, at: origin, in: f})
		}
	}
	for _, m := range f.Pending {
		m.at = m.at.Add(at)
		out = append(out, m)
	}
	f.each(func(k *Fragment, pos point) {
		// A spanner belongs directly to the multicolumn container.
		// Wait for column layout to move it there.
		if !f.Box.columned() && k.Box.spans() {
			return
		}
		nested := gather(k, at.Add(pos), false)
		// An unpositioned inline-block does not terminate an outer
		// positioned inline's containing block.
		if len(f.Inlines) > 0 && k.Box.Kind == Atomic && !holds(k.Box) {
			var owner *inlineContainer
			for i := range nested {
				m := &nested[i]
				if m.inline != nil || m.box.raised() {
					continue
				}
				for b := k.Box.Parent; b != nil && b.Kind == Inline; b = b.Parent {
					if holds(b) && (m.box.Style.Position != "fixed" || b.Style.Holds()) {
						if owner == nil || owner.box != b {
							owner = &inlineContainer{box: b}
							for _, edge := range f.Inlines {
								if edge.Box.Node == b.Node {
									edge.Rect = edge.Rect.Add(at)
									owner.edges = append(owner.edges, edge)
								}
							}
						}
						m.inline = owner
						break
					}
				}
			}
		}
		out = append(out, nested...)
	})
	return out
}

// An absolutely positioned descendant of the legend belongs to the
// fieldset padding box, outside the anonymous scrolling content box.
func (b *Box) inLegend(child *Box) bool {
	if b.Legend == nil || !child.Out {
		return false
	}
	for up := child.Parent; up != nil && up != b; up = up.Parent {
		if up == b.Legend {
			return true
		}
	}
	return false
}

// position places the positioned boxes whose containing block is f. It runs
// once f has its final size, which is what their offsets and sizes resolve
// against.
func (e *engine) position(f *Fragment) {
	e.positionAt(f, 0)
}

func (e *engine) positionAt(f *Fragment, top unit) {
	f.Fixed = nil
	// The containing block is the padding box, or the viewport at the root.
	block := box(f.Border[3], f.Border[0], f.Size.X-f.Border[1], f.Size.Y-f.Border[2])
	if f.Box == e.view {
		block = box(0, 0, f.Size.X, px(max(e.viewport.Y, 1)))
		if e.viewport.Y == 0 {
			block.Max.Y = f.Size.Y
		}
	}
	var names anchors
	var scrollArea *rect
	waiting := gather(f, point{}, true)
	// Gathering walks direct and nested pending lists separately. For
	// anchor lookup, earlier positioned siblings must be laid out first.
	queries := func(p pending) bool { return p.box.Style.Anchor.Queries() }
	order := func(a, b pending) int {
		if top := cmp.Compare(a.box.topOrder(), b.box.topOrder()); top != 0 {
			return top
		}
		return cmp.Compare(a.box.seq, b.box.seq)
	}
	ordered := slices.ContainsFunc(waiting, queries)
	if ordered {
		slices.SortStableFunc(waiting, order)
	}
	for i := 0; i < len(waiting); i++ {
		p := waiting[i]
		if f.Box != e.view && (p.box.raised() || p.box.Style.Position == "fixed" && !f.Box.Style.Holds()) {
			f.Fixed = append(f.Fixed, p)
			continue
		}
		if p.inline != nil && e.placeInline(f, p, p.inline.box, p.inline.edges) {
			continue
		}
		area := block
		if f.Box.inLegend(p.box) {
			area.Min.Y = px(f.Box.Style.Borders.Widths()[0])
		}
		if f.Columns != nil {
			area = f.area(p.box, block)
			if p.in == f {
				p.area = &area
			}
		}
		old := p.box.Style
		if old.Anchor.Queries() && names == nil {
			names = make(anchors)
			names.collect(e.anchorStrip(f, top), point{}, e.page, true)
		}
		// The root scrolls absolute boxes with the document. Fixed boxes
		// instead use the viewport, regardless of the document's height.
		scrolls := f.Box.Style.ScrollsX() || f.Box.Style.ScrollsY()
		if f.Box == e.view {
			scrolls = old.Position == "absolute"
		}
		if a := old.Anchor; a != nil && area == block && scrolls {
			if _, ok := names.find(p.box, a.Target, a.TargetTree); ok {
				if scrollArea == nil {
					expanded := f.anchorPaddingBox(block)
					scrollArea = &expanded
				}
				area = *scrollArea
			}
		}
		k := e.positioned(p, area, f.Box, names)
		if names != nil {
			names.collect(k, k.Pos.Add(k.Shift), e.page, false)
		}
		f.Children = append(f.Children, k)
		// It can hold fixed boxes that it couldn't place itself.
		nested := gather(k, k.Pos, false)
		if len(nested) > 0 {
			// A nested fixed box can supply the anchor of a later sibling.
			// Keep newly discovered descendants in the same layout order.
			waiting = append(waiting, nested...)
			ordered = ordered || slices.ContainsFunc(nested, queries)
			if ordered {
				slices.SortStableFunc(waiting[i+1:], order)
			}
		}
	}
}

func (e *engine) positionAxes(container *Box) *styles.Computed {
	// The anonymous viewport uses the document element's writing
	// direction for the initial containing block.
	axes := container.Style
	if container == e.view && len(container.Children) > 0 && documentElement(container.Children[0].Node) {
		axes = container.Children[0].Style
	}
	return axes
}

func (e *engine) absolute(p pending, block rect, container *Box) *Fragment {
	c := p.box.Style
	w, h := block.Max.X-block.Min.X, block.Max.Y-block.Min.Y
	u := used(p.box, w)
	left, hasLeft := offset(c.Left, w)
	right, hasRight := offset(c.Right, w)
	top, hasTop := offset(c.Top, h)
	bottom, hasBottom := offset(c.Bottom, h)
	axes := e.positionAxes(container)
	// Reduce the weaker inset before distributing space to margins.
	rtl, up := startsRight(axes), startsBottom(axes)
	if hasLeft && hasRight && left+right > w {
		if rtl {
			left = w - right
		} else {
			right = w - left
		}
	}
	if hasTop && hasBottom {
		if up {
			top = min(top, h-bottom)
		} else {
			bottom = min(bottom, h-top)
		}
	}
	spaceW, spaceH := w-left-right, h-top-bottom
	if !hasLeft && !hasRight && p.area == nil {
		spaceW = p.room(block.Min.X, block.Max.X)
	}
	if !hasTop && !hasBottom && p.area == nil {
		spaceH = block.Max.Y - p.at.Y
		if p.up {
			spaceH = p.at.Y - block.Min.Y
		} else if p.in != nil && p.in.Box.Format != Table {
			home := p.home()
			_, down := p.aligned()
			switch down {
			case "center", "space-around", "space-evenly":
				spaceH = home.Max.Y - home.Min.Y + 2*min(home.Min.Y-block.Min.Y, block.Max.Y-home.Max.Y)
			case "end", "flex-end":
				spaceH = home.Max.Y - block.Min.Y
			}
		}
	}
	if put := e.pin(p.box, u, max(0, spaceW), max(0, spaceH)); put != nil {
		defer put()
		c = p.box.Style
	}
	in := input{avail: max(0, w-left-right), height: h, forceW: -1, forceH: -1, shrink: true}
	auto := func(l styles.Length) bool { return !set(l) }
	// A picture keeps its own size between two offsets, and so does a tick
	// box. Any other control fills the space, as a block does.
	stretches := !p.box.Replaced && !control.Tick(p.box.Node)
	// So does one that is aligned between them.
	aligned := func(v string) bool { return v != "" && v != "normal" && v != "stretch" }
	horizontal, vertical := c.JustifySelf, c.AlignSelf
	if axes.Sideways {
		horizontal, vertical = vertical, horizontal
	}
	if horizontal == "unsafe normal" || horizontal == "safe normal" {
		horizontal = "normal"
	}
	if vertical == "unsafe normal" || vertical == "safe normal" {
		vertical = "normal"
	}
	horizontal = alignment.Self(horizontal, startsRight(c) != rtl)
	vertical = alignment.Self(vertical, startsBottom(c) != up)
	across, down := hasLeft && hasRight && aligned(horizontal), hasTop && hasBottom && aligned(vertical)
	// A table between two offsets is as wide as what is in it.
	if stretches && automatic(c.Width) && hasLeft && hasRight && !across && p.box.Format != Table {
		in.forceW = max(0, w-left-right-u.margin[1]-u.margin[3])
		if inside := u.inner(1, 3); p.box.ratio() > 0 {
			in.forceW = p.box.matched(max(0, in.forceW-inside), p.box.contentHeight(c.Height, h, u, -1), h, u) + inside
		}
		lo, hi := e.widths(p.box, u, w)
		in.forceW = max(lo, min(hi, in.forceW))
	}
	// A ratio gives a box with a width its height.
	if stretches && (automatic(c.Height) && hasTop && hasBottom && !down && p.box.Format != Table && !hugged(c.MaxHeight) || fills(c.Height)) && (p.box.ratio() == 0 || in.forceW < 0 && auto(c.Width)) {
		inside := u.inner(0, 2)
		in.forceH = max(0, h-top-bottom-u.margin[0]-u.margin[2])
		if fills(c.Height) {
			in.forceH = p.box.contentHeight(c.Height, h-top-bottom, u, 0) + inside
		}
		in.forceH = max(p.box.minHeight(h, u), min(in.forceH-inside, p.box.contentHeight(c.MaxHeight, h, u, endless))) + inside
	}
	if in.forceH < 0 && automatic(c.Height) && p.box.verticalText() && p.box.ratio() == 0 {
		in.forceH = e.fitHeight(p.box, spaceH, h, u, w) + u.inner(0, 2)
	}
	// Offsets leave a box less room to fit its content in, but percentages
	// in it are still of the whole of the box it is placed in.
	if plain(p.box) && in.forceW < 0 && auto(c.Width) && c.Width.Keyword == 0 && (hasLeft || hasRight) {
		inside := u.inner(1, 3)
		// The containing block for offsets can differ from the parent
		// used for intrinsic measurement. Wrap at the actual height.
		if height := p.box.knownHeight(in, u); height >= 0 && p.box.verticalText() {
			width, _ := e.verticalWidthAt(p.box, height, c.Clamped())
			in.forceW = width + inside
		} else {
			least, most := e.content(p.box)
			in.forceW = min(max(least, w-left-right-u.margin[1]-u.margin[3]-inside), most) + inside
		}
		lo, hi := e.widths(p.box, u, w)
		in.forceW = max(lo, min(hi, in.forceW))
		in.avail = w
	}
	// A picture is no narrower for its offsets either.
	if !auto(c.Width) || c.Width.Keyword.HasArgument() || p.box.Replaced && (hasLeft || hasRight) {
		in.avail = w
	} else if !hasLeft && !hasRight {
		in.avail = max(0, p.room(block.Min.X, block.Max.X))
		if p.box.Format == Table {
			in.avail = min(in.avail, w)
		}
	}
	f := e.layout(p.box, in)
	if room := spaceH - u.margin[0] - u.margin[2]; in.forceH < 0 && automatic(c.Height) && plain(p.box) && c.Sideways && f.Size.Y > room {
		// Blocks of vertical text wrap in the height that there is for them,
		// down to the least that their content needs.
		in.forceH = max(e.leastHeight(f, h), room)
		f = e.layout(p.box, in)
	}
	// Automatic margins share what is left between two offsets. A box too
	// wide for them still starts at the left one.
	if m := c.Margin; hasLeft && hasRight {
		free := w - left - right - u.margin[1] - u.margin[3] - f.Size.X
		if m[1].Auto && m[3].Auto && free < 0 {
			m[1].Auto, m[3].Auto = !rtl, rtl
		}
		if rtl && !across && !m[1].Auto && !m[3].Auto {
			hasLeft = false
		}
		spare(&u.margin, 3, 1, m[3].Auto, m[1].Auto, free)
	}
	if m := c.Margin; hasTop && hasBottom {
		spare(&u.margin, 0, 2, m[0].Auto, m[2].Auto, h-top-bottom-u.margin[0]-u.margin[2]-f.Size.Y)
	}
	f.Margin = u.margin
	at := p.static(f.Size, u.margin, block, container)
	switch {
	case across:
		at.X = block.Min.X + left + u.margin[3] + within(horizontal, f.Size.X+u.margin[1]+u.margin[3], left, right, w)
		if rtl {
			at.X = block.Max.X - right - u.margin[1] - f.Size.X - within(alignment.Mirror(horizontal), f.Size.X+u.margin[1]+u.margin[3], right, left, w)
		}
	case hasLeft:
		at.X = block.Min.X + left + u.margin[3]
	case hasRight:
		at.X = block.Max.X - right - u.margin[1] - f.Size.X
	}
	switch {
	case down:
		at.Y = block.Min.Y + top + u.margin[0] + within(vertical, f.Size.Y+u.margin[0]+u.margin[2], top, bottom, h)
		if up {
			at.Y = block.Max.Y - bottom - u.margin[2] - f.Size.Y - within(alignment.Mirror(vertical), f.Size.Y+u.margin[0]+u.margin[2], bottom, top, h)
		}
	case hasTop && (!hasBottom || !up):
		at.Y = block.Min.Y + top + u.margin[0]
	case hasBottom:
		at.Y = block.Max.Y - bottom - u.margin[2] - f.Size.Y
	}
	f.Pos = at
	return f
}

// within aligns a box of some size between two offsets, and returns how far from
// the first it goes. One that doesn't fit there can pass them, but stays in the
// containing block unless its alignment is unsafe.
func within(mode string, size, before, after, all unit) unit {
	free := all - before - after - size
	at := alignment.Start(strings.TrimPrefix(mode, "safe "), free)
	if free < 0 && !strings.HasPrefix(mode, "unsafe ") {
		// Negative insets extend the area in which overflow is safe.
		return max(min(at, free+max(0, after)), -max(0, before))
	}
	return at
}

// spare gives free space to the automatic ones of two opposite margins.
func spare(margin *[4]unit, start, end int, autoStart, autoEnd bool, free unit) {
	switch {
	case autoStart && autoEnd:
		margin[start], margin[end] = free/2, free-free/2
	case autoStart:
		margin[start] = free
	case autoEnd:
		margin[end] = free
	}
}

// positionInlines uses the padding edges of the first and last fragments
// of a positioned inline. Do this before the lines are poured into columns
// so the positioned box breaks with its containing block.
func (e *engine) positionInlines(f *Fragment) {
	// Descendants of a nested inline containing block are available
	// as anchors to positioned boxes in an enclosing inline.
	if slices.ContainsFunc(f.Pending, func(p pending) bool { return p.box.Style.Anchor.Queries() }) {
		depth := func(p pending) int {
			d := 0
			for b := p.inlineBlock(); b != nil && b.Kind == Inline; b = b.Parent {
				d++
			}
			return d
		}
		slices.SortStableFunc(f.Pending, func(a, b pending) int { return cmp.Compare(depth(b), depth(a)) })
	}
	remaining := f.Pending[:0]
	for _, p := range f.Pending {
		b := p.inlineBlock()
		if b == nil || b.noStart || b.noEnd || !e.placeInline(f, p, b, f.Inlines) {
			remaining = append(remaining, p)
		}
	}
	f.Pending = remaining
}

func (p pending) inlineBlock() *Box {
	if p.box.raised() {
		return nil
	}
	for b := p.box.Parent; b != nil && b.Kind == Inline; b = b.Parent {
		if holds(b) && (p.box.Style.Position != "fixed" || b.Style.Holds()) {
			return b
		}
	}
	return nil
}

// A block inside an inline splits its lines across anonymous siblings.
// Collect the edges in their common coordinate system before laying out
// children whose containing block spans the split.
func (e *engine) positionSplitInlines(f *Fragment) {
	var edges []InlineRect
	for _, child := range f.Children {
		if len(child.Pending) == 0 || holds(child.Box) || child.Box.Node != nil && len(child.Box.carried) == 0 {
			continue
		}
		pending := slices.Clone(child.Pending)
		child.Pending = pending[:0]
		for _, original := range pending {
			p := original
			b := p.inlineBlock()
			if b == nil && !p.box.raised() {
				for _, inline := range child.Box.carried {
					if p.box.Style.Position == "absolute" || inline.Style.Holds() {
						b = inline
						break
					}
				}
			}
			if b == nil {
				child.Pending = append(child.Pending, original)
				continue
			}
			if edges == nil {
				for _, line := range f.Children {
					if line.Box.Node != nil {
						continue
					}
					for _, in := range line.Inlines {
						in.Rect = in.Rect.Add(line.Pos)
						edges = append(edges, in)
					}
				}
			}
			p.at = p.at.Add(child.Pos)
			if !e.placeInline(f, p, b, edges) {
				child.Pending = append(child.Pending, original)
			}
		}
	}
}

func (e *engine) placeInline(f *Fragment, p pending, b *Box, edges []InlineRect) bool {
	var first, last rect
	found := false
	for _, in := range edges {
		if in.Box.Node != b.Node {
			continue
		}
		if !found {
			first, found = in.Rect, true
		}
		if last.Empty() || !in.Rect.Empty() {
			last = in.Rect
		}
	}
	if !found {
		return false
	}
	border := used(b, 0).border
	left, right := first.Min.X, last.Max.X
	if b.Style.RTL {
		left, right = last.Min.X, first.Max.X
	}
	area := box(left+border[3], first.Min.Y+border[0], right-border[1], last.Max.Y-border[2])
	if b.Style.Sideways {
		left, right = first.Min.X, last.Max.X
		if b.Style.VerticalRL {
			left, right = last.Min.X, first.Max.X
		}
		top, bottom := first.Min.Y, last.Max.Y
		if startsBottom(b.Style) {
			top, bottom = last.Min.Y, first.Max.Y
		}
		area = box(left+border[3], top+border[0], right-border[1], bottom-border[2])
	}
	area.Max.X = max(area.Min.X, area.Max.X)
	area.Max.Y = max(area.Min.Y, area.Max.Y)
	var names anchors
	if p.box.Style.Anchor.Queries() {
		names = make(anchors)
		names.collect(f, point{}, e.page, true)
	}
	f.Children = append(f.Children, e.positioned(p, area, b, names))
	return true
}

// plain reports whether a box is sized by what is in it and nothing else.
func plain(b *Box) bool {
	return !b.Replaced && !b.Control && b.Format != Table && b.ratio() == 0
}
