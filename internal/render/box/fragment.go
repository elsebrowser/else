package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/control"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html/atom"
)

// Fragment is the laid-out form of a block container. Positions are relative
// to the parent's border box, so moving a fragment moves everything in it.
type Fragment struct {
	anchorValues *paint.AnchorValues
	made         *Fragment // the one in the box's cache that this is, or is a copy of
	paddingBasis unit      // intrinsic inline size before resolving orthogonal percentage padding
	floatBands   int       // clearance steps made while sizing a query container
	collapsedEnd bool      // the last in-flow margin is outside this box
	floatRoot    bool      // this box established a new float context during layout
	anchorInsets [2]bool   // automatic insets resolved to zero on each physical axis
	anchorHidden bool      // position-visibility suppresses painting the subtree
	Box          *Box
	Pos          point   // border-box origin within the parent's border box
	Size         point   // border-box size
	Margin       [4]unit // used margins, clockwise from the top, after collapsing
	Pad          [4]unit
	under        strut // the margins that meet at the bottom
	Border       [4]unit
	Children     []*Fragment
	Lines        []Line
	acrossTail   bool
	vertical     bool         // plain text lines whose inline axis is vertical
	Inlines      []InlineRect // one per inline box per line
	Pending      []pending    // positioned boxes written here
	// Shift is a relative-position offset, applied when positions are read.
	Shift point
	line  int // the flex line or grid row it is in
	col   int // and its first grid column
	end   int // and its last grid row
	// Columns and Rows are the tracks of a grid.
	Columns, Rows *scale
	sub           *subgrid
	// least and most limit the height of the content box, and tall is the
	// height of what is in it.
	least, most, tall unit
	// hard marks a height that doesn't follow the contents.
	hard      bool
	autoBlock bool // an auto-width flex column in vertical writing
	// part is set on one piece of a box that is split between columns.
	part *slice
	// rules are the lines between the columns inside.
	rules       []rect
	columnAreas []rect // ::column snap boxes in content coordinates
	// cols is how the columns inside were filled.
	cols *refill
	// Base is the baseline of a text field, which has no lines of its own.
	Base       unit
	columnTrim extent // leading removed at a break between columns
	columnBase unit   // vertical row baseline measured from its left edge
	// Placed is where an inline SVG puts the HTML in it.
	Placed *placing
	// Cropped clips a table cell that has lost some of its rows.
	Cropped bool
	// Behind is what a table cell paints below itself: the backgrounds of its
	// columns, row group and row.
	Behind []backing
	// Lost is the width that collapsed columns take off a table.
	Lost unit
	// Fixed holds fixed boxes found under this fragment that only the
	// viewport can place.
	Fixed []pending
	// Caption is the space captions take above and below a table, outside its
	// border, or a legend above a fieldset.
	Caption     [2]unit
	markerShift unit // inline displacement around floats beside the first line
}

// backing is a part of a table behind a cell, which gives it a place to start.
type backing struct {
	box  *Box
	area rect // from the cell's own corner
}

// each visits the fragments directly inside f, with their border-box
// origins relative to f's own.
func (f *Fragment) each(visit func(*Fragment, point)) {
	for _, k := range f.Children {
		visit(k, k.Pos.Add(k.Shift))
	}
	for _, line := range f.Lines {
		var end unit
		if f.vertical && f.Box.Style.BottomUp {
			_, end = line.span()
		}
		for _, it := range line.Items {
			if k := it.Frag; k != nil {
				x, y := it.X+it.moved.X, line.Ascent-it.rise-it.up+it.moved.Y
				if f.vertical {
					x, y = y, x
					if f.Box.Style.BottomUp {
						y = end - y - it.Width
					} else {
						x = line.Height - x - it.rise - it.drop
					}
				}
				visit(k, pt(line.Left+x+k.Margin[3], line.Top+y+k.Margin[0]).Add(k.Shift))
			}
		}
	}
}

// bounds is the border box with its origin at a point.
func (f *Fragment) bounds(at point) rect {
	return rect{Min: at, Max: at.Add(f.Size)}
}

// decorated is the box to decorate, which leaves out a table's captions.
func (f *Fragment) decorated(at point) decoration.Box {
	b := f.bounds(at)
	b.Min.Y += f.Caption[0]
	b.Max.Y -= f.Caption[1]
	border := f.Box.Style.Borders.Widths()
	if f.part != nil && !(f.Box.Style.Cloned && f.Box.columned()) {
		if f.part.top {
			border[0] = 0
		}
		if f.part.bottom {
			border[2] = 0
		}
	}
	if o := f.Box.spread; o != [4]int{} {
		b.Min.Y, b.Max.X, b.Max.Y, b.Min.X = b.Min.Y-px(o[0]), b.Max.X+px(o[1]), b.Max.Y+px(o[2]), b.Min.X-px(o[3])
		for side := range border {
			if border[side] != 0 || f.Box.Style.Borders[side].Style != "" && f.Box.Style.Borders[side].Style != "none" {
				border[side] += o[side]
			}
		}
	}
	out := painted(b, border, f.Pad)
	if f.Placed != nil {
		out.View = f.Placed.view.Add(out.Bounds.Min)
	}
	if s := f.Box.Style.ClipPath; s != nil && s.Box == "margin-box" {
		out.Margin = snapEdges(f.Margin)
	}
	if f.Box.Legend != nil {
		for _, k := range f.Children {
			if k.Box == f.Box.Legend {
				l := snap(k.bounds(at.Add(k.Pos)))
				if f.Box.Style.Sideways {
					out.Gap = l.Intersect(out.Bounds)
					continue
				}
				// Clear the full thickness of the top border, including
				// any side border that a negatively offset legend overlaps.
				l.Min.Y = out.Bounds.Min.Y
				l.Max.Y = max(l.Max.Y, l.Min.Y+out.Border[0])
				out.Gap = l.Intersect(out.Bounds)
			}
		}
	}
	return out
}

// painted puts a box on whole pixels. Its padding is what puts the edges of
// its content on the nearest ones.
func painted(b rect, border [4]int, pad [4]unit) decoration.Box {
	out := decoration.Box{Bounds: snap(b), Border: border}
	inner := out.PaddingBox()
	exact := box(
		b.Min.X+px(border[3])+pad[3], b.Min.Y+px(border[0])+pad[0],
		b.Max.X-px(border[1])-pad[1], b.Max.Y-px(border[2])-pad[2])
	content := snap(exact)
	out.Exact = [4]float64{pixels(exact.Min.X), pixels(exact.Min.Y), pixels(exact.Max.X), pixels(exact.Max.Y)}
	out.Lost = [2]float64{pixels(b.Min.X) - float64(out.Bounds.Min.X), pixels(b.Min.Y) - float64(out.Bounds.Min.Y)}
	out.Padding = [4]int{content.Min.Y - inner.Min.Y, inner.Max.X - content.Max.X, inner.Max.Y - content.Max.Y, content.Min.X - inner.Min.X}
	return out
}

// baseline returns the distance from the top of the border box to the
// baseline of the last line in normal flow, which is where an inline-block
// sits on its own line. A flex or grid container in it gives its first
// baseline, as in Chrome, unless item is set to line up a flex or grid item by
// its last one.
func (f *Fragment) baseline(item bool) (unit, bool) {
	if f.Box.contains(styles.ContainLayout) {
		return 0, false
	}
	if base := f.Box.base; base != nil {
		for _, k := range f.Children {
			if y, ok := k.baseline(item); k.Box == base && ok {
				return k.Pos.Y + y, true
			}
		}
	}
	if k := f.lead(item); k != nil {
		return k.Pos.Y + k.itemBaseline(item), true
	}
	// A table with nothing in it to line up doesn't move an inline-block
	// around it off its bottom edge.
	if f.Base > 0 && (item || f.Box.Part != TableRow || slices.ContainsFunc(f.Children, func(k *Fragment) bool {
		_, ok := k.baseline(false)
		return ok
	})) {
		return f.Base, true
	}
	// The last line of an earlier column can be lower.
	if f.Box.columned() {
		last := unit(-1)
		for _, line := range f.Lines {
			if !line.Empty {
				last = max(last, line.Top+line.Ascent)
			}
		}
		for _, k := range f.Children {
			if y, ok := k.baseline(item); ok && !k.Box.Out && !floated(k.Box) {
				last = max(last, k.Pos.Y+y)
			}
		}
		return last, last >= 0
	}
	for _, line := range slices.Backward(f.Lines) {
		if !line.Empty {
			return line.Top + line.Ascent, true
		}
	}
	for i := len(f.Children) - 1; i >= 0; i-- {
		k := f.Children[i]
		if k.Box.Out || floated(k.Box) || k.Box.Part == TableCaption || k.Box.Style.Sideways != f.Box.Style.Sideways {
			continue // a table's baselines are those of its rows
		}
		if y, ok := k.baseline(item); ok {
			if k.Box.Style.ClipY && f.Box.Node != nil && f.Box.Node.DataAtom == atom.Button {
				y = max(0, min(k.Size.Y, y))
			}
			return k.Pos.Y + y, true
		}
	}
	return 0, false
}

// Textareas expose their first line on request but sit on their
// margin edge for both auto and last.
func (b *Box) usesBaselineSource() bool {
	if b.Control {
		return b.Node.DataAtom == atom.Textarea && b.Style.BaselineSource == "first"
	}
	return b.Style.BaselineSource != ""
}

// seat returns the distance from the top of the border box to where an
// inline-level box sits on its line's baseline, if that isn't its bottom
// margin edge. An inline-block sits on its last line. One that can scroll, one with
// no lines and a picture sit on their margin edge. A button, a field and a
// menu keep to their text even when clipped, but not a text area, and a
// button with no text sits on the bottom of its content.
func (f *Fragment) seat() (unit, bool) {
	b := f.Box
	button := b.Node != nil && b.Node.DataAtom == atom.Button
	switch {
	case b.Replaced || b.Style.Sideways:
		return 0, false
	case b.contains(styles.ContainLayout):
		// Chrome puts these controls on the bottom of their content.
		return f.Size.Y - f.Pad[2] - f.Border[2], button || b.Control && b.Node.DataAtom == atom.Select
	case b.usesBaselineSource(),
		len(f.Children) > 0 && (b.Format == FlexRow || b.Format == FlexColumn || b.Format == Grid):
		// Explicit sources can select a line even inside a scroll container.
		return f.alignedBaseline(b.Style.BaselineSource == "last")
	case b.Format == Table:
		return f.firstBaseline()
	case b.Style.ScrollsY() && !button && (!b.Control || b.Node.DataAtom == atom.Textarea):
		return 0, false
	}
	if b.Control && b.Node.DataAtom == atom.Input {
		switch control.InputKind(b.Node) {
		case "color":
			return f.Size.Y - f.Pad[2] - f.Border[2], true
		case "checkbox", "radio":
			return f.Size.Y, !b.Style.NoAppearance
		}
	}
	if y, ok := f.baseline(false); ok {
		return y, true
	}
	return f.Size.Y - f.Pad[2] - f.Border[2], button
}

// firstBaseline returns the first baseline in a fragment, if it has one.
func (f *Fragment) firstBaseline() (unit, bool) {
	if f.Box.contains(styles.ContainLayout) {
		return 0, false
	}
	if k := f.lead(false); k != nil {
		return k.Pos.Y + k.itemBaseline(false), true
	}
	if (f.Box.Part == TableRow || f.Box.Control) && f.Base > 0 {
		return f.Base, true // a field has one even with no text in it
	}
	// The first line of a later column can be higher.
	columns := f.Box.columned()
	first := endless
	for _, line := range f.Lines {
		if !line.Empty {
			if first = min(first, line.Top+line.Ascent); !columns {
				return first, true
			}
		}
	}
	for _, k := range f.Children {
		if k.Box.Out || floated(k.Box) || k.Box.Part == TableCaption {
			continue
		}
		if y, ok := k.firstBaseline(); ok {
			if first = min(first, k.Pos.Y+y); !columns {
				return first, true
			}
		}
	}
	if first < endless {
		return first, true
	}
	return 0, false
}

// lead returns the item that gives a flex or grid container its baseline: one
// that is aligned by its baseline in the first or last line, or else the
// first or last item. It is nil for any other box and with no items.
func (f *Fragment) lead(last bool) *Fragment {
	b := f.Box
	kids := f.Children
	// Layout appends a fieldset legend after its flex or grid items.
	if b.Legend != nil && len(kids) > 0 && kids[len(kids)-1].Box == b.Legend {
		kids = kids[:len(kids)-1]
	}
	if len(kids) == 0 || b.Format != FlexRow && b.Format != FlexColumn && b.Format != Grid {
		return nil
	}
	if b.Style.Lanes.On && f.Rows != nil {
		if last {
			return f.Rows.lead[1]
		}
		return f.Rows.lead[0]
	}
	at := 0
	if last != (b.Format != Grid && b.Style.Reverse) {
		at = len(kids) - 1
	}
	if b.Format == FlexColumn && !b.Style.Sideways && !b.Style.Wrap {
		return kids[at]
	}
	line := kids[at].line
	if b.Format != Grid {
		// The lines of a flex container are counted from where they are
		// seen to start, and so are the items in the line.
		line = kids[0].line
		if last != b.Style.WrapReverse {
			line = kids[len(kids)-1].line
		}
		at = -1
		for i, k := range kids {
			if k.line == line && (at < 0 || last != b.Style.Reverse) {
				at = i
			}
		}
	}
	if b.Format == Grid {
		// The items of a grid are counted by row and then by column,
		// whatever their order in the document.
		at = -1
		for i, k := range kids {
			if k.Box.Out {
				continue
			}
			o := k
			if at >= 0 {
				o = kids[at]
			}
			if last && (k.end > o.end || k.end == o.end && k.col >= o.col) || !last && (at < 0 || k.line < o.line || k.line == o.line && k.col < o.col) {
				at = i
			}
		}
		if at < 0 {
			return nil
		}
		if line = kids[at].line; last {
			line = kids[at].end
		}
	}
	for _, k := range kids {
		if k.Box.Out || k.line > line || k.end < line {
			continue
		}
		// An item is aligned by its first baseline in its first row and by
		// its last in its last.
		if mode := itemAlignment(k.Box, b.Style.AlignItems); mode == "baseline" && k.line == line || mode == "last baseline" && k.end == line {
			return k
		}
	}
	if b.Format == Grid {
		// The next item in the row stands in for one with nothing to give.
		best := (*Fragment)(nil)
		for _, k := range kids {
			if k.Box.Out || k.Box.Replaced || !last && k.line != line || last && k.end != line {
				continue
			}
			_, ok := k.firstBaseline()
			if ok && (best == nil || last == (k.col > best.col)) {
				best = k
			}
		}
		if best != nil {
			return best
		}
	}
	return kids[at]
}

// itemBaseline returns the first or last baseline of a flex or grid item. One with no
// text sits on the bottom of its border box.
func (f *Fragment) itemBaseline(last bool) unit {
	// Vertical lines cannot supply an alphabetic baseline to a
	// horizontal inline grid. Use the item's block-end border edge.
	if f.Box.Style.Sideways && f.Box.Parent != nil && f.Box.Parent.Format == Grid && !f.Box.Parent.Style.Sideways {
		return f.Size.Y
	}
	if !f.Box.Replaced {
		if y, ok := f.alignedBaseline(last); ok {
			return y
		}
	}
	return f.Size.Y
}

func (f *Fragment) alignedBaseline(last bool) (unit, bool) {
	var y unit
	var ok bool
	if last {
		y, ok = f.baseline(true)
	} else {
		y, ok = f.firstBaseline()
	}
	if f.Box.Style.ClipY {
		y = max(0, min(f.Size.Y, y))
	}
	return y, ok
}
