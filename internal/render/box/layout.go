package box

import (
	"fmt"
	"image"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/control"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html/atom"
)

// Stats counts work done, to show where second layouts happen.
type Stats struct{ Layouts, Relayouts, Measures, Reused int }

type engine struct {
	positionTrials int
	advances       *memo.Cache[typography.Style, *typography.Advances]
	view           *Box
	page           *Page
	viewport       image.Point
	zoom           float64
	faces          typography.Faces
	crossed        *typography.Crossings // made when first needed
	sizes          map[*Box][2]unit
	known          map[*Box]unit    // content heights found by layout, for their percentages
	areas          map[*Box]unit    // the height of the fixed rows each grid item is in
	passed         map[*Box]*handed // the fixed rows each subgrid is given
	again          *Box             // the grid whose columns are being sized a second time
	// contained holds the inline content of each block, which is measured
	// for its smallest and largest widths and then broken into lines.
	contained map[*Box]*content
	leadings  map[*styles.Inherited]extent
	// older is set for a page whose doctype asks for the line heights of
	// older browsers, where only text gives a line its height.
	older    bool
	implicit bool // the HTML parser supplied the doctype
	// Buffers for the line breaker.
	tokens, items, word []Item
	Stats
}

// input is what a container tells a child about the space it has.
type input struct {
	avail  unit // width of the containing block
	height unit // definite height of the containing block, or -1
	forceW unit // border-box width chosen by the container, or -1
	forceH unit // border-box height chosen by the container, or -1
	// floats is the float context the box sits in, with the context
	// coordinates of its containing block's left edge and its own top.
	// A nil context makes the box start its own.
	floats *floats
	x, y   unit
	// cleared is the first box in this one to go under a float, if its place
	// was worked out with this one's.
	cleared *Box
	shrink  bool     // size an auto width to the content
	loose   bool     // the forced height is not one that percentages inside are of
	sub     *subgrid // the tracks of a subgrid
	span    unit     // the width of the columns around it
}

type key struct {
	avail, height, forceW, forceH unit
	span                          unit
	shrink, loose                 bool
	sub                           string // the tracks of a subgrid
}

// Most boxes are laid out for just one input. Only allocate a map for
// additional sizes, for example when a flex item is measured and stretched.
type fragmentCache struct {
	first    key
	fragment *Fragment
	others   map[key]*Fragment
}

func (c *fragmentCache) get(k key) *Fragment {
	if c == nil {
		return nil
	}
	if c.first == k {
		return c.fragment
	}
	return c.others[k]
}

// key returns the cache key for a layout, if its result depends on nothing
// else. A box among floats depends on where they are, so it is not cached.
func (e *engine) key(b *Box, in input) (key, bool) {
	// Anchor queries and alternative placements can change the used size
	// even when the containing block dimensions stay the same.
	if b.Style.Anchor.Queries() {
		return key{}, false
	}
	if in.floats != nil && (in.forceW < 0 || in.floats.vertical) && !independent(b) && len(in.floats.list) > 0 {
		return key{}, false
	}
	k := key{avail: in.avail, height: -1, forceW: in.forceW, forceH: in.forceH, shrink: in.shrink, loose: in.loose && in.forceH >= 0, span: in.span}
	// The containing height only matters to percentages of it. An anonymous
	// block passes it on to what is on its lines.
	c := b.Style
	if c.Sideways || b.Parent != nil && b.Parent.Style.Sideways || relies(c.Height) || relies(c.MinHeight) || relies(c.MaxHeight) ||
		c.Position == "relative" && (c.Top.DependsOnBase() || c.Bottom.DependsOnBase()) ||
		b.Node == nil && b.Format == Lines || set(c.Height) && b.basisOnly() {
		k.height = in.height
	}
	for axis, s := range b.sub {
		if s != nil {
			k.sub += s.id
			if in.sub != nil && in.sub.axis[axis] != nil {
				k.sub += fmt.Sprint(axis, *in.sub.axis[axis])
			}
		}
	}
	return k, true
}

func space(avail unit) input { return input{avail: avail, height: -1, forceW: -1, forceH: -1} }

// layout sizes a block container and everything in it.
func (e *engine) layout(b *Box, in input) *Fragment {
	k, keyed := e.key(b, in)
	if keyed {
		if f := b.cache.get(k); f != nil {
			e.Reused++
			// The caller writes the fragment's position into it, so each
			// use gets its own copy of the top level. The contents are
			// shared and never changed.
			use := *f
			return &use
		}
	}
	e.Layouts++
	c := b.Style
	u := b.edgesAt(in.avail, in.height)
	f := &Fragment{Box: b, Margin: u.margin, Pad: u.pad, Border: u.border, under: strut{}.with(u.margin[2])}
	if b.sub[0] != nil || b.sub[1] != nil {
		f.sub = &subgrid{}
		if in.sub != nil {
			f.sub.axis = in.sub.axis
		}
	}
	if c.Position == "relative" {
		f.Shift = relative(b, in.avail, in.height)
	}
	for _, k := range b.carried {
		if k.Style.Position == "relative" {
			f.Shift = f.Shift.Add(relative(k, in.avail, in.height))
		}
	}

	// A definite height is known before the children are laid out, so
	// their percentage heights and stretching can use it.
	h := b.knownHeight(in, u)
	if h < 0 && c.Sideways && b.Parent != nil && !b.Parent.Style.Sideways && !b.contains(styles.ContainHeight) && b.verticalFloats() {
		if avail := e.orthogonalHeight(b.Parent, in.height); avail >= 0 {
			lo, hi := e.floatHeights(b, in.avail)
			room := avail - u.inner(0, 2) - u.margin[0] - u.margin[2]
			h = b.contentHeight(c.Height, avail, u, min(hi, max(lo, room)))
		}
	}
	if h < 0 && c.Sideways && b.Kind == Block && !b.Out && !floated(b) && !b.contains(styles.ContainHeight) &&
		b.Parent != nil && b.Parent.Format == Flow && !b.Parent.Style.Sideways && b.verticalText() && b.ratio() == 0 {
		if avail := e.orthogonalHeight(b.Parent, in.height); avail >= 0 {
			h = b.contentHeight(c.Height, avail, u, -1)
			if h < 0 {
				h = e.fitHeight(b, avail, in.height, u, in.avail)
			}
		}
	}
	// A height shared out by a column with none of its own is not one that
	// percentages inside are of. They are of the height the box gives itself.
	base := h
	if in.loose && in.forceH >= 0 {
		free := in
		free.forceH = -1
		base = b.knownHeight(free, u)
	}
	if !b.Replaced && !b.Control && b.Part != TableCell {
		e.know(b, base)
	}
	f.autoBlock = b.Format == FlexRow && c.Sideways && automatic(c.Width) && in.forceW < 0
	if b == e.view && c.Sideways {
		in.forceW = in.avail
		if e.viewport.Y > 0 {
			h = px(e.viewport.Y)
		}
	}
	if h < 0 && c.Sideways && b.Node != nil && b.Node.DataAtom == atom.Select && !b.Control {
		h = px(control.SelectWidth(b.Node, c, e.faces))
	}
	w := e.chooseWidth(b, in, u, h)
	if in.forceW < 0 {
		f.Margin[3] += b.beside(in.avail - u.margin[1] - u.margin[3] - u.inner(1, 3) - w)
	}
	f.least = b.minHeight(in.height, u)
	f.most = b.contentHeight(c.MaxHeight, in.height, u, endless)
	// Cells contribute their full content minimum to the row, even
	// when max-height would clip an ordinary block.
	if b.Part == TableCell {
		f.most = endless
	}
	var legend *Fragment
	lowered := unit(0)
	if b.Legend != nil && c.Sideways {
		// A vertical legend straddles the block-start border. Its excess
		// width was included in the fieldset's intrinsic contribution.
		legend = e.layout(b.Legend, input{avail: w, height: h, forceW: -1, forceH: -1, shrink: true})
		side := b.legendSide()
		border := u.border[side]
		margin := used(b.Legend, w).margin
		size := legend.Size.X + margin[1] + margin[3]
		over := max(0, size-border)
		u.border[side] += over
		f.Border[side] += over
		w = max(0, w-over)
		x := max(0, (border-size)/2)
		if c.VerticalRL {
			x += w + u.inner(1, 3) - u.border[side]
		}
		y := u.border[0] + u.pad[0] + margin[0]
		free := max(0, h-margin[0]-margin[2]-legend.Size.Y)
		switch b.Legend.across() {
		case "right", "end":
			y += free
		case "center":
			y += free / 2
		}
		legend.Pos = pt(x+margin[3], y)
	} else if b.Legend != nil {
		var over unit
		known := h
		if h < 0 && f.most != endless {
			known = f.most // which only matters if the legend is taller
		}
		if legend, over = e.legend(f, w, h, known); b.contains(styles.ContainHeight) {
			// It moves what is in a contained box, whose size it doesn't change.
			f.Border[0] -= over
			lowered, over = over, 0
		}
		u.border[0] += over
		h, f.least = max(min(h, 0), h-over), max(0, f.least-over)
		if f.most != endless {
			f.most = max(0, f.most-over)
		}
	}
	scaled := h < 0 && b.ratio() > 0 && b.Part != TableCell
	if scaled {
		h = b.heightFor(w, u.inner(1, 3), u.inner(0, 2))
	}
	if h >= 0 && in.forceH < 0 {
		h = max(f.least, min(h, f.most))
	}
	f.hard = h >= 0 && in.forceH < 0

	if b.Replaced {
		e.layoutReplaced(f, in, u)
	} else {
		ctx := context{floats: in.floats, x: in.x + f.Margin[3] + u.border[3] + u.pad[3], y: in.y + u.border[0] + u.pad[0], cleared: in.cleared, span: in.span}
		if in.floats != nil && in.floats.vertical {
			ctx = in.verticalContext(b, u)
		} else if in.floats == nil || in.forceW >= 0 || independent(b) {
			ctx = context{floats: &floats{}, root: true}
		}
		f.floatRoot = ctx.root
		var tall unit
		inside := h
		if in.loose && in.forceH >= 0 {
			inside = base
		}
		if b.Node == nil {
			inside = in.height
		}
		// The root element's percentages are of the viewport.
		if b == e.view && e.viewport.Y > 0 {
			inside = px(e.viewport.Y)
		}
		// What is in a contained box is laid out in the size it has without it.
		contained := unit(-1)
		if b.contains(styles.ContainHeight) && !b.Control {
			contained = e.containedHeight(f, w)
			if h < 0 && b.arranges() {
				h = max(f.least, min(contained, f.most))
			}
		}
		if in.loose && in.forceH >= 0 && b.Format == Flow && b != e.view {
			tall, _ = e.contents(f, ctx, w, base, inside)
		} else {
			// The fieldset minimum sizes its outer box. The anonymous
			// flex container inside still has an auto height.
			minimum := f.least
			if h < 0 && b.fieldset() && (b.Format == FlexRow || b.Format == FlexColumn) {
				f.least = 0
			}
			tall, h = e.contents(f, ctx, w, h, inside)
			f.least = minimum
			if !c.Sideways && b.emptyFlex() {
				tall = max(tall, e.emptyFlexLine(b))
				f.tall = tall
			}
		}
		if b.Format != FlexRow && b.Format != Table {
			f.tall = tall // flex rows and tables record their own intrinsic height
		} else if scaled {
			tall = max(tall, f.tall)
		}
		filled := tall
		if contained >= 0 {
			f.tall, tall = contained, contained
		}
		// A limit can be the height of the content.
		if in.forceH < 0 && (b.Format != Table || c.Sideways) && (hugged(c.MinHeight) || hugged(c.MaxHeight)) {
			own := f.tall
			if scaled {
				own = b.heightFor(w, u.inner(1, 3), u.inner(0, 2))
			}
			if hugged(c.MaxHeight) {
				f.most = min(f.most, own)
			}
			if hugged(c.MinHeight) {
				if c.MinHeight.Keyword == value.MinContent && b.verticalText() {
					own = e.breakLines(b, 0, nil).widest
				}
				f.least = max(f.least, own)
			}
			if h >= 0 {
				before := h
				h = max(f.least, min(h, f.most))
				// The first layout measured the intrinsic limit. Stretch
				// and align the lines against the resulting cross size.
				if h != before && b.Format == FlexRow {
					f.Children = f.Children[:0]
					f.tall = 0
					filled = e.row(f, w, h)
				}
			}
		}
		// A box sized by its ratio still grows to hold its content.
		if scaled && !c.ScrollsY() && automatic(c.MinHeight) {
			if b.Format == Grid && tall > h {
				// Its rows are measured with no height to be aligned in.
				f.Children = nil
				tall = e.grid(f, w, -1)
				h = max(h, min(tall, f.most))
				f.Children = nil
				e.grid(f, w, h)
			}
			h = max(h, min(tall, f.most))
		}
		if contained >= 0 && h < 0 {
			h = max(f.least, min(tall, f.most))
		}
		e.finish(f, u, w-f.Lost, h, filled)
		if lowered > 0 {
			f.moveDown(lowered)
			for _, k := range f.Children {
				k.Pos.Y += lowered
			}
		}
		if legend != nil {
			at := len(f.Children)
			if b.Format == Flow || b.Format == Lines {
				at = 0 // its baseline is the first
			}
			f.Children = slices.Insert(f.Children, at, legend)
		}
		if b == e.view || holds(b) {
			flowed := len(f.Children)
			e.positionAt(f, in.y)
			if b == e.view {
				// Positioned boxes that pass the bottom of the page make it longer,
				// unless they are fixed.
				placed := Fragment{Box: b}
				for _, k := range f.Children[flowed:] {
					if k.Box.Style.Position != "fixed" {
						placed.Children = append(placed.Children, k)
					}
				}
				f.Size.Y = max(f.Size.Y, placed.reach().Max.Y)
			}
		}
		keyed = keyed && (ctx.root || len(ctx.floats.list) == 0)
	}
	// A containing grid can still shift shared baseline descendants.
	// Cache the finished outer layout, never these mutable fragments.
	if keyed && (f.sub == nil || len(f.sub.baselines) == 0) {
		f.made = f
		if b.cache == nil {
			b.cache = &fragmentCache{first: k, fragment: f}
		} else {
			if b.cache.others == nil {
				b.cache.others = make(map[key]*Fragment)
			}
			b.cache.others[k] = f
		}
	}
	return f
}

func (b *Box) legendSide() int {
	if b.Style.VerticalRL {
		return 1
	}
	return 3
}

// legend lays out the legend of a fieldset, half way down its top border. A
// legend that is taller than the border adds the rest of its height to it. The
// most that the fieldset can hold is negative if there is no limit.
func (e *engine) legend(f *Fragment, w, h, most unit) (*Fragment, unit) {
	in := space(w)
	in.shrink = true
	in.height = h
	l := e.layout(f.Box.Legend, in)
	border := f.Border[0]
	over := max(0, l.Margin[0]+l.Size.Y+l.Margin[2]-border)
	f.Border[0] += over
	y := l.Margin[0]
	if over == 0 {
		if l.Size.Y <= border {
			y = (border - l.Size.Y) / 2
		} else {
			y = max(border-l.Size.Y, min(0, y))
		}
	}
	f.Caption[0] = max(0, min(over, y+(l.Size.Y-border)/2))
	if most >= 0 && most < over {
		f.Caption[1] = max(0, over-max(most, f.Caption[0]))
		if most == 0 {
			f.Caption[1] = over
		}
	}
	l.Pos = pt(f.Border[3]+f.Pad[3]+l.Margin[3], y)
	return l, over
}

// knownHeight returns the content height a box has whatever is in it, or -1.
func (b *Box) knownHeight(in input, u edges) unit {
	if in.forceH >= 0 {
		return max(0, in.forceH-u.inner(0, 2))
	}
	// A cell's height is a minimum, which its row applies.
	if b.Part == TableCell || in.height < 0 && b.basisOnly() {
		return -1
	}
	return b.contentHeight(b.Style.Height, in.height, u, -1)
}

// basisOnly reports whether a flex item's basis stands in for its height, which
// is then that of its content when the column it is in has no height to share.
func (b *Box) basisOnly() bool {
	d := b.Style.Basis
	return b.Parent != nil && b.Parent.Format == FlexColumn && !b.Out && (set(d) || d.Keyword != 0)
}

// listExtent is the block size of a list box in either writing mode.
func (e *engine) listExtent(b *Box) unit {
	n := b.Node
	line := e.leading(&b.Style.Inherited)
	row := line.rise + line.drop + 2*scaled(px(control.SelectPad), b.Style.Magnified())
	rows := control.ListRows(n)
	if b.Style.FieldContent {
		rows = 0
		for opt := range n.Descendants() {
			if opt.DataAtom == atom.Option {
				rows++
			}
		}
	}
	return row * unit(rows)
}

// chooseWidth returns the width of a box's content area. The height is that
// of its content if it is known, or -1.
func (e *engine) chooseWidth(b *Box, in input, u edges, h unit) unit {
	c := b.Style
	sideways, fill := u.inner(1, 3), u.room(in.avail)
	w := fill
	vertical := c.Sideways && (b.Format == FlexRow || b.Format == FlexColumn || b.Format == Grid && !c.Lanes.On || b.verticalStack()) && (b.Parent == nil || b.Parent.Format != Grid)
	shrink := vertical || b.Kind == Atomic || b.Format == Table || c.Width.Keyword != 0 || floated(b) || in.shrink || b.hugs() && b.across() != "stretch" || b.across() != "" && b.across() != "stretch"
	switch {
	case in.forceW >= 0:
		w = max(0, in.forceW-sideways)
	case set(c.Width):
		w = resolveWidth(c.Width, in.avail)
		if c.BorderBox {
			w = max(0, w-sideways)
		}
	case fills(c.Width):
		w = b.keyword(c.Width, u, in.avail, 0, fill)
	case c.Sideways && b.contains(styles.ContainWidth) && b.Parent != nil && !b.Parent.Style.Sideways && automatic(c.Width):
		_, w = e.containedWidth(b)
	case c.Sideways && b.Node != nil && b.Node.DataAtom == atom.Select && !b.Control:
		w = e.listExtent(b)
	case h >= 0 && b.ratio() > 0:
		w = b.matched(0, h, in.height, u)
		if b.holdsContent() {
			lo, _ := e.content(b)
			w = max(w, lo)
		}
	case h >= 0 && b.verticalFloats() && automatic(c.Width) && b.Parent != nil && b.Parent.Format == Flow && !b.Parent.Style.Sideways:
		w = e.floatAcross(b, nil, fill, h)
	case c.Sideways && b.Format == FlexRow && len(b.Children) > 0 && !c.Wrap && automatic(c.Width):
		// The auto block size of a column is the sum of its hypothetical
		// item sizes, before distributing any free space.
		w = 0
		count := 0
		for _, k := range b.Children {
			if k.Style.Collapsed {
				continue
			}
			it := e.item(k, 0, h, true)
			w += unit(it.Clamp(it.Base))
			count++
		}
		w += horizontalFlexGap(c, 0) * unit(max(0, count-1))
		if b.Legend != nil {
			// The legend sits across the border, outside the flex items.
			_, width := e.outer(b.Legend)
			w += max(0, width-u.border[b.legendSide()])
		}
	case shrink:
		lo, hi := e.content(b)
		if w = max(lo, min(hi, fill)); c.Width.Keyword != 0 {
			w = b.keyword(c.Width, u, in.avail, lo, hi)
		}
	}
	if in.forceW < 0 {
		if h < 0 && b.ratio() > 0 && !set(c.Width) && !fills(c.Width) {
			w = b.matched(w, h, in.height, u)
		}
		lo, hi := e.widths(b, u, in.avail)
		w = max(min(w, hi-sideways), lo-sideways)
	}
	// A table is never narrower than its content.
	if b.Format == Table {
		lo, _ := e.content(b)
		w = max(w, lo)
	}
	return w
}

// layoutReplaced sizes a picture. Only a missing one has anything inside it: as
// much of its alternative text as fits.
func (e *engine) layoutReplaced(f *Fragment, in input, u edges) {
	b := f.Box
	size := e.replaced(b, in, u.inner(1, 3), u.inner(0, 2))
	f.Size = size.Add(pt(u.inner(1, 3), u.inner(0, 2)))
	if b.Kind == Block && in.forceW < 0 {
		f.Margin[3] = u.margin[3] + b.beside(in.avail-u.margin[1]-u.margin[3]-u.inner(1, 3)-size.X)
	}
	e.layoutForeign(f, size)
	if len(b.Children) == 0 {
		return
	}
	lines := e.breakLines(b, size.X, &shape{ctx: context{floats: &floats{}, root: true}, width: size.X, height: size.Y}).lines
	for _, l := range lines {
		if left, right := l.span(); l.Top+l.Height > size.Y || right-left > size.X {
			break
		}
		l.Left += u.border[3] + u.pad[3]
		l.Top += u.border[0] + u.pad[0]
		f.Lines = append(f.Lines, l)
	}
}

// contents lays out what is inside a box, in a content area of width w. It
// returns the height the contents take and the height of the box, which is
// still -1 if it follows from them. Percentage heights on its lines are of the
// height inside. Positions are left relative to the content area.
func (e *engine) contents(f *Fragment, ctx context, w, h, inside unit) (tall, height unit) {
	b := f.Box
	inner, columns, step := w, 1, unit(0)
	if h >= 0 && b.verticalFloats() {
		if ctx.floats.vertical {
			e.placeVerticalFloats(b, f, w, h, ctx)
		} else {
			e.floatAcross(b, f, w, h)
		}
		return h, h
	}
	if b.verticalColumns() {
		return e.verticalColumnLayout(f, w, h), h
	}
	if b.columned() && (b.verticalText() || b.splitVerticalColumns()) && h > 0 && w > 0 {
		each, n, step := columnWidth(b, h)
		if b.Format == Flow {
			_, total := e.stackAcross(f, w, each)
			e.positionSplitInlines(f)
			if !b.Style.FillAuto && f.verticalRows(w, h, each, step, total, n) {
				return h, h
			}
		} else {
			e.verticalLines(f, ctx, w, each)
		}
		f.flowVerticalColumns(w, h, each, step, n)
		return h, h
	}
	if b.columned() {
		inner, columns, step = columnWidth(b, w)
		ctx.span = w
	}
	switch b.Format {
	case Lines:
		if b.Control && b.Style.Sideways && len(b.Children) > 0 {
			room := h
			if room < 0 {
				size, _ := e.control(b, edges{pad: f.Pad, border: f.Border})
				room = max(f.least, min(f.most, size.Y))
			}
			tall = e.verticalLines(f, ctx, w, room)
			break
		}
		if b.verticalText() {
			tall = e.verticalLines(f, ctx, w, h)
			break
		}
		text := e.breakBalanced(b, inner, &shape{ctx: ctx, width: inner, height: inside, rtl: b.Style.RTL})
		f.Lines, f.Pending, f.Children = text.lines, text.pending, text.floats
		f.Inlines = e.inlineRects(f.Lines, inner, inside, false)
		for _, l := range f.Lines {
			tall = l.Top + l.Height
		}
		if ctx.span > 0 {
			e.columnEdges(f)
		}
		tall = e.trimLines(f, tall, text.initialLift, ctx.floats)
		e.positionInlines(f)
		tall = max(tall, text.cleared)
	case Flow:
		if b.verticalStack() {
			tall, _ = e.stackAcross(f, w, h)
			if h < 0 {
				e.fillStack(f, w, max(f.least, min(tall, f.most)))
			}
			break
		}
		if b == e.view {
			h = inside
		}
		tall = e.flow(f, inner, h, ctx)
		e.positionSplitInlines(f)
		if b == e.view {
			// What passes the bottom of the root can be scrolled to.
			h = max(tall, f.reach().Max.Y)
		}
	case FlexRow:
		tall = e.row(f, w, h)
	case Grid:
		tall = e.grid(f, w, h)
	case FlexColumn:
		tall = e.column(f, w, h)
	case Table:
		if tall = e.table(f, w, h); f.hard {
			// Its own height leaves out its captions.
			h += f.Caption[0] + f.Caption[1]
		}
		// Collapsed rows come off even a height the table was given.
		if h = max(h, tall); b.grid.collapsed() {
			h = tall
		}
	}
	// A box that starts a float context grows to hold its floats.
	if ctx.root {
		tall = max(tall, ctx.floats.clear("both"))
	}
	if b.columned() {
		tall = fillColumns(f, columns, step, step-inner, w, tall, h)
	}
	if b.Format != Lines && b.Format != Flow {
		return tall, h
	}
	// The marker of a list item with no text still takes a line.
	if b.Bullet != "" || b.Marker != nil {
		size := e.leading(&b.Style.Inherited)
		// An empty item has a marker line beside preceding floats. An
		// item containing only floats does not move beside its own floats.
		if _, lined := f.firstBaseline(); (lined || len(b.Children) == 0) && ctx.floats != nil && !f.vertical {
			left, right := ctx.floats.span(ctx.x, ctx.x+w, ctx.y, size.rise+size.drop, true)
			f.markerShift = left - ctx.x
			if b.Style.RTL {
				f.markerShift = right - ctx.x - w
			}
		}
		if _, ok := e.lineEnd(f, 1); !ok {
			tall = max(tall, size.rise+size.drop)
		}
		if b.Marker != nil {
			mark := e.float(b.Marker, w, -1).frag
			if f.vertical && len(f.Lines) > 0 {
				// An outside marker precedes the line along its inline axis.
				mark.Pos = pt((f.Lines[0].Height-mark.Size.X)/2, -mark.Size.Y-f.Border[0]-f.Pad[0])
				if b.Style.VerticalRL {
					mark.Pos.X = w - mark.Pos.X - mark.Size.X
				}
				if startsBottom(b.Style) {
					mark.Pos.Y = max(tall, h) + f.Border[2] + f.Pad[2]
				}
				f.Children = append(f.Children, mark)
			} else {
				base, ok := f.firstBaseline()
				if !ok {
					base = size.rise
				}
				rise, ok := mark.baseline(false)
				if !ok {
					rise = mark.Size.Y
				}
				// A tall marker makes room for itself in the first line.
				if down := rise - base; down > 0 && !b.trims(false) {
					for i := range f.Lines {
						f.Lines[i].Top += down
					}
					for i := range f.Inlines {
						f.Inlines[i].Rect.Min.Y += down
						f.Inlines[i].Rect.Max.Y += down
					}
					for _, k := range f.Children {
						k.Pos.Y += down
					}
					base, tall = rise, tall+down
				}
				// A marker is outside the border of its item, not only its text.
				mark.Pos = pt(-mark.Size.X-f.Border[3]-f.Pad[3], base-rise)
				if b.Style.RTL {
					mark.Pos.X = w + f.Border[1] + f.Pad[1]
				}
				mark.Pos.X += f.markerShift
				if !b.trims(true) {
					tall = max(tall, mark.Pos.Y+mark.Size.Y)
				}
				f.Children = append(f.Children, mark)
			}
		}
	}
	if b.Style.ClampAuto && (h >= 0 || f.most < endless) {
		room := h
		if h < 0 {
			room = max(f.most, f.least) // the least height wins over the most
		}
		// Count the lines that fit with their block-end edge trimmed.
		n := 0
		for {
			y, ok := e.lineEnd(f, n+1)
			if !ok {
				n = 0
				break
			}
			if y > room && n == 0 {
				f.Lines = nil
				f.Children = nil
				tall = 0
				break
			}
			if y > room || n > 0 && n == b.Style.LineClamp {
				break
			}
			n++
		}
		if n > 0 {
			tall, _ = e.lineEnd(f, n)
			e.clampLines(f, n, 0, inner, true, b.Style)
		}
	} else if n := b.Style.Clamped(); n > 0 {
		if _, more := e.lineEnd(f, n+1); more {
			// In vertical flow the clamp limits the intrinsic width.
			// The line height measures along X, not along Y.
			if !f.vertical && !b.verticalStack() {
				tall, _ = e.lineEnd(f, n)
			}
			e.clampLines(f, n, 0, inner, b.Style.ClampAny, b.Style)
		}
	}
	return tall, h
}

// settle returns how far align-content moves what is in a block down the space
// it leaves. A ruby annotation is not a block container, so it is not aligned.
func (b *Box) settle(spare unit) unit {
	if b.Node == nil || b.Format != Flow && b.Format != Lines || alignment.Ordinary(b.Style.AlignContent) || b.Style.RubyText() {
		return 0
	}
	return alignment.Offset(b.Style.AlignContent, spare)
}

// finish settles a box's height, which follows its contents if h is -1, and
// moves the contents inside its padding and border.
func (e *engine) finish(f *Fragment, u edges, w, h, tall unit) {
	b := f.Box
	var natural point
	var base unit
	if b.Control {
		natural, base = e.control(b, u)
	}
	if h < 0 {
		h = tall
		if b.Control {
			h = natural.Y
			if b.Style.FieldContent && b.Node.DataAtom == atom.Textarea {
				h = max(h, tall)
			}
		} else if n := b.Node; n != nil && n.DataAtom == atom.Select && !b.Style.Sideways {
			h = e.listExtent(b)
		}
		h = max(f.least, min(h, f.most))
	}
	f.hard = f.hard || h < tall
	origin := pt(u.pad[3]+u.border[3], u.pad[0]+u.border[0])
	// Controls centre their label by default. Explicit align-content
	// distributes the spare space along the block axis.
	alignLabel := func(spare unit) unit {
		if alignment.Ordinary(b.Style.AlignContent) {
			return spare / 2
		}
		offset := alignment.Offset(b.Style.AlignContent, spare)
		if b.Control && b.Node.DataAtom == atom.Input && offset > 0 {
			offset = px(int(pixels(offset)))
		}
		return offset
	}
	switch {
	case base > 0:
		f.Base = origin.Y + alignLabel(h-natural.Y) + base
		if len(f.Lines) > 0 {
			origin.Y = f.Base - f.Lines[0].Top - f.Lines[0].Ascent
		}
	case b.Control && f.vertical && len(f.Lines) > 0:
		if b.Node.DataAtom != atom.Textarea {
			l := &f.Lines[0]
			origin.X += (w-l.Height)/2 - l.Left
		}
	case b.Control && b.Node.DataAtom != atom.Textarea && len(f.Lines) > 0:
		spare := h - tall
		if b.Node.DataAtom == atom.Input {
			spare = max(0, spare) // the label of a short button starts at its top
		}
		origin.Y += alignLabel(spare)
		if b.Node.DataAtom == atom.Select {
			if b.Style.NoAppearance {
				break
			}
			origin.X += scaled(px(control.SelectIndent), b.Style.Magnified())
			// The label gives way to the arrow.
			l, room := &f.Lines[0], max(0, w-scaled(px(control.SelectInset), b.Style.Magnified()))
			if _, right := l.span(); !l.RTL && right > room {
				l.Elided, l.Room = true, room
			}
		} else {
			width := natural.X
			origin.X += max(0, w-width)/2 - f.Lines[0].Left
		}
	case b.Node != nil && b.Node.DataAtom == atom.Button && !b.Style.Sideways && (b.Format == Flow || b.Format == Lines):
		origin.Y += alignLabel(max(0, h-tall))
	case b.Part == TableCell && b.Parent != nil && b.Style.Sideways != b.Parent.Style.Sideways:
		// The row distributes space on the cell's inline axis. Align
		// its contents separately on its own block axis.
		spare := h - tall
		if b.Style.Sideways {
			spare = w - f.blockExtent(w)
		}
		shift := unit(0)
		switch valign(b, b.Parent) {
		case "bottom":
			shift = max(0, spare)
		case "middle":
			shift = max(0, spare) / 2
		}
		if b.Style.Sideways {
			if b.Style.VerticalRL {
				shift = -shift
			}
			origin.X += shift
		} else {
			origin.Y += shift
		}
	case b.Style.Sideways && b.Part != TableCell && (!alignment.Ordinary(b.Style.AlignContent) || b.Node != nil && b.Node.DataAtom == atom.Button) && (b.Format == Flow || b.Format == Lines):
		// Vertical blocks distribute spare width along their block axis.
		extent := tall
		if f.vertical || b.verticalStack() {
			extent = f.blockExtent(w)
		}
		shift := b.settle(w - extent)
		if b.Node != nil && b.Node.DataAtom == atom.Button {
			shift = alignLabel(max(0, w-extent))
		}
		if b.Style.VerticalRL {
			if f.vertical || b.verticalStack() {
				shift = -shift
			} else {
				shift = w - extent - shift
			}
		}
		origin.X += shift
	case b.Part != TableCell:
		// A block taller than a column fragments. Leave its contents
		// at the start so breaks are chosen in normal flow.
		if shift := b.settle(h - tall); shift != 0 {
			if p := b.Parent; p != nil && p.columned() && !b.Out && !b.Style.Unbroken {
				if room := e.given(p); room >= 0 && h > room {
					shift = 0
				}
			}
			origin.Y += shift
		}
	}
	for _, k := range f.Children {
		k.Pos = k.Pos.Add(origin)
	}
	for i := range f.Pending {
		f.Pending[i].at = f.Pending[i].at.Add(origin)
	}
	for i := range f.rules {
		f.rules[i] = f.rules[i].Add(origin)
	}
	if f.cols != nil {
		f.cols.origin = origin
	}
	for i := range f.Lines {
		f.Lines[i].Top += origin.Y
		f.Lines[i].Left += origin.X
	}
	for i := range f.Inlines {
		f.Inlines[i].Rect = f.Inlines[i].Rect.Add(origin)
	}
	f.Size = pt(w+u.inner(1, 3), h+u.inner(0, 2))
}
