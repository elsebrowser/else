package box

import (
	"cmp"
	"image/color"
	"math"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// layer is a box and the contents that paint with it as a unit: a stacking
// context, or a positioned box, float, inline-block or flex or grid item,
// which paint like one.
type layer struct {
	z      int
	source *Box
	flow   []piece  // the box itself, then what is in its flow
	floats []*layer // in tree order
	// stacked holds the positioned boxes and contexts to order by z-index.
	// Only a stacking context has any, as the others pass theirs up to it.
	stacked []*layer
	// front is set on a layer that stays put while the page scrolls.
	front bool
	// grip is a box whose resize grip goes over what is stacked in it.
	grip *piece
	// inline is an inline box with a z-index, whose part of the lines of the
	// only piece in the flow is the whole layer.
	inline *Box
	*moving
	first map[*Fragment]firstLine // shared by every layer
}

// firstLine is how ::first-line changes the colour of the text in the block that
// has the line. An inline box with a colour of its own keeps it. The background
// of the line is under the inline boxes on it.
type firstLine struct {
	from, to color.RGBA
	style    *styles.Computed
	node     *html.Node
}

// firstLined returns the fragment with a block's first line, which can be in a
// block inside it.
func (f *Fragment) firstLined() *Fragment {
	if len(f.Lines) > 0 {
		return f
	}
	for _, k := range f.Children {
		if b := k.Box; b.Out || floated(b) || b.Control || b.Format != Flow && b.Format != Lines {
			continue
		}
		if line := k.firstLined(); line != nil {
			return line
		}
	}
	return nil
}

// moving is what doesn't simply scroll with the page.
type moving struct {
	contents func(*html.Node) bool // whether display: contents leaves an element without a box
	ordered  bool                  // a flex or grid item changes paint order
	scrolls  map[*html.Node]paint.Scroller
	still    map[*html.Node]bool
	view     rect // the window
	snaps    []*paint.SnapPort
	pins     map[*html.Node]*Pin // of the page, when it is painted at every scroll position
	commands int
	unseen   bool            // measure what is never painted too
	contexts map[*Box]*layer // the stacking contexts made so far
	late     []detached
	only     func(b, in *Box) bool // leaves out other boxes in one, if set
}

// detached is a positioned box to stack in a context that is inside the box it
// is placed in, such as a fixed box in a sticky header.
type detached struct {
	f *Fragment
	p spot
}

// enclosed reports whether a stacking context comes between a positioned box
// and the box it is placed in.
func enclosed(b, holder *Box) bool {
	for a := b.Parent; a != nil && a != holder; a = a.Parent {
		item := !a.Out && a.Parent != nil && a.Parent.arranges()
		if _, _, isolated := a.Style.Stacking(item); isolated || a.faded {
			return true
		}
	}
	return false
}

// arranges reports whether the children of a box are flex or grid items.
func (b *Box) arranges() bool {
	return b.Format == FlexRow || b.Format == FlexColumn || b.Format == Grid
}

// piece is one fragment in a layer's flow.
type piece struct {
	f          *Fragment
	own, inner spot
	atoms      map[*Fragment]*layer // inline-blocks on its lines
	marker     *layer               // beside its first line
	items      []*layer             // of a flex or grid container
	scroll     *paint.Scroller      // of a box that scrolls
	skip       bool                 // its contents are not to be seen
	first      *firstLine           // of its first line, if that has a style
	gripped    bool                 // its resize grip is a layer of its own
	lifted     bool                 // some of its inline boxes are layers of their own
}

func (r *Result) layers() *layer { return r.layersOf(nil) }

// layersOf finds the layers of some boxes, which only has to allow along with all
// that they are in, or of the whole page.
func (r *Result) layersOf(only func(b, in *Box) bool) *layer {
	root := &layer{moving: &moving{only: only, contents: func(n *html.Node) bool { c := r.page.Styles[n]; return c.Contents }, scrolls: r.page.Scroll, still: r.front(), unseen: r.page.GeometryOnly, contexts: map[*Box]*layer{}}, first: map[*Fragment]firstLine{}}
	root.flow = r.flow
	// Rows and row groups create fragments outside engine.layout.
	// Most fragments contribute one piece. Avoid repeatedly copying the
	// entire flow on a long page, but bound the estimate for relayouts.
	if root.flow == nil {
		root.flow = make([]piece, 0, min(r.Stats.Layouts+r.tableParts, 16<<10))
	}
	start := spot{at: r.Root.Pos, root: true, windowSize: whole(r.e.viewport)}
	root.view.Max = whole(r.e.viewport)
	if r.page.Sticky {
		root.pins = map[*html.Node]*Pin{}
		for i := range r.pins {
			root.pins[r.pins[i].Node] = &r.pins[i]
		}
	} else if root.view.Max.Y > 0 {
		view := root.view
		for node, scroll := range root.scrolls {
			if node.Parent != nil && node.Parent.Type == html.DocumentNode {
				if r.page.Layers {
					view = view.Add(whole(scroll.Offset))
				} else {
					start.at = start.at.Sub(whole(scroll.Offset))
				}
				break
			}
		}
		start.port = &view
	}
	root.snapPage(r, &start)
	root.add(r.Root, start, root)
	// The first in the document goes first, as it can hold the context of
	// another. Stacking one can add others that are inside it.
	for len(root.late) > 0 {
		first := 0
		for i, d := range root.late {
			if d.f.Box.seq < root.late[first].f.Box.seq {
				first = i
			}
		}
		d := root.late[first]
		root.late = slices.Delete(root.late, first, first+1)
		context := root
		if !d.f.Box.raised() {
			context = root.around(d.f.Box)
		}
		root.clipFixed(&d)
		context.stack(d.f, d.p)
	}
	for _, port := range root.snaps {
		slices.SortStableFunc(port.Areas, func(a, b paint.SnapArea) int { return cmp.Compare(a.Order, b.Order) })
	}
	return root
}

// clipFixed clips a fixed box to the clip-path rectangles around it, which don't
// hold it. The shapes that need a picture of their own have it in that already.
func (root *layer) clipFixed(d *detached) {
	if d.f.Box.Style.Position != "fixed" || d.f.Box.raised() {
		return
	}
	for a := d.f.Box.Parent; a != nil && !holds(a); a = a.Parent {
		unit := root.contexts[a]
		if a.Style.ClipPath == nil || a.Node == nil || unit == nil || len(unit.flow) == 0 || unit.flow[0].f.Box != a {
			continue
		}
		from := unit.flow[0]
		by := from.own
		by.clip = nil
		for c := range decoration.Clips(a.Style) {
			area, _ := decoration.Clip(c, from.f.decorated(from.own.at))
			by.narrow(area)
		}
		if area := by.clip; area != nil {
			if d.p.clip != nil {
				*area = area.Intersect(*d.p.clip)
			}
			d.p.clip = area
		}
	}
}

// around returns the stacking context that a box is in. An inline box that is
// one has no fragment to make it, so it is made for the first box to need it.
func (root *layer) around(b *Box) *layer {
	for a := b.Parent; a != nil; a = a.Parent {
		if c := root.contexts[a]; c != nil {
			return c
		}
		if z, _, isolated := a.Style.Stacking(false); a.Kind == Inline && isolated {
			outer := root.around(a)
			unit := &layer{z: z, source: a, moving: root.moving, first: root.first}
			outer.stacked = append(outer.stacked, unit)
			root.contexts[a] = unit
			return unit
		}
	}
	return root
}

// stack puts a positioned box or a stacking context in the context l.
func (l *layer) stack(f *Fragment, p spot) {
	b := f.Box
	z, _, isolated := b.Style.Stacking(false)
	if b.raised() {
		z, isolated = math.MaxInt, true
	}
	unit := &layer{z: z, source: b, moving: l.moving, first: l.first}
	l.stacked = append(l.stacked, unit)
	if isolated || b.faded {
		unit.front = l.still[b.Node]
		l.contexts[b] = unit
		l = unit
	}
	unit.add(f, p, l)
}

// add puts a fragment and its contents in a layer. Anything that takes part
// in stacking goes to the context instead.
func (l *layer) add(f *Fragment, p spot, context *layer) {
	// Estimate the initial list size from pictures, fills and lines.
	// Most lines alternate words and spaces.
	if !f.Box.Style.Invisible {
		if f.Box.Replaced || f.Box.Style.Background.A != 0 {
			l.commands++
		}
		for i := range f.Lines {
			if !f.Lines[i].Elided {
				l.commands += 1 + len(f.Lines[i].Items)/2
			}
		}
	}
	own := p.enter(f)
	if d := own.at.Sub(p.at); p.port != nil && d != (point{}) {
		port := p.port.Add(d)
		own.port = &port
	}
	own.snapArea(f)
	piece := piece{f: f, own: own, inner: own.contents(f)}
	if s, ok := l.scrolls[f.Box.Node]; ok && !own.viewport(f) {
		if s.Min, s.Max = f.scrolls(); s.Min != s.Max {
			s.Offset.X = max(s.Min.X, min(s.Offset.X, s.Max.X))
			s.Offset.Y = max(s.Min.Y, min(s.Offset.Y, s.Max.Y))
			piece.inner.at = piece.inner.at.Sub(pt(px(s.Offset.X), px(s.Offset.Y)))
			// Only a script moves what is hidden.
			if !f.Box.Style.ScrollX {
				s.Min.X, s.Max.X = s.Offset.X, s.Offset.X
			}
			if !f.Box.Style.ScrollY {
				s.Min.Y, s.Max.Y = s.Offset.Y, s.Offset.Y
			}
			if s.Min != s.Max {
				piece.scroll = new(s)
			}
		}
	}
	inside := box(f.Border[3], f.Border[0], f.Size.X-f.Border[1], f.Size.Y-f.Border[2])
	across, down := f.Box.Style.Moves()
	scroller := (across || down) && !own.viewport(f)
	if scroller {
		port := inside.Add(own.at)
		port.Min = port.Min.Add(pt(f.Pad[3], f.Pad[0]))
		port.Max = port.Max.Sub(pt(f.Pad[1], f.Pad[2]))
		// A clipped axis keeps the scrollport of its ancestor.
		outer := own.port
		if outer == nil {
			outer = &l.view
		}
		if !across {
			port.Min.X, port.Max.X = outer.Min.X, outer.Max.X
		}
		if !down {
			port.Min.Y, port.Max.Y = outer.Min.Y, outer.Max.Y
		}
		piece.inner.port = &port
	}
	if scroller {
		l.snapPort(f, own, &piece.inner, across, down)
	}
	// Each column is a separate area inside its originating element.
	// A clipped axis can still snap in an outer scroll container.
	for _, bounds := range f.columnAreas {
		col := piece.inner
		col.at = own.at.Add(pt(f.Border[3]+f.Pad[3], f.Border[0]+f.Pad[0])).Add(bounds.Min)
		col.snapRect(f, f.Box.Style.ColumnSnap, bounds.Max.Sub(bounds.Min), false)
	}
	if f.holds() {
		if scroller {
			least, most := f.scrolls()
			inside.Min = inside.Min.Add(whole(least))
			inside.Max = inside.Max.Add(whole(most))
		}
		inside.Min = inside.Min.Add(pt(f.Pad[3], f.Pad[0]))
		inside.Max = inside.Max.Sub(pt(f.Pad[1], f.Pad[2]))
		piece.inner.hold = inside.Add(piece.inner.at)
	}
	// Blocks come before those inside them, whose own style wins.
	if c := f.Box.Style; c.FirstLine != nil && !f.continued() {
		if line := f.firstLined(); line != nil {
			l.first[line] = firstLine{line.Box.Style.Colour, c.FirstLine.Colour, c.FirstLine, f.Box.Node}
		}
	}
	if first, ok := l.first[f]; ok {
		piece.first = new(first)
	}
	f = piece.inner.stickyLines(f)
	piece.f = f
	at := len(l.flow)
	if piece.skip = f.Box.Style.Skipped && f.Box.Node != nil && !l.unseen; piece.skip {
		l.flow = append(l.flow, piece)
		return
	}
	l.flow = append(l.flow, piece)
	stacked := len(context.stacked)
	f.each(func(k *Fragment, pos point) {
		if k.anchorHidden && !l.unseen || l.only != nil && !l.only(k.Box, f.Box) {
			return
		}
		next := piece.inner
		next.stuck = point{}
		b := k.Box
		if next.depth != nil && f.Box.Node != nil && !k.Box.childOf(f.Box, l.contents) {
			next.depth, next.scene = nil, nil // which only an element's own children share
		}
		if b == f.Box.Legend || f.Box.inLegend(b) {
			next = own // what clips the contents of a fieldset leaves it whole
		}
		next.at = next.at.Add(pos)
		switch b.Style.Position {
		case "sticky":
			if pin := l.pins[b.Node]; pin != nil {
				next.at.Y = pin.at
			} else {
				next.stuck = next.stick(k)
				next.at = next.at.Add(next.stuck)
				next.shift = next.shift.Add(next.stuck)
			}
		case "fixed":
			if f.Box.Parent == nil {
				next.port = &l.view
				next.at = pos
				next.snap, next.nearest = [2]*snapping{}, nil
			}
		}
		item := !b.Out && f.Box.arranges()
		if !item {
			next.exact = point{}
		} else if !next.item {
			next.exact = whole(snapPoint(piece.inner.at)).Sub(piece.inner.at)
		}
		next.item = item
		if item && b.Style.Order != 0 {
			l.ordered = true
		}
		z, positioned, isolated := b.Style.Stacking(item)
		if !isolated && !b.faded && !positioned && !item && b.Kind != Atomic && b != f.Box.Marker && f.Box.Legend == nil && !floated(b) {
			l.add(k, next, context)
			return
		}
		if b.Out && (b.raised() || enclosed(b, f.Box)) {
			l.late = append(l.late, detached{k, next})
			return
		}
		unit := &layer{z: z, source: b, moving: l.moving, first: l.first}
		switch {
		case isolated || b.faded:
			unit.front = l.still[b.Node]
			l.contexts[b] = unit
			context.stacked = append(context.stacked, unit)
			unit.add(k, next, unit)
			return
		case positioned:
			context.stacked = append(context.stacked, unit)
		case item:
			piece.items = append(piece.items, unit)
		case b.Kind == Atomic:
			if piece.atoms == nil {
				piece.atoms = map[*Fragment]*layer{}
			}
			piece.atoms[k] = unit
		case b == f.Box.Marker:
			piece.marker = unit
		default:
			l.floats = append(l.floats, unit)
		}
		unit.add(k, next, context)
	})
	if inside := context.stacked[stacked:]; f.Box.resizes() && len(inside) > 0 {
		top := slices.MaxFunc(inside, l.compare)
		if piece.gripped = top.z >= 0; piece.gripped {
			context.stacked = append(context.stacked, &layer{z: top.z, source: top.source, grip: new(piece)})
		}
	}
	first := len(context.stacked)
	for _, in := range f.Inlines {
		if in.Box.lifts() && !slices.ContainsFunc(context.stacked[first:], func(o *layer) bool { return o.inline == in.Box }) {
			context.stacked = append(context.stacked, &layer{z: in.Box.Style.ZIndex, source: in.Box, inline: in.Box, moving: l.moving, first: l.first})
		}
	}
	piece.lifted = len(context.stacked) > first
	l.flow[at] = piece
	for _, o := range context.stacked[first:] {
		o.flow = l.flow[at : at+1 : at+1]
	}
}

// lifts reports whether an inline box is painted before or after the lines that
// it is on, by its z-index. Any that is positioned comes after the rest.
func (b *Box) lifts() bool {
	c := b.Style
	return c.Position != "" && c.Position != "static"
}

// lifter returns the innermost inline box around another, or that box itself,
// that is painted on its own.
func (b *Box) lifter(block *Box) *Box {
	for ; b != nil && b != block; b = b.Parent {
		if b.Kind == Inline && b.lifts() {
			return b
		}
	}
	return nil
}

// compare breaks equal z-index ties in order-modified document order.
// Positioned descendants can share a stacking context outside their flex
// or grid container. Only the siblings where their paths diverge compete.
func (m *moving) compare(a, b *layer) int {
	if a.z != b.z {
		return cmp.Compare(a.z, b.z)
	}
	x, y := a.source, b.source
	if m.ordered && x != y {
		if x.Parent != y.Parent {
			depth := func(k *Box) int {
				n := 0
				for ; k != nil; k = k.Parent {
					n++
				}
				return n
			}
			d := depth(x) - depth(y)
			for ; d > 0; d-- {
				x = x.Parent
			}
			for ; d < 0; d++ {
				y = y.Parent
			}
			for x.Parent != y.Parent {
				x, y = x.Parent, y.Parent
			}
		}
		if x != y && x.Parent != nil && x.Parent.arranges() {
			order := func(k *Box) int {
				if k.Out {
					return 0
				}
				return k.Style.Order
			}
			if v := cmp.Compare(order(x), order(y)); v != 0 {
				return v
			}
		}
	}
	return cmp.Compare(a.source.seq, b.source.seq)
}

// paint visits a layer in the order of CSS 2.2 appendix E: its own box,
// what is stacked below it, the boxes in its flow, floats, the content of
// those boxes, outlines, then what is stacked above.
func (l *layer) paint(p *painter) {
	defer p.enterPlane(l)()
	if l.grip != nil {
		p.grip(*l.grip)
		return
	}
	if l.inline != nil {
		outlines := len(p.outlines)
		if !l.flow[0].skip {
			p.traced(l.flow[0], liftPart, func(k piece) { p.lines(k, l.inline) })
		}
		p.edges(outlines)
		return
	}
	if l.front {
		behind := p.list
		p.list = p.front
		defer func() { p.list = behind }()
	}
	slices.SortStableFunc(l.stacked, l.compare)
	above, outlines := 0, len(p.outlines)
	borders := len(p.collapsed)
	// The context of an inline box has no flow, as its lines are painted apart.
	defer p.stage()()
	if len(l.flow) > 0 {
		p.traced(l.flow[0], ownPart, p.box)
	}
	p.nextStage()
	for ; above < len(l.stacked) && l.stacked[above].z < 0; above++ {
		l.stacked[above].paint(p)
	}
	p.nextStage()
	for i, piece := range l.flow {
		if i > 0 {
			p.traced(piece, ownPart, p.box)
		}
	}
	p.list.Commands = append(p.list.Commands, p.collapsed[borders:]...)
	p.collapsed = p.collapsed[:borders]
	p.nextStage()
	for _, float := range l.floats {
		float.paint(p)
	}
	p.nextStage()
	for _, piece := range l.flow {
		if piece.marker != nil {
			piece.marker.paint(p)
		}
		if !piece.skip {
			p.traced(piece, linePart, p.content)
		}
		for _, item := range piece.items {
			item.paint(p)
		}
	}
	p.edges(outlines)
	p.nextStage()
	for _, unit := range l.stacked[above:] {
		unit.paint(p)
	}
	p.nextStage()
	if p.page.GeometryOnly {
		return
	}
	for _, k := range l.flow {
		if k.f.Box.Style.Scrolls() || k.scroll != nil {
			p.traced(k, barPart, p.scrolling)
		}
	}
}

// scrolling paints what shows that a box scrolls, and marks where it does.
func (p *painter) scrolling(k piece) {
	if k.f.Box.Style.Scrolls() {
		p.overlayBars(k)
	}
	if k.scroll != nil {
		p.emit(k.own, paint.Command{Node: k.f.Box.Node, Bounds: k.f.decorated(k.own.at).PaddingBox(), Scroller: k.scroll})
	}
}

// edges paints the outlines that have been waiting, from the given one on.
func (p *painter) edges(from int) {
	was := p.lined
	defer func() { p.lined = was }()
	for _, o := range p.outlines[from:] {
		p.lined = o.lined
		for _, cmd := range decoration.Outline(o.box.Node, o.box.Style, o.area) {
			p.emit(o.at, cmd)
		}
	}
	p.outlines = p.outlines[:from]
}

// An explicit inline colour can equal the block's ordinary colour and still
// override ::first-line, including for text nested in another inline.
func (b *Box) inheritsLineColour(block *Box) bool {
	for ; b != nil && b != block; b = b.Parent {
		if b.Kind == Inline && !b.Style.InheritsColour() {
			return false
		}
	}
	return true
}
