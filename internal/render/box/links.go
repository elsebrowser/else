package box

import (
	"image"
	"net/url"
	"slices"

	"github.com/elsebrowser/else/internal/css/colour"
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// link is an a element and where it goes.
type link struct {
	node *html.Node
	url  *url.URL
}

// linkAt returns the link a node is in, or nil.
func (p *painter) linkAt(n *html.Node) *link {
	if n == nil || p.page.Link == nil {
		return nil
	}
	if l, ok := p.links[n]; ok {
		return l
	}
	var l *link
	if n.DataAtom == atom.A {
		if u := p.page.Link(n); u != nil {
			l = &link{n, u}
		}
	}
	if l == nil {
		l = p.linkAt(n.Parent)
	}
	p.links[n] = l
	return l
}

// link records an area that a link covers, unless the box of the link itself
// already has. A gap between words only extends the area before it.
func (p *painter) link(n *html.Node, area image.Rectangle, at spot, gap bool) {
	l := p.linkAt(n)
	if l == nil {
		return
	}
	if area = at.visible(area); area.Empty() {
		return
	}
	// A click on something in the link reaches the link, unless nothing from
	// there up to the link takes clicks.
	inert := true
	for a := n; a != nil && inert; a = a.Parent {
		inert = a.Type != html.ElementNode || p.page.Styles[a].Untouchable
		if a == l.node {
			break
		}
	}
	for i := len(p.list.Links) - 1; i >= 0 && p.list.Links[i].Node == l.node && p.list.Links[i].Inert == inert; i-- {
		last := &p.list.Links[i].Bounds
		if mergeBounds(last, area) {
			return
		}
	}
	if !gap {
		p.list.Links = append(p.list.Links, paint.Link{Node: l.node, URL: l.url, Bounds: area, Inert: inert})
	}
}

// visible returns where an area is on the page, less what is clipped.
func (s spot) visible(area image.Rectangle) image.Rectangle {
	if s.hidden {
		return image.Rectangle{}
	}
	area = s.bounds(area)
	if s.clip != nil {
		area = area.Intersect(*s.clip)
	}
	return area
}

// hit records an area of an element for the pointer.
func (p *painter) hit(b *Box, area image.Rectangle, at spot) {
	if !p.page.Hits || b.Node == nil || b.Style.Untouchable || b.Style.Invisible {
		return
	}
	if seen := at.visible(area); !seen.Empty() {
		p.list.Hits = append(p.list.Hits, paint.Hit{Node: b.Node, Bounds: seen, Cuts: at.cutsOf(area, seen.Min)})
	}
}

// textHit records where text of an element is, which can be over what the
// element's own box is under.
func (p *painter) textHit(b *Box, area image.Rectangle, at spot) {
	n := b.Node
	if n != nil && n.Type == html.TextNode {
		n = n.Parent
	}
	if n == nil || b.Style.Untouchable || b.Style.Invisible {
		return
	}
	whole := area
	if area = at.visible(area); area.Empty() {
		return
	}
	cuts := at.cutsOf(whole, area.Min)
	// Adjacent words and spaces on one line usually hit the same element.
	// Only join consecutive hits whose union is exactly one rectangle.
	if hits := p.list.Hits; len(hits) > 0 && len(cuts) == 0 {
		last := &hits[len(hits)-1]
		b := last.Bounds
		if last.Text && last.Node == n && last.Shape == nil && len(last.Cuts) == 0 &&
			b.Min.Y == area.Min.Y && b.Max.Y == area.Max.Y &&
			b.Min.X <= area.Max.X && area.Min.X <= b.Max.X {
			last.Bounds = b.Union(area)
			return
		}
	}
	p.list.Hits = append(p.list.Hits, paint.Hit{Node: n, Bounds: area, Text: true, Cuts: cuts})
}

// boxCursor records the cursor that a box shows, unless what is under the box
// shows the same one there already.
func (p *painter) boxCursor(b *Box, area image.Rectangle, at spot) {
	c := b.Style
	if b.Node == nil || c.Untouchable || c.Invisible {
		return
	}
	if c.Cursor == "" {
		// Only a box over others, or inside one with a cursor, can hide one.
		_, positioned, isolated := c.Stacking(false)
		outer := b.Parent
		for outer != nil && (outer.Style.Untouchable || outer.Style.Invisible) {
			outer = outer.Parent
		}
		if !positioned && !isolated && (outer == nil || outer.Style.Cursor == "") {
			return
		}
	}
	if area = at.visible(area); area.Empty() {
		return
	}
	under := ""
	for i := len(p.list.Cursors) - 1; i >= 0; i-- {
		other := &p.list.Cursors[i]
		if area.In(other.Bounds) || other.Kind != c.Cursor && area.Overlaps(other.Bounds) {
			under = other.Kind
			break
		}
	}
	if under != c.Cursor {
		p.list.Cursors = append(p.list.Cursors, paint.Cursor{Bounds: area, Node: b.Node, Kind: c.Cursor})
	}
}

// lineCursor records the cursor of something on a line of a block, if it has
// one of its own. A gap between words only extends the area before it.
func (p *painter) lineCursor(block, b *Box, area image.Rectangle, at spot, gap bool) {
	c := b.Style
	if c.Untouchable || c.Cursor == block.Style.Cursor && !block.Style.Untouchable && !block.Style.Invisible {
		return
	}
	if area = at.visible(area); area.Empty() {
		return
	}
	if n := len(p.list.Cursors); n > 0 && p.list.Cursors[n-1].Kind == c.Cursor {
		last := &p.list.Cursors[n-1].Bounds
		if mergeBounds(last, area) {
			return
		}
	}
	if !gap {
		p.list.Cursors = append(p.list.Cursors, paint.Cursor{Bounds: area, Node: b.Node, Kind: c.Cursor})
	}
}

func (f *Fragment) measureInside(e *paint.ElementBox) {
	captions := f.Caption[0] + f.Caption[1]
	// The top border already includes the legend.
	if f.Box.Legend != nil {
		captions = 0
	}
	e.Inside = image.Pt((f.Size.X - f.Border[1] - f.Border[3]).Round(), (f.Size.Y - captions - f.Border[0] - f.Border[2]).Round())
	// The principal table wrapper has no borders of its own.
	// Its client dimensions include the grid borders and captions.
	if f.Box.Format == Table {
		e.Inside = image.Pt(f.Size.X.Round(), f.Size.Y.Round())
	}
	e.AnchorInsets = f.anchorInsets
	e.AnchorValues = f.anchorValues
	e.PaddingBasis = pixels(f.paddingBasis)
	e.FloatBands = f.floatBands
	e.Holds = [2]float64{
		pixels(max(0, f.Size.X-f.Border[1]-f.Border[3]-f.Pad[1]-f.Pad[3])),
		pixels(max(0, f.Size.Y-captions-f.Border[0]-f.Border[2]-f.Pad[0]-f.Pad[2])),
	}
}

// ContainerGeometry returns just the node and content size for size queries.
// Scroll state needs the complete geometry, as do multiple fragments of
// one container where paint order determines which measurement wins.
func (r *Result) ContainerGeometry(backgrounds decoration.Images) *paint.List {
	if !r.page.ContainersOnly {
		return r.Paint(backgrounds)
	}
	list := new(paint.List)
	seen := make(map[*html.Node]bool)
	var fragmented bool
	var visit func(*Fragment, point)
	visit = func(f *Fragment, _ point) {
		if n := f.Box.Node; n != nil && (r.page.Styles[n].AnchorContainer || r.page.Styles[n].SizeContainer || f.paddingBasis > 0) {
			if seen[n] {
				fragmented = true
				return
			}
			seen[n] = true
			e := paint.ElementBox{Node: n}
			f.measureInside(&e)
			list.Boxes = append(list.Boxes, e)
		}
		f.each(visit)
	}
	visit(r.Root, point{})
	if fragmented {
		return r.Paint(backgrounds)
	}
	return list
}

// record adds the box of an element to the list, when requested by the view.
func (p *painter) record(k piece) {
	b := k.f.Box
	if b.Node == nil {
		return
	}
	wanted := p.page.Record || p.page.ImageBoxes && (b.Node.DataAtom == atom.Img || b.Node.DataAtom == atom.Video)
	if !wanted && p.page.Controls != nil {
		_, wanted = p.page.Controls.Index[b.Node]
	}
	if wanted {
		e := paint.ElementBox{Node: b.Node, Bounds: snap(k.f.bounds(k.own.at)), Border: snapEdges(k.f.Border), Padding: snapEdges(k.f.Pad), Margin: snapEdges(k.f.Margin), Native: b.Field != nil, Continued: k.f.continued()}
		e.StickyOffset = snapPoint(k.own.stuck)
		e.TimelineShift = snapPoint(k.own.shift)
		e.Size = snapPoint(k.f.Size)
		e.ExactSize = [2]float64{pixels(k.f.Size.X), pixels(k.f.Size.Y)}
		if k.own.item {
			at := k.own.at.Add(k.own.exact)
			e.Fraction = [2]float64{pixels(at.X) - float64(e.Bounds.Min.X), pixels(at.Y) - float64(e.Bounds.Min.Y)}
		}
		k.f.measureInside(&e)
		if p.page.Record && !p.page.ContainersOnly {
			if k.f.Columns != nil {
				e.Tracks = &[2]string{k.f.Columns.text(), k.f.Rows.text()}
				if k.f.Box.Style.Sideways && !k.f.Columns.vertical && !k.f.Box.Style.Lanes.On {
					e.Tracks[0], e.Tracks[1] = e.Tracks[1], e.Tracks[0]
				}
			}
			if p.reached == nil {
				p.reached = map[*Fragment]rect{}
			}
			var size image.Point
			switch least, most := k.f.spans(p.reached); {
			case b.Field != nil:
			case b.Format == Table:
				// Its borders and captions are part of what scrolls.
				area := k.f.reaches(p.reached)
				size = image.Pt((max(area.Max.X, k.f.Size.X)).Round(), max(area.Max.Y, k.f.Size.Y).Round())
				if b.Style.RTL {
					size.X = (k.f.Size.X - min(0, area.Min.X)).Round()
				}
				size = size.Sub(e.Inside)
			default:
				size = most.Sub(least)
			}
			e.Scrolls = &size
		}
		// A block interrupting a positioned inline occupies the middle
		// fragment between the lines on either side.
		for _, inline := range b.carried {
			p.place(paint.ElementBox{Node: inline.Node, Bounds: e.Bounds, Inline: true, Continued: true}, k.own)
		}
		p.place(e, k.own)
	}
}

// place adds a box laid out in a fragment's own coordinates.
func (p *painter) place(b paint.ElementBox, at spot) {
	if p.page.ContainersOnly && b.PaddingBasis == 0 && !p.page.Styles[b.Node].SizeContainer {
		return
	}
	cmd := at.apply(paint.Command{Bounds: b.Bounds})
	b.Transform, b.Clip = cmd.Transform, cmd.Clip
	b.Moved = snapPoint(at.moved)
	p.list.Boxes = append(p.list.Boxes, b)
}

// frame paints the page inside an iframe. Its own layers are flattened.
func (p *painter) frame(n *html.Node, box image.Rectangle, at spot) {
	if p.page.Frame == nil || box.Empty() || at.hidden {
		return
	}
	at.narrow(box)
	style := p.page.Styles[n]
	page, links := p.page.Frame(n, box.Size(), style.Magnified())
	if page == nil {
		return
	}
	outer := p.group(n)
	if outer != nil && outer.Alpha == 0 {
		return
	}
	nested := map[*paint.Group]*paint.Group{nil: outer}
	for _, layer := range []*paint.List{page, page.Fixed} {
		if layer == nil {
			continue
		}
		start := box.Min
		if layer == page {
			start = start.Sub(image.Pt(page.ScrollLeft, page.ScrollTop))
		}
		for i, cmd := range layer.Commands {
			if cmd.Scroller != nil {
				continue
			}
			if layer == page && i == 0 {
				cmd.Bounds = box.Sub(start)
				// A page of the same scheme as its frame has no canvas of its
				// own, and shows what the frame is on.
				if page.Dark == p.page.Styles[n].Dark {
					cmd.Colour = page.CanvasColor
				} else {
					canvas, _ := colour.System("canvas", page.Dark)
					cmd.Colour = (*paint.Group)(nil).On(canvas, cmd.Colour)
				}
			}
			if cmd.Clip != nil {
				clip := cmd.Clip.Add(start)
				cmd.Clip = &clip
			}
			cmd.Bounds = cmd.Bounds.Add(start)
			// What is fixed to the view of the page in the frame is where the frame is.
			if slices.ContainsFunc(cmd.Layers, func(l paint.Layer) bool { return l.Fixed }) {
				cmd.Layers = slices.Clone(cmd.Layers)
				for i := range cmd.Layers {
					if l := &cmd.Layers[i]; l.Fixed {
						by := box.Min.Sub(cmd.Bounds.Min)
						l.Fixed, l.Content.Bounds = false, l.Content.Bounds.Add(by)
						if clip := l.Content.Clip; clip != nil {
							moved := clip.Add(by)
							l.Content.Clip = &moved
						}
					}
				}
			}
			cmd.Dot = cmd.Dot.Add(fixed.P(start.X, start.Y))
			cmd.Letters = cmd.Letters.Moved(start)
			cmd.Node = n
			cmd.Group = nest(cmd.Group, nested)
			own, rounds := cmd.Transform, cmd.Rounds.Placed(start, at.m, at.rounds)
			cmd = at.apply(cmd)
			cmd.Rounds = rounds
			if own != nil {
				if m := cmd.Transform; m != nil {
					both := m.Mul(*own)
					own = &both
				}
				cmd.Transform = own
			}
			if cmd.Transform == nil && !cmd.Bounds.Overlaps(*cmd.Clip) {
				continue // out of view
			}
			p.list.Commands = append(p.list.Commands, cmd)
		}
		if links {
			for _, l := range layer.Links {
				l.Inert = l.Inert || p.page.Styles[n].Untouchable
				if l.Bounds = at.bounds(l.Bounds.Add(start)).Intersect(*at.clip); !l.Bounds.Empty() {
					p.list.Links = append(p.list.Links, l)
				}
			}
			for _, c := range layer.Cursors {
				if c.Bounds = at.visible(c.Bounds.Add(start)); !c.Bounds.Empty() && !p.page.Styles[n].Untouchable {
					c.Node = n
					p.list.Cursors = append(p.list.Cursors, c)
				}
			}
		}
	}
}

// reach returns the area that is taken up by what is inside a fragment, from
// its own corner. Contents that are clipped don't reach past their clip.
func (f *Fragment) reach() rect { return f.reaches(nil) }

// reaches is reach with what is already known of others, if that is kept.
func (f *Fragment) reaches(known map[*Fragment]rect) (area rect) {
	if area, ok := known[f]; ok {
		return area
	}
	// Negative scroll ranges start at the padding edge, inside the border.
	area.Min = pt(f.Border[3], f.Border[0])
	add := func(r rect) {
		area.Min.X, area.Min.Y = min(area.Min.X, r.Min.X), min(area.Min.Y, r.Min.Y)
		area.Max.X, area.Max.Y = max(area.Max.X, r.Max.X), max(area.Max.Y, r.Max.Y)
	}
	f.contents(known, add)
	if known != nil {
		known[f] = area
	}
	return area
}

// contents visits the area of each thing directly inside a fragment, along
// with what reaches out of it.
func (f *Fragment) contents(known map[*Fragment]rect, add func(rect)) {
	for i := range f.Lines {
		add(f.lineArea(i))
	}
	f.each(func(k *Fragment, pos point) {
		c, inside := k.Box.Style, rect{Max: k.Size}
		// Layout containment keeps what is outside a box from being scrolled to,
		// and so do form controls.
		if x, y := c.Clips(); !k.Box.contains(styles.ContainLayout) && !k.Box.Control && (!x || !y || c.ClipMargin > 0) {
			in := k.reaches(known)
			if c.ClipMargin > 0 && (x || y) {
				// Only the content exposed by the expanded clip can extend
				// the ancestor's scrolling area. Keep the border box too.
				edge := decoration.Overflow(c, k.decorated(point{}))
				if x {
					inside.Min.X = min(0, max(in.Min.X, px(edge.Min.X)))
					inside.Max.X = max(k.Size.X, min(in.Max.X, px(edge.Max.X)))
				}
				if y {
					inside.Min.Y = min(0, max(in.Min.Y, px(edge.Min.Y)))
					inside.Max.Y = max(k.Size.Y, min(in.Max.Y, px(edge.Max.Y)))
				}
			}
			if !x {
				inside.Min.X, inside.Max.X = min(0, in.Min.X), max(k.Size.X, in.Max.X)
			}
			if !y {
				inside.Min.Y, inside.Max.Y = min(0, in.Min.Y), max(k.Size.Y, in.Max.Y)
			}
		}
		if inside.Min == inside.Max {
			return
		}
		at := spot{at: pos}.turn(k)
		if inside = inside.Add(at.at); at.m != nil {
			r := at.m.Bounds(snap(inside))
			inside = rect{Min: whole(r.Min), Max: whole(r.Max)}
		}
		add(inside)
	})
}

// lineArea is the area of a line, without what is trimmed off the last one.
func (f *Fragment) lineArea(i int) rect {
	line := f.Lines[i]
	// Preserved spaces after a soft wrap hang outside the scrolling area.
	if !line.last {
		for len(line.Items) > 0 {
			it := line.Items[len(line.Items)-1]
			if !(it.closing && it.Width == 0 || it.space && it.Box.Style.Space == styles.PreWrap && !it.Box.Style.BreakSpaces) {
				break
			}
			line.Items = line.Items[:len(line.Items)-1]
		}
	}
	start, end := line.span()
	if f.vertical {
		return box(line.Left, line.Top+start, line.Left+line.Height, line.Top+end)
	}
	bottom := line.Top + line.Height
	if i == len(f.Lines)-1 && f.Box.trims(true) {
		bottom = min(bottom, f.Border[0]+f.Pad[0]+f.tall)
	}
	return box(line.Left+start, line.Top, line.Left+end, bottom)
}

// Single-line fields clip their text inside the padding regardless of
// the overflow property. Native fields manage their own scroll offsets.
func (f *Fragment) scrollsText() bool {
	b := f.Box
	return b.Control && b.Node.DataAtom == atom.Input && formstate.TextField(b.Node) && b.Field == nil
}

// scrolls returns how far a box can scroll each way. The margins of what is in
// it and its own padding scroll with the rest, wherever a relative position
// moves that.
func (f *Fragment) scrolls() (least, most image.Point) {
	across, down := f.Box.Style.Moves()
	across = across || f.scrollsText()
	if !across && !down || f.Box.Field != nil {
		return least, most
	}
	least, most = f.spans(nil)
	if !across {
		least.X, most.X = 0, 0
	}
	if !down {
		least.Y, most.Y = 0, 0
	}
	return least, most
}

// spans is how far a box could scroll each way if it did.
func (f *Fragment) spans(known map[*Fragment]rect) (least, most image.Point) {
	left, up := f.Box.Style.ScrollsBack()
	from, to := pt(f.Border[3], f.Border[0]), f.Size.Sub(pt(f.Border[1], f.Border[2]))
	area := rect{Min: from}
	scrollX, scrollY := f.Box.Style.Moves()
	f.contents(known, func(r rect) {
		// Only a scroll container has an unreachable region. Visible
		// overflow on one axis can still extend the other dimension.
		if scrollX || scrollY {
			if left && r.Min.X >= to.X && r.Max.X > to.X || !left && r.Max.X <= from.X && r.Min.X < from.X ||
				up && r.Min.Y >= to.Y && r.Max.Y > to.Y || !up && r.Max.Y <= from.Y && r.Min.Y < from.Y {
				return
			}
		}
		area.Min.X, area.Min.Y = min(area.Min.X, r.Min.X), min(area.Min.Y, r.Min.Y)
		area.Max.X, area.Max.Y = max(area.Max.X, r.Max.X), max(area.Max.Y, r.Max.Y)
	})
	add := func(r rect) {
		area.Min.X, area.Min.Y = min(area.Min.X, r.Min.X-f.Pad[3]), min(area.Min.Y, r.Min.Y-f.Pad[0])
		area.Max.X, area.Max.Y = max(area.Max.X, r.Max.X+f.Pad[1]), max(area.Max.Y, r.Max.Y+f.Pad[2])
	}
	for i := range f.Lines {
		add(f.lineArea(i))
	}
	collapsed := f.collapsedEnd
	for _, k := range slices.Backward(f.Children) {
		// Transforms can extend overflow but cannot remove the in-flow margin box.
		if !k.Box.Out && (k.Size != (point{}) || k.Margin != [4]unit{}) {
			bottom := k.Margin[2]
			if collapsed && !floated(k.Box) {
				bottom, collapsed = 0, false
			}
			add(box(k.Pos.X-k.Margin[3], k.Pos.Y-k.Margin[0], k.Pos.X+k.Size.X+k.Margin[1], k.Pos.Y+k.Size.Y+bottom))
		}
	}
	// The tracks of a grid scroll even where nothing fills them.
	if f.Columns != nil && f.Rows != nil {
		end := func(s *scale) unit {
			if n := len(s.from); n > 0 {
				return s.from[n-1] + s.size[n-1]
			}
			return 0
		}
		x, y := f.Border[3]+f.Pad[3], f.Border[0]+f.Pad[0]
		width, height := end(f.Columns), end(f.Rows)
		if f.Columns.vertical {
			// Vertical grids retain logical track offsets. Convert both
			// axes before adding the trailing padding to scroll overflow.
			width, height = height, width
			if startsRight(f.Box.Style) {
				x += f.inside().X - width
			}
			if startsBottom(f.Box.Style) {
				y += f.inside().Y - height
			}
		} else if startsRight(f.Box.Style) && len(f.Columns.from) > 0 {
			// Horizontal column offsets already include the RTL reflection.
			left := f.Columns.from[len(f.Columns.from)-1]
			width = f.inside().X - left
			x += left
		}
		add(box(x, y, x+width, y+height))
	}
	if left {
		least.X = min(0, (area.Min.X - f.Border[3]).Round())
	} else {
		most.X = max(0, (area.Max.X - f.Size.X + f.Border[1]).Round())
	}
	if up {
		least.Y = min(0, (area.Min.Y - f.Border[0]).Round())
	} else {
		most.Y = max(0, (area.Max.Y - f.Size.Y + f.Border[2]).Round())
	}
	return least, most
}

// hitBox records the box of an element for the pointer, less what is outside
// its rounded corners.
func (p *painter) hitBox(k piece) {
	b, area, before := k.f.Box, snap(k.f.bounds(k.own.at)), len(p.list.Hits)
	p.hit(b, area, k.own)
	if b.Style.Corners == nil || len(p.list.Hits) == before || k.own.m != nil {
		return
	}
	box := k.f.decorated(k.own.at)
	if corners := decoration.OuterCorners(b.Style, box); corners != [4]image.Point{} {
		h := &p.list.Hits[before]
		h.Shape = &paint.Shape{Box: box.Bounds.Sub(h.Bounds.Min), Corners: corners}
	}
}

// mergeBounds extends the previous hit area when the new one fits or continues its line.
func mergeBounds(last *image.Rectangle, area image.Rectangle) bool {
	if area.In(*last) {
		return true
	}
	if last.Min.Y == area.Min.Y && last.Max.Y == area.Max.Y && last.Max.X == area.Min.X {
		last.Max.X = area.Max.X
		return true
	}
	return false
}
