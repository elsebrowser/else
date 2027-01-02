package box

import (
	"github.com/elsebrowser/else/internal/lib/affine"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/elsebrowser/else/internal/css/colour"
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/formstate"
	domframe "github.com/elsebrowser/else/internal/dom/frame"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/control"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// painter turns fragments into a display list. Nothing is moved after it is
// emitted.
type painter struct {
	collapsed   []paint.Command // shared cell borders, above in-flow backgrounds
	list        *paint.List     // to add to: the page or front
	doc, front  *paint.List
	scene       *scene                 // the innermost one being painted
	plane       *styles.TransformSpace // where in it
	since       sceneMark              // what was there before the plane was
	e           *engine
	fonts       map[typography.Style]*typography.Style
	masks       svg.MaskSources
	filterIDs   state.ByID
	noiseWork   int
	backgrounds decoration.Images
	viewport    image.Rectangle
	maps        map[string][]*html.Node // the areas of each image map
	reached     map[*Fragment]rect      // how far fragments reach, for scripts
	canvas      *Box                    // the box that the canvas has the background of
	page        *Page
	links       map[*html.Node]*link
	groups      map[*html.Node]*paint.Group
	lined       map[*html.Node]*paint.Group   // on a first line with a colour of its own, while one is painted
	isolated    map[*html.Node]bool           // see isolate
	letters     map[*html.Node]*paint.Letters // of the elements with background-clip: text
	outlines    []outlined                    // of the layers being painted, innermost last
	trace       *trace                        // what each box paints, if that is kept
	edit        *edit                         // the last list, if only some of it is painted
}

// Share the resolved font across words without retaining layout state.
func (p *painter) font(s typography.Style) *typography.Style {
	if f := p.fonts[s]; f != nil {
		return f
	}
	if p.fonts == nil {
		p.fonts = make(map[typography.Style]*typography.Style)
	}
	f := new(s)
	p.fonts[s] = f
	return f
}

// focusBounds includes visible in-flow overflow, whether text is laid out
// directly in the box, inside a block or in an atomic inline.
func (f *Fragment) focusBounds(at point, area image.Rectangle) image.Rectangle {
	x, y := f.Box.Style.Clips()
	if x && y || f.Box.Control {
		return area
	}
	add := func(r image.Rectangle) {
		if x {
			r.Min.X, r.Max.X = area.Min.X, area.Max.X
		}
		if y {
			r.Min.Y, r.Max.Y = area.Min.Y, area.Max.Y
		}
		area = area.Union(r)
	}
	for i := range f.Lines {
		r := f.lineArea(i)
		add(snap(rect{Min: at.Add(r.Min), Max: at.Add(r.Max)}))
	}
	f.each(func(k *Fragment, pos point) {
		if k.Box.Out || k.Box.Style.Invisible {
			return
		}
		start := at.Add(pos)
		add(k.focusBounds(start, snap(k.bounds(start))))
	})
	return area
}

// outlined is a box with an outline, which waits for the layer's contents.
type outlined struct {
	box   *Box
	area  decoration.Box
	at    spot
	lined map[*html.Node]*paint.Group // see painter.lined
}

func (p *painter) outline(b *Box, area decoration.Box, at spot) {
	// A focused control shows a ring of the platform's own.
	if o := &b.Style.Outline; o.Style != "" && (o.Width > 0 || o.Style == "auto") && b.Node != nil && !b.Style.Invisible && !(o.Focus && b.Control) {
		p.outlines = append(p.outlines, outlined{b, area, at, p.lined})
	}
}

// dark is whether the root element's colour scheme is.
func (r *Result) dark() bool {
	for n := r.page.Root; n != nil; n = n.FirstChild {
		for k := n; k != nil; k = k.NextSibling {
			if look, ok := r.page.Styles[k]; ok && k.Type == html.ElementNode {
				return look.Dark
			}
		}
	}
	return false
}

// Paint derives the display list, given the background images that have
// loaded. Boxes in front are in the list's Fixed layer, with fixed ones placed
// in the viewport and pinned ones where they are on the page.
func (r *Result) Paint(backgrounds decoration.Images) *paint.List {
	return r.PaintFrame(backgrounds, 0)
}

// PaintFrame uses the number of commands in the previous frame to avoid
// repeatedly growing and copying a long list while that frame is still live.
func (r *Result) PaintFrame(backgrounds decoration.Images, previous int) *paint.List {
	return r.paintFrame(backgrounds, previous, nil)
}

// Measure records geometry for a single script measurement. Release the
// list with Recycle after copying the results into the script's geometry.
func (s *StyleBuffer) Measure(r *Result, backgrounds decoration.Images) *paint.List {
	if s == nil {
		return r.Paint(backgrounds)
	}
	boxes := s.geometry
	s.geometry = nil
	return r.paintFrame(backgrounds, 0, boxes)
}

// Recycle keeps the backing array without retaining any document nodes.
func (s *StyleBuffer) Recycle(list *paint.List) {
	clear(list.Boxes)
	s.geometry = list.Boxes[:0]
	list.Boxes = nil
}

func (r *Result) paintFrame(backgrounds decoration.Images, previous int, boxes []paint.ElementBox) *paint.List {
	layers := r.layers()
	list := &paint.List{Zoom: r.page.Zoom, Bounds: image.Rect(0, 0, r.Width, max(1, r.Root.Size.Y.Round()))}
	if r.page.GeometryOnly {
		if !r.page.ContainersOnly {
			// Include text runs and inline fragments alongside element boxes.
			list.Boxes = slices.Grow(boxes, 2*len(r.page.Styles))
		}
	} else {
		// On the first frame, allow a long article to fit without keeping
		// two large command arrays alive during a resize. Bound the estimate
		// for clipped content and prefer the actual count on later frames.
		limit := 64 << 10
		if previous > 0 {
			limit = max(4096, previous+previous/8)
		}
		hits := r.hitCount
		if hits == 0 && r.page.Hits {
			// Allow for an element and its text sharing each line.
			hits = min(2*len(r.page.Styles), limit)
		}
		list.Hits = make([]paint.Hit, 0, hits)
		if r.linkCount > 0 {
			list.Links = make([]paint.Link, 0, r.linkCount)
		}
		if r.cursorCount > 0 {
			list.Cursors = make([]paint.Cursor, 0, r.cursorCount)
		}
		list.Commands = make([]paint.Command, 1, 1+min(layers.commands, limit))
		list.Dark = r.dark()
		canvas, _ := colour.System("canvas", list.Dark)
		list.Commands[0] = paint.Command{Bounds: list.Bounds, Colour: canvas}
	}
	if r.links == nil {
		r.links = make(map[*html.Node]*link)
		r.groups = make(map[*html.Node]*paint.Group)
	}
	p := r.painter(list, backgrounds)
	if !r.page.GeometryOnly {
		p.isolate(r.e.view)
		if r.trace = nil; r.page.Hits {
			p.trace = &trace{stages: []int32{0}}
		}
	}
	layers.paint(p)
	if !r.page.GeometryOnly {
		if p.trace != nil {
			p.trace.end = extentsOf(list)
		}
		p.viewportBars(r.Root)
	}
	clear(layers.flow)
	r.flow = layers.flow[:0]
	list.Snaps = layers.snaps
	r.finish(p)
	return list
}

// finish puts what is in front on the list that was painted, and keeps what is
// of use for the next.
func (r *Result) finish(p *painter) {
	list := p.doc
	r.hitCount, r.linkCount, r.cursorCount = len(list.Hits), len(list.Links), len(list.Cursors)
	clear(r.links)
	clear(r.groups)
	if len(p.front.Commands)+len(p.front.Links)+len(p.front.Boxes) > 0 {
		list.Fixed = p.front
	}
	if t := p.trace; t != nil && p.letters == nil {
		t.isolated, t.first, t.count = p.isolated, &list.Commands[0], len(list.Commands)
		r.trace = t
	}
}

func (r *Result) painter(list *paint.List, backgrounds decoration.Images) *painter {
	p := &painter{noiseWork: 32000000, page: &r.page, links: r.links, groups: r.groups, e: r.e, list: list, doc: list, backgrounds: backgrounds, viewport: image.Rect(0, 0, r.Width, r.e.viewport.Y)}
	if p.viewport.Empty() {
		p.viewport = list.Bounds
	}
	p.front = &paint.List{Zoom: list.Zoom, Bounds: p.viewport}
	return p
}

func (p *painter) emit(at spot, cmd paint.Command) {
	p.emitTo(&p.list.Commands, at, cmd)
}

func (p *painter) emitTo(out *[]paint.Command, at spot, cmd paint.Command) {
	if at.hidden {
		return
	}
	if at.filtered {
		at.clip, at.filtered = at.ink, false
	}
	// Keep even an empty crop. It suppresses the entire filter group,
	// whose inputs are painted without the outer clip.
	if cmd = at.apply(cmd); cmd.Clip != nil && cmd.Clip.Empty() && !cmd.Crop {
		return
	}
	if cmd.Image != nil {
		cmd.DarkImage = p.page.Styles[cmd.Node].Dark
	}
	cmd.Group = p.group(cmd.Node)
	if cmd.Backdrop != nil {
		// The document canvas has no web content behind it.
		if documentElement(cmd.Node) {
			return
		}
		if c := p.page.Styles[cmd.Node]; p.isolated[cmd.Node] && !c.Grouped() {
			// Sample the parent before isolating this element's descendants.
			cmd.Group = p.group(cmd.Node.Parent)
		}
		if f := cmd.Backdrop.Filters; len(f) == 1 && f[0].Reference != "" {
			resolved := *cmd.Backdrop
			resolved.Filters = p.groupFilters(cmd.Node, f)
			cmd.Backdrop = &resolved
		}
	}
	if cmd.Group != nil {
		if cmd.Group.Alpha == 0 {
			return
		}
		if c := p.page.Styles[cmd.Node]; cmd.Backdrop != nil && c.Grouped() {
			cmd.Group.Through = true
		}
	}
	*out = append(*out, cmd)
}

// backdrop paints the backgrounds of the root element, which cover the canvas.
func (p *painter) backdrop(at spot, n *html.Node, c *styles.Computed, box decoration.Box) {
	commands := decoration.Commands(n, c, box, p.backgrounds)
	for _, layer := range decoration.FixedLayers(commands, c, p.backgrounds) {
		layer.Place(p.viewport)
	}
	for _, cmd := range commands {
		p.emit(at, cmd)
	}
}

func (p *painter) decorate(b *Box, box decoration.Box, at spot) {
	n, c := b.Node, b.Style
	if n != nil {
		p.transformFilters(b, at)
		if c.Backdrop != nil {
			p.generatedFilter(n, c.Backdrop.Filters, box.Bounds, at, true)
		}
		if p.generatedFilter(n, c.Filters, box.Bounds, at, false) {
			return
		}
	}
	if n == nil {
		// A table that was missing still has its cells' outer lines, and the
		// button of a file input the look its page gives it.
		if b.grid != nil || b.Parent != nil && b.Parent.Style.FileButton == c {
			for _, cmd := range decoration.Commands(n, c, box, p.backgrounds) {
				p.emit(at, cmd)
			}
		}
		return
	}
	// The canvas takes the background of the root element or, if that has
	// none, of the body, placed as if it were the root's. The element that it
	// is from doesn't then paint it.
	if n.DataAtom == atom.Html && !c.Invisible {
		from := b
		if c.Background.A == 0 && !slices.ContainsFunc(c.Backgrounds.Images, func(layer styles.LayerImage) bool {
			return layer.Src != "" || layer.Gradient != nil || layer.Mix != nil
		}) {
			if from = b.body(); from != nil && (c.Confined() || from.Style.Confined()) {
				from = nil
			}
		}
		canvas, _ := colour.System("canvas", p.doc.Dark)
		on := func(c color.RGBA) color.RGBA {
			if p.group(n) == nil && !p.doc.Dark {
				return c // The window shows through a light page that is not opaque.
			}
			return p.group(n).On(canvas, c)
		}
		if from != nil && !from.Style.Invisible {
			if from.Style.Background.A != 0 {
				p.doc.CanvasColor = p.group(n).Filtered(from.Style.Background)
				p.doc.Commands[0].Colour = on(p.doc.CanvasColor)
			}
			p.canvas = from
			if c.ClipPath != nil && from.Style.Background.A != 0 {
				// It is clipped with the rest, and leaves the canvas bare.
				p.doc.CanvasColor, p.doc.Commands[0].Colour = color.RGBA{}, canvas
				p.emit(at, paint.Command{Node: n, Bounds: p.list.Bounds.Union(p.viewport), Colour: from.Style.Background})
			}
			own := *c
			own.Background, own.Backgrounds, own.BlendModes = color.RGBA{}, from.Style.Backgrounds, from.Style.BlendModes
			c = &own
			box.Canvas = p.list.Bounds.Union(p.viewport)
			if at.turned {
				// The canvas stays where it is when the root element moves.
				still := at
				still.m, still.depth, still.at = nil, nil, at.at.Sub(at.moved)
				under := box
				under.Bounds = box.Bounds.Sub(snapPoint(at.moved))
				look := own
				look.Borders, look.Corners, look.Shadows, look.Backdrop = styles.Borders{}, nil, nil, nil
				p.backdrop(still, n, &look, under)
				own.Backgrounds, own.BlendModes = styles.Backgrounds{}, nil
				box.Canvas = image.Rectangle{}
			}
		}
		if c.TransitionBackground.A != 0 {
			p.doc.Commands[0].Colour = on(p.group(n).Filtered(c.TransitionBackground))
		}
	} else if p.canvas != nil && b.Node == p.canvas.Node {
		bare := *c
		bare.Background, bare.Backgrounds, bare.BlendModes = color.RGBA{}, styles.Backgrounds{}, nil
		c = &bare
	}
	if !b.native() && (control.IsButton(n) || formstate.TextField(n) || n.DataAtom == atom.Select) {
		if look := *c; look.Bezel() {
			c, box.Border = &look, look.Borders.Widths()
		}
	}
	if slices.Contains(c.Backgrounds.Clips, "text") || slices.Contains(c.Backgrounds.Clips, "border-area text") {
		if box.Letters = p.letters[n]; box.Letters == nil {
			if p.letters == nil {
				p.letters = map[*html.Node]*paint.Letters{}
			}
			box.Letters = &paint.Letters{}
			p.letters[n] = box.Letters
		}
	}
	if at.turned && slices.Contains(c.Backgrounds.Fixed, true) {
		// The window is not what a background that turns with its box is fixed to.
		look := *c
		look.Backgrounds.Fixed = nil
		c = &look
	}
	commands := decoration.Commands(n, c, box, p.backgrounds)
	if border := c.BorderImage; border != nil {
		im := p.backgrounds[border.ImageSource]
		area := decoration.BorderImageArea(box, border)
		if g := border.Gradient; g != nil && !area.Empty() {
			size := area.Size()
			im = raster.Gradient(image.Rectangle{Max: size}, g.Resolve(float64(size.X), float64(size.Y)))
		}
		if im != nil {
			if v, ok := im.(*svg.Scalable); ok && v.Natural.Width == 0 && v.Natural.Height == 0 && v.Natural.Empty == [2]bool{} {
				if rendered := v.AtSize(area.Size()); rendered != nil {
					im = rendered
				}
			}
			for i := range commands {
				if commands[i].Box != nil {
					commands[i].Box.Border = [4]int{}
				}
			}
			commands = append(commands, decoration.BorderSlices(n, box, area, im, border, c.Pixelated)...)
		}
	}
	for _, layer := range decoration.FixedLayers(commands, c, p.backgrounds) {
		layer.Place(p.viewport)
	}
	for _, cmd := range commands {
		if b.own != nil && (b.Part == TableCell || b.grid != nil) && cmd.Box != nil && cmd.Box.Border != [4]int{} {
			// A collapsed border straddles a grid line. It can extend past
			// the opposite edge of the cell when a fixed track is narrow.
			widths := cmd.Box.Border
			border := paint.Command{Node: n, Bounds: cmd.Bounds, Box: &paint.Box{Border: widths, BorderColour: cmd.Box.BorderColour, BorderStyle: cmd.Box.BorderStyle, Joins: b.joins}}
			r := &border.Bounds
			original := *r
			r.Min.X = min(original.Min.X, original.Max.X-widths[1])
			r.Max.X = max(original.Max.X, original.Min.X+widths[3])
			r.Min.Y = min(original.Min.Y, original.Max.Y-widths[2])
			r.Max.Y = max(original.Max.Y, original.Min.Y+widths[0])
			p.emitTo(&p.collapsed, at, border)
			// Keep the padding edge for inset shadows when painting the
			// border separately above all cell backgrounds.
			if slices.ContainsFunc(cmd.Box.Shadows, func(s paint.Shadow) bool { return s.Inset }) {
				cmd.Box.BorderColour = [4]color.RGBA{}
			} else {
				cmd.Box.Border = [4]int{}
			}
			if cmd.Colour.A == 0 && len(cmd.Box.Shadows) == 0 {
				continue
			}
		}
		if cmd.Box != nil && !box.Gap.Empty() {
			p.around(at, cmd, box.Gap)
		} else {
			p.emit(at, cmd)
		}
	}
}

// lettered adds what is drawn for a box's text to the letters that the backgrounds
// of the elements it is in show through.
func (p *painter) lettered(at spot, cmd paint.Command, b *Box) {
	if len(p.letters) == 0 || at.hidden {
		return
	}
	cmd.Colour, cmd.Shadows = color.RGBA{A: 255}, nil
	if cmd = at.apply(cmd); cmd.Clip != nil && cmd.Clip.Empty() {
		return
	}
	var last *html.Node
	for ; b != nil; b = b.Parent {
		if l := p.letters[b.Node]; l != nil && b.Node != last {
			l.Commands = append(l.Commands, cmd)
			last = b.Node
		}
	}
}

// around paints a box with a gap in its top border for a legend.
func (p *painter) around(at spot, cmd paint.Command, gap image.Rectangle) {
	inside, border := *cmd.Box, *cmd.Box
	inside.Border, border.Shadows = [4]int{}, nil
	if cmd.Colour.A != 0 || len(inside.Shadows) > 0 {
		under := cmd
		under.Box = &inside
		p.emit(at, under)
	}
	cmd.Box, cmd.Colour = &border, color.RGBA{}
	r := cmd.Bounds
	for _, part := range []image.Rectangle{
		image.Rect(gap.Min.X, r.Min.Y, gap.Max.X, gap.Min.Y),
		image.Rect(r.Min.X, r.Min.Y, gap.Min.X, gap.Max.Y),
		image.Rect(gap.Max.X, r.Min.Y, r.Max.X, gap.Max.Y),
		image.Rect(r.Min.X, gap.Max.Y, r.Max.X, r.Max.Y),
	} {
		if !part.Empty() {
			own := at
			own.narrow(part)
			p.emit(own, cmd)
		}
	}
}

// box paints the background and borders of a fragment.
func (p *painter) box(k piece) {
	p.record(k)
	b := k.f.Box
	switch b.Part {
	case TableColumn, TableRow, TableGroup:
		// The pointer is on the cells, or on the table between them.
	default:
		p.hitBox(k)
		p.areas(k)
	}
	if p.page.GeometryOnly {
		return
	}
	if b.Part != TableColumn {
		p.boxCursor(b, snap(k.f.bounds(k.own.at)), k.own)
	}
	switch b.Part {
	case TableColumn:
		return
	case TableRow, TableGroup:
		// The cells paint its background, and it has no border.
		// Most rows have nothing to strip. Keep their existing style.
		if s := b.Style; s.Background.A == 0 && len(s.Backgrounds.Images) == 0 &&
			len(s.Backgrounds.Clips) == 0 && s.Borders.Widths() == [4]int{} {
			break
		}
		c := *b.Style
		c.Background, c.Backgrounds, c.Borders = color.RGBA{}, styles.Backgrounds{}, styles.Borders{}
		bare := *b
		bare.Style = &c
		b = &bare
	case TableCell:
		if k.f.Cropped && k.f.Size.X == 0 || b.Style.EmptyHidden && !b.Style.CollapseBorders && len(k.f.Children)+len(k.f.Lines) == 0 {
			return
		}
		bounds := snap(k.f.bounds(k.own.at))
		for _, back := range k.f.Behind {
			c := *back.box.Style
			c.Borders, c.Corners, c.Shadows, c.Backdrop = styles.Borders{}, nil, nil, nil
			at := k.own
			cell := bounds
			if back.box.Part == TableGroup && at.rowShift != (point{}) {
				cell = cell.Sub(snapPoint(at.rowShift))
				at.at = at.at.Sub(at.rowShift)
			}
			at.narrow(cell)
			if len(c.BlendModes) == 0 && c.Background.A != 0 {
				// The colour fills a cell that goes on past the row.
				p.emit(at, paint.Command{Node: back.box.Node, Bounds: cell, Colour: c.Background})
				c.Background = color.RGBA{}
			}
			under := *back.box
			under.Style = &c
			p.decorate(&under, decoration.Box{Bounds: snap(back.area.Add(at.at))}, at)
		}
	}
	box := k.f.decorated(k.own.at)
	if b.Part == TableRow || b.Part == TableGroup {
		box.Border = [4]int{} // which its fragment still has the widths of
	}
	if paint.Reach(b.Style.Filters) > 0 && b.Node != nil && k.own.outer != nil {
		at := k.own
		at.ink, at.rounds = at.outer, at.outerRounds
		p.emit(at, paint.Command{Node: b.Node, Bounds: box.Bounds, Crop: true})
	}
	if k.f.part != nil {
		b, box = k.f.sliced(b, box)
	}
	p.mask(b, box, k.own)
	for _, in := range k.f.Box.masked {
		// The edges of an inline box don't go around the blocks in it.
		area := decoration.Box{Bounds: box.Bounds}
		if box.Whole != nil {
			area.Whole = &decoration.Box{Bounds: box.Whole.Bounds}
		}
		p.mask(in, area, k.own)
	}
	p.decorate(b, box, k.own)
	p.rules(k)
	// An automatic focus ring also surrounds visible in-flow child boxes
	// that extend past the element's own border.
	if b.Style.Outline.Style == "auto" && !b.Style.Outline.Inset && !b.Control {
		box.Bounds = k.f.focusBounds(k.own.at, box.Bounds)
	}
	p.outline(b, box, k.own)
}

// mask adds the commands that cut and mask a box and what is in it. As in Chrome, a
// hidden element has no mask for any contents that are visible.
func (p *painter) mask(b *Box, box decoration.Box, at spot) {
	if b.Node == nil {
		return
	}
	if b.Kind != Inline {
		p.cut(b, box, at)
	}
	if b.Style.Masked() && !b.Style.Invisible {
		cmd := decoration.Mask(b.Node, b.Style, box, p.backgrounds)
		for i, im := range b.Style.Mask.Images {
			var source *html.Node
			if id, local := strings.CutPrefix(im.Src, "#"); local {
				source = p.masks.Local(p.page.Root, b.Node, id)
				if p.page.unseen(source) {
					source = nil
				}
			} else if im.Src != "" {
				source = svg.RemoteMask(p.backgrounds[im.ImageSource], im.Src)
			}
			if source != nil {
				img, origin, alpha := p.masks.Image(source, p.page.Styles, box.Bounds.Size())
				if img != nil {
					layer := &cmd.Mask[len(cmd.Mask)-1-i]
					layer.Content = paint.Command{Image: img, Bounds: img.Bounds().Add(origin)}
					cmd.Bounds = cmd.Bounds.Union(layer.Content.Bounds.Add(box.Bounds.Min))
					if b.Style.Mask.Mode(i) == "match-source" {
						layer.Luminance = !alpha
					}
				}
			}
		}
		if b.Style.Mask.Unclipped() {
			cmd.Bounds = decoration.Unbounded(cmd.Bounds)
		}
		if delta := box.Bounds.Min.Sub(cmd.Bounds.Min); delta != (image.Point{}) {
			for i := range cmd.Mask {
				c := &cmd.Mask[i].Content
				c.Bounds = c.Bounds.Add(delta)
				if c.Clip != nil {
					clip := c.Clip.Add(delta)
					c.Clip = &clip
				}
			}
		}
		p.emit(at, cmd)
	}
}

// cut adds the commands that clip a box, and what is in it, to shapes.
func (p *painter) cut(b *Box, box decoration.Box, at spot) {
	if b.Node == nil {
		return
	}
	depth := -1
	for c := range decoration.Clips(b.Style) {
		if depth++; !c.Cut() && b.Kind != Inline {
			continue
		}
		area, cut := decoration.Clip(c, box)
		if cut == nil && b.Kind == Inline && c.ClipPath.Ref == "" {
			area = area.Sub(box.Bounds.Min)
			x0, y0, x1, y1 := float64(area.Min.X), float64(area.Min.Y), float64(area.Max.X), float64(area.Max.Y)
			cut = &paint.Outline{Lines: [][][2]float64{{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}}}
		}
		if cut != nil {
			cut.Depth = depth
			m := affine.Translate(float64(box.Bounds.Min.X), float64(box.Bounds.Min.Y))
			if z := c.ClipPath.Zoom; z != 0 {
				m[0], m[4] = z, z
			}
			p.emit(at, paint.Command{Node: b.Node, Bounds: box.Bounds, Cut: cut, Letters: p.lettering(c.ClipPath, m, at)})
		}
	}
}

// lettering returns the text that a clip-path has in it, moved by m.
func (p *painter) lettering(s *styles.Shape, m affine.Matrix, at spot) *paint.Letters {
	if len(s.Text) == 0 {
		return nil
	}
	if s.Moved != nil {
		m = m.Mul(*s.Moved)
	}
	own := *p
	own.list = &paint.List{}
	at.clip, at.rounds, at.filtered = nil, nil, false
	view := [2]float64{float64(p.page.Width), float64(p.page.Height)}
	for _, t := range s.Text {
		d := drawing{p: &own, at: at, root: t.Node.Parent, view: view, solid: true}
		d.text(t.Node, m.Mul(t.Matrix))
	}
	return &paint.Letters{Commands: own.list.Commands}
}

// abreast returns the box that an inline box would have with its parts on all
// lines side by side, placed so that the given part is where it is painted.
func abreast(all []InlineRect, in InlineRect, part decoration.Box) *decoration.Box {
	before, width := unit(0), unit(0)
	for _, o := range all {
		if o.Box != in.Box {
			continue
		}
		if o.Line < in.Line {
			before += o.Rect.Max.X - o.Rect.Min.X
		}
		width += o.Rect.Max.X - o.Rect.Min.X
	}
	if in.Box.Style.RTL {
		before = width - before - (in.Rect.Max.X - in.Rect.Min.X) // the lines after are on the left
	}
	part.Bounds.Min.X -= before.Round()
	part.Bounds.Max.X = part.Bounds.Min.X + width.Round()
	return &part
}

// resizes reports whether a box has a grip in its corner to resize it with.
func (b *Box) resizes() bool {
	return b.Style.Resize != "" && (b.Style.ClipX || b.Style.ClipY) && b.Field == nil && !b.Replaced && !b.Style.Invisible && (b.Node == nil || b.Node.DataAtom != atom.Input)
}

func (p *painter) grip(k piece) {
	if !p.page.GeometryOnly {
		p.emit(k.inner, decoration.ResizeGrip(k.f.Box.Node, k.f.decorated(k.own.at).PaddingBox()))
	}
}

// content paints a fragment's picture, or the text and inline boxes on its
// lines.
func (p *painter) content(k piece) {
	f, at := k.f, k.own.at
	if b := f.Box; b.Replaced && b.Node != nil && b.Node.DataAtom == atom.Svg {
		p.shapes(b, f.decorated(at).Content(), k.inner)
	}
	if !p.page.GeometryOnly {
		if n := f.Box.Node; n != nil && !f.Box.Style.Invisible {
			p.link(n, snap(f.bounds(at)), k.own, false)
		}
		if b := f.Box; b.Replaced && !b.Style.Invisible {
			box := f.decorated(at)
			if cmd, ok := decoration.Picture(b.Node, b.Style, b.Image, b.Density, box.Content(), box.Exact); ok {
				var clip *paint.ImageClip
				original := cmd
				c := b.Style
				x, y := c.Clips()
				if b.Node.DataAtom == atom.Svg && x != y && !p.page.GeometryOnly {
					if drawing, ok := b.Image.(*svg.Scalable); ok {
						area := cmd.Bounds.Union(p.viewport.Intersect(decoration.Overflow(c, box)))
						if area != cmd.Bounds {
							if img := drawing.FillRegion(cmd.Bounds.Size(), area.Sub(cmd.Bounds.Min)); img != nil {
								cmd.Bounds, cmd.Image, cmd.Exact, cmd.Source = area, img, nil, nil
							}
						}
					}
				}
				if c.Corners != nil && !c.Spills && x == y {
					// A picture is trimmed to the curve of its content edge.
					clip = decoration.Rounded(c, box, "content-box", image.Point{})
					cmd.ImageClip = decoration.Rounded(c, box, "content-box", cmd.Bounds.Min)
				}
				p.emit(k.inner, cmd)
				p.drawing(b, original, k.inner)
				for _, part := range decoration.Player(b.Node, b.Style, box.Content(), clip, p.page.Scripted) {
					p.emit(k.inner, part)
				}
			}
			if area := box.Content(); b.Image == nil && b.Style.Replaces(b.Node) && !area.Empty() {
				p.emit(k.inner, paint.Command{Node: b.Node, Bounds: area, Gradient: b.Style.Drawn.Resolve(float64(area.Dx()), float64(area.Dy()))})
			}
			var lower *styles.Computed
			for _, h := range p.page.Highlights[b.Node] {
				look := *h.Style
				if lower != nil {
					look.HighlightOver(lower)
				}
				lower = &look
				if look.Background.A != 0 {
					p.emit(k.inner, paint.Command{Node: b.Node, Bounds: box.Bounds, Colour: look.Background})
				}
			}
			if b.Selected && !p.page.GeometryOnly {
				if look := p.page.Selection[b.Node]; look.Background.A != 0 {
					p.emit(k.inner, paint.Command{Node: b.Node, Bounds: box.Bounds, Colour: tint(look.Background)})
				}
			}
			if b.Broken {
				inner := k.inner
				inner.narrow(box.Content())
				for _, part := range decoration.BrokenPicture(b.Node, box.Content()) {
					p.emit(inner, part)
				}
			}
		}
		if b := f.Box; b.Control && !b.native() && !b.Style.Invisible {
			p.control(k)
		}
		if f.Box.resizes() && !k.gripped {
			p.grip(k)
		}
		if n := f.Box.Node; n != nil && domframe.IsFrame(n) && !f.Box.Style.Invisible {
			p.frame(n, f.decorated(at).Content(), k.inner)
		}
		defer p.gather(p.list, len(p.list.Commands), f.Box)
	}
	if (p.page.Hits || !p.page.GeometryOnly) && f.Box.Bullet != "" && (f.part == nil && !f.continued() || f.part != nil && f.part.marker) {
		p.bullet(f, k.inner)
	}
	if len(f.Lines) > 0 {
		p.lines(k, nil)
	}
}

// lines paints the text and inline boxes on a fragment's lines, less what is in
// an inline box that is painted on its own, or else only what is in that box.
func (p *painter) lines(k piece, within *Box) {
	f, inner := k.f, k.inner
	if n := f.Box.Node; f.Box.Control && n.DataAtom != atom.Textarea {
		// Text too long for its field is cut off inside the padding, and a
		// button's inside the border.
		box := f.decorated(k.own.at)
		area := box.Content()
		if f.vertical {
			area.Min.X, area.Max.X = box.Bounds.Min.X, box.Bounds.Max.X
		} else {
			area.Min.Y, area.Max.Y = box.Bounds.Min.Y, box.Bounds.Max.Y
		}
		if n.DataAtom == atom.Input && label(n) != "" {
			area = box.PaddingBox()
		}
		inner.narrow(area)
	}
	// Lines move with whatever else is in a box that scrolls.
	at := inner.at
	inlines := f.Inlines
	vertical := f.vertical
	physical := inner
	was := p.lined
	defer func() { p.lined = was }()
	lifted := k.lifted
	shown := func(b *Box) bool { return !lifted || b.lifter(f.Box) == within }
	for i, line := range f.Lines {
		inner := inner
		if p.lined = nil; i == 0 && k.first != nil {
			p.lined = map[*html.Node]*paint.Group{}
			if first := k.first.style; first.Fade > 0 {
				b := f.Box
				for b.Node == nil && b.Parent != nil {
					b = b.Parent
				}
				if up := p.groupOf(b.Node); up == nil || up.Alpha > 0 {
					p.lined[b.Node] = &paint.Group{Parent: up, Alpha: 1 - first.Fade}
				}
			}
		}
		if vertical {
			inner = inner.verticalLine(line, f.Box.Style.BottomUp)
		}
		if i == 0 && k.first != nil && within == nil && (p.page.Hits || !p.page.GeometryOnly) && !f.Box.Style.Invisible {
			p.behindFirstLine(f, *k.first, inner)
		}
		// A later inline background may overlap an earlier atomic inline.
		// Paint it as its content starts, preserving the order of both.
		backgrounds := func(n int) {
			for len(inlines) > 0 && inlines[0].Line == i && inlines[0].firstItem <= n {
				inner := k.inner
				in := inlines[0]
				inlines = inlines[1:]
				if k.lifted && in.Box.lifter(f.Box) != within {
					continue
				}
				look := in.Box.styled(in.lined)
				u := used(look, 0)
				box := painted(in.Rect.Add(at), look.Style.Borders.Widths(), u.pad)
				if p.page.Record && in.Box.Node != nil {
					size := in.Rect.Max.Sub(in.Rect.Min)
					p.place(paint.ElementBox{Node: in.Box.Node, Bounds: box.Bounds, Fraction: box.Lost, ExactSize: [2]float64{pixels(size.X), pixels(size.Y)}, Border: box.Border, Padding: snapEdges(u.pad), Margin: snapEdges(u.margin), Inline: true, Continued: in.noStart || in.Box.noStart}, inner)
				}
				p.hit(in.Box, box.Bounds, inner)
				if p.page.GeometryOnly {
					continue
				}
				if in.Box.Style.ClipPath != nil && !slices.ContainsFunc(f.Inlines[:len(f.Inlines)-len(inlines)-1], func(o InlineRect) bool { return o.Box == in.Box }) {
					// As in other browsers, it is measured from its parts on the first line.
					first := in.Rect
					for _, o := range inlines {
						if o.Box == in.Box && o.Line == in.Line {
							first.Min.X, first.Min.Y = min(first.Min.X, o.Rect.Min.X), min(first.Min.Y, o.Rect.Min.Y)
							first.Max.X, first.Max.Y = max(first.Max.X, o.Rect.Max.X), max(first.Max.Y, o.Rect.Max.Y)
						}
					}
					area := painted(first.Add(at), look.Style.Borders.Widths(), u.pad)
					area.Margin = snapEdges(u.margin)
					p.cut(in.Box, area, inner)
				}
				b, part := in.Box, box
				if look := b.Style.OnFirstLine; i == 0 && k.first != nil && look != nil {
					lined := *b
					lined.Style = look
					b = &lined
				}
				if in.noStart || in.noEnd {
					part.Whole = abreast(f.Inlines, in, box)
				}
				first, last := b.ends()
				if b.noStart || in.noStart {
					b, part = b.without(first), part.Without(first)
				}
				if in.Box.noEnd || in.noEnd {
					b, part = b.without(last), part.Without(last)
				}
				p.mask(b, part, inner)
				p.decorate(b, part, inner)
				if !line.Empty {
					p.outline(b, part, inner)
				}
			}
		}
		// Elision can replace the original items. Highlights also need a
		// complete background pass before they cover the line.
		if line.Elided || len(p.page.Selection) > 0 || len(p.page.Highlights) > 0 {
			backgrounds(len(line.Items))
		}
		left, top := at.X+line.Left, at.Y+line.Top
		items := line.Items
		if line.Elided {
			// The marker stays at the visible edge while the text scrolls.
			shift := k.own.at.X - k.inner.at.X
			if vertical {
				if shift = k.own.at.Y - k.inner.at.Y; f.Box.Style.BottomUp {
					shift = -shift
				}
			}
			if shift != 0 && !line.Clamped {
				line.Room += shift
				left, right := line.span()
				// The scroll offset is rounded to whole pixels.
				line.Elided = line.RTL && (line.Room-left).Round() > 0 || !line.RTL && (right-line.Room).Round() > 0
			}
			if line.Elided {
				items = p.e.elide(line, f.Box)
			}
		}
		p.selected(items, shown, physical, &line, vertical, f.Box.Style.BottomUp)
		held := &queue{p: p, holds: slices.ContainsFunc(items, func(it Item) bool { return len(it.Box.Style.Lines) > 0 && len(it.Box.Style.TextShadows) > 0 })}
		lines := &ruler{p: p, f: f, at: i, line: &line, items: items, left: left, top: top, spot: inner, first: k.first, vertical: vertical, queue: held,
			shown: shown}
		for n, it := range items {
			// Plain inline boundaries do not interrupt the shadow layer.
			if held.holds {
				for _, in := range inlines {
					if in.Line != i || in.firstItem > n {
						break
					}
					c := in.Box.styled(in.lined).Style
					if c.Background.A != 0 || len(c.Backgrounds.Images) > 0 || c.Borders.Widths() != [4]int{} || c.Mask != nil || len(c.Shadows) > 0 || c.Outline.Style != "" {
						held.flush()
						break
					}
				}
			}
			backgrounds(n)
			if k.lifted && it.Box.lifter(f.Box) != within {
				continue
			}
			if unit := k.atoms[it.Frag]; unit != nil {
				held.flush()
				unit.paint(p)
			}
			left, top := left+it.moved.X, top+it.moved.Y
			s := &it.Box.Style.Inherited
			colour := s.Colour
			if i == 0 && k.first != nil && colour == k.first.from && it.Box.inheritsLineColour(f.Box) {
				colour = k.first.to
			}
			bounds := box(left+it.X, top, left+it.X+it.Width, top+line.Height)
			baseline := top + p.textRise(line.Ascent-it.up, it.moved)
			if !p.page.GeometryOnly && !s.Invisible {
				area := bounds
				if it.Text != "" {
					// Something taller on the line is not part of the link.
					own, y := p.e.leading(s), top+line.Ascent-it.up
					area.Min.Y = max(area.Min.Y, y-own.rise)
					area.Max.Y = min(area.Max.Y, y+own.drop)
				}
				p.link(it.Box.Node, snap(area), inner, it.space || it.Text == "")
				if it.Frag == nil {
					p.lineCursor(f.Box, it.Box, snap(area), inner, it.space || it.Text == "")
				}
			}
			if p.page.Hits && it.Text != "" && it.Frag == nil {
				font := p.e.glyphs(s)
				p.textHit(it.Box, snap(box(bounds.Min.X, baseline-font.rise, bounds.Max.X, baseline+font.drop)), inner)
			}
			if p.page.Record && !p.page.ContainersOnly && it.Box.Node != nil && it.Text != "" && !it.space {
				font := p.e.glyphs(s)
				text := box(bounds.Min.X, baseline-font.rise, bounds.Max.X, baseline+font.drop)
				p.place(paint.ElementBox{Node: it.Box.Node, Bounds: snap(text), Content: true}, inner)
			}
			if p.page.GeometryOnly || it.Text == "" || it.Text == zeroText || s.Invisible {
				continue
			}
			// Web fonts may have ink even for an ordinary space.
			blank := it.space
			if blank && s.Web != nil {
				bounds, _, ok := p.e.faces.Face(s.Style).GlyphBounds(' ')
				blank = !ok || bounds.Empty()
			}
			if blank && len(s.Lines) == 0 && len(it.Box.Highlights) == 0 && !it.Box.Selected {
				continue
			}
			area := snap(bounds)
			// Lines through the text go over it, and the others under it.
			lines.rule(n, false)
			if blank {
				lines.rule(n, true)
				continue
			}
			dot := pt(left+it.X, baseline)
			// The edges of inline boxes and places to break don't separate text.
			before := n - 1
			for before >= 0 && !items[before].space && items[before].Frag == nil && (items[before].Text == "" || items[before].Text == zeroText) {
				before--
			}
			follows := before >= 0 && !items[before].space && items[before].Frag == nil
			ink := colour
			if s.TextFill != nil {
				ink = *s.TextFill
			}
			// Each layer's shadows are over those of the layers below it.
			shadows := decoration.Shadows(s.TextShadows, colour)
			for _, look := range it.Box.Highlights {
				if look.Colour != s.Colour {
					colour, ink = look.Colour, look.Colour
				}
				if len(look.TextShadows) > 0 {
					shadows = append(decoration.Shadows(look.TextShadows, colour), shadows...)
				}
			}
			if look := p.selection(it.Box); look != nil {
				if look.Colour != s.Colour {
					colour, ink = look.Colour, look.Colour
				}
				if len(look.TextShadows) > 0 {
					shadows = append(decoration.Shadows(look.TextShadows, colour), shadows...)
				}
			}
			node := it.Box.Node
			if node == nil && it.Box.Parent != nil {
				node = it.Box.Parent.Node // the label of a control
			}
			cmd := paint.Command{Central: vertical && centralBaseline(f.Box.Style), Text: it.Text, Drawn: it.drawn, RTL: it.rtl(), Joined: follows, Style: p.font(it.style()), Colour: ink, Node: node, Bounds: area, Dot: dot, Shadows: shadows}
			target := inner
			if it.upright {
				target = physical
				p.upright(&cmd, &target, line, bounds, it)
			} else if vertical {
				// Shadow offsets are physical. Undo the line rotation
				// before transforming the glyphs and their shadows together.
				turnShadows(cmd.Shadows, f.Box.Style.BottomUp)
			}
			p.lettered(target, cmd, it.Box)
			held.add(target, cmd)
			lines.rule(n, true)
		}
		held.flush()
	}
}

// gaps adds the gaps that a line on some text has around letters that cross it.
// As in Chrome, they are as wide as the line is thick on each side of the ink,
// which has to reach half a pixel into the line. The text starts at a distance
// from the start of the line, which is below the baseline.
func (p *painter) gaps(l *paint.Line, s *styles.Inherited, text string, rtl bool, start float64, below, thick int) [][2]float64 {
	if p.e.crossed == nil {
		p.e.crossed = typography.NewCrossings(p.e.faces)
	}
	top, bottom := float64(below), float64(below+thick)
	switch l.Style {
	case "double":
		if bottom += float64(thick + 1); l.Side < 0 {
			top, bottom = top-float64(thick+1), float64(below+thick)
		}
	case "wavy":
		middle, reach := top+float64((thick+1)*l.Side)+.5, 1.4*float64(thick)+.5
		top, bottom = middle-reach, middle+reach
	}
	around := float64(min(thick, 13))
	gaps := p.e.crossed.Append(l.Gaps, s.Style, text, rtl, start, top+.5, bottom, s.SkipInk == "all")
	for i := len(l.Gaps); i < len(gaps); i++ {
		gaps[i][0] -= around
		gaps[i][1] += around
	}
	return gaps
}

// without returns a box that goes on past one of its edges, which has no rounded
// corners there.
func (b *Box) without(side int) *Box {
	if b.Style.Corners == nil {
		return b
	}
	out, style, corners := *b, *b.Style, *b.Style.Corners
	first, second := side, (side+1)%4 // the corners at the ends of the edge
	corners[first], corners[second] = [2]styles.Length{}, [2]styles.Length{}
	style.Corners, out.Style = &corners, &style
	return &out
}

// behindFirstLine paints the background of ::first-line, which is as wide as what
// is on the line and as tall as its font.
func (p *painter) behindFirstLine(f *Fragment, first firstLine, at spot) {
	look := styles.Computed{Inherited: first.style.Inherited, Background: first.style.Background, Backgrounds: first.style.Backgrounds, BlendModes: first.style.BlendModes}
	if look.Background.A == 0 && len(look.Backgrounds.Images) == 0 {
		return
	}
	line, area := f.Lines[0], rect{}
	for _, it := range line.Items {
		if it.Width > 0 {
			area = area.Union(box(it.X, 0, it.X+it.Width, 1))
		}
	}
	if area.Empty() {
		return
	}
	font, baseline := p.e.glyphs(&first.style.Inherited), at.at.Y+line.Top+line.Ascent
	left := at.at.X + line.Left
	area = box(left+area.Min.X, baseline-font.rise, left+area.Max.X, baseline+font.drop)
	p.hit(f.Box, snap(area), at)
	if p.page.GeometryOnly {
		return
	}
	for _, cmd := range decoration.Commands(first.node, &look, decoration.Box{Bounds: snap(area)}, p.backgrounds) {
		p.emit(at, cmd)
	}
}

// selection is the style of a piece of text that is selected, or nil.
func (p *painter) selection(b *Box) *styles.Computed {
	if !b.Selected || b.Kind != Text || b.Node == nil || b.Node.Parent == nil {
		return nil
	}
	if look, ok := p.page.Selection[b.Node.Parent]; ok {
		return &look
	}
	return nil
}

// selected paints behind the selected text of a line, as tall as the line and
// as the text's own font, whichever reaches further, so that it covers what
// the background of an inline box around the text would.
func (p *painter) selected(items []Item, chosen func(*Box) bool, at spot, line *Line, vertical, up bool) {
	if len(p.page.Selection) == 0 && len(p.page.Highlights) == 0 || p.page.GeometryOnly {
		return
	}
	left, top, height, ascent := line.Left, line.Top, line.Height, line.Ascent
	var end unit
	if vertical && up {
		_, end = line.span()
	}
	for _, it := range items {
		look := p.selection(it.Box)
		if (look == nil || look.Background.A == 0) && len(it.Box.Highlights) == 0 || it.Width <= 0 || it.Box.Style.Invisible || !chosen(it.Box) {
			continue
		}
		text, baseline := p.e.glyphs(&it.Box.Style.Inherited), top+ascent-it.up
		area := box(left+it.X, min(top, baseline-text.rise), left+it.X+it.Width, max(top+height, baseline+text.drop)).Add(it.moved)
		if vertical {
			area = line.verticalRect(area, up, end)
		}
		area = area.Add(at.at)
		for _, layer := range it.Box.Highlights {
			if layer.Background.A != 0 {
				p.emit(at, paint.Command{Node: it.Box.Node, Bounds: snap(area), Colour: layer.Background})
			}
		}
		if look != nil && look.Background.A != 0 {
			p.emit(at, paint.Command{Node: it.Box.Node, Bounds: snap(area), Colour: look.Background})
		}
	}
}

// tint makes an opaque colour partly transparent, as Chrome does over a
// selected picture, to leave what is under it to be seen. Over white it looks as it was, if it can. The
// system's own colour for selected text stays as it is.
func tint(c color.RGBA) color.RGBA {
	if system, _ := colour.System("highlight", false); c.A != 255 || c == system {
		return c
	}
	least := int(min(c.R, c.G, c.B))
	alpha := min(max(255-least, 153), 204)
	mix := func(v uint8) uint8 { return uint8(max(int(v)+alpha-255, 0)) }
	return color.RGBA{mix(c.R), mix(c.G), mix(c.B), uint8(alpha)}
}

// control paints the parts of a form control that are neither its box nor its
// text, where the platform doesn't.
func (p *painter) control(k piece) {
	n, c := k.f.Box.Node, k.f.Box.Style
	box := k.f.decorated(k.own.at).Content()
	if n.DataAtom == atom.Meter && (c.Sideways || c.NoAppearance) || n.DataAtom == atom.Progress || n.DataAtom == atom.Input && control.InputKind(n) == "range" {
		p.gauge(k, box)
		return
	}
	if c.NoAppearance {
		return
	}
	if n.DataAtom == atom.Select {
		for _, cmd := range decoration.MenuArrow(n, c.Colour, box, c.Magnified()) {
			p.emit(k.inner, cmd)
		}
		return
	}
	if n.DataAtom == atom.Audio {
		// Until the media has a duration, the seek track has no progress.
		p.pill(k, box, color.RGBA{241, 243, 244, 255})
		r := min(box.Dy()/2, box.Dx()/5)
		if r > 0 {
			pad := r / 2
			button := image.Rect(box.Min.X+pad, box.Min.Y+pad, box.Min.X+pad+r, box.Min.Y+pad+r)
			p.pill(k, button, color.RGBA{213, 217, 220, 255})
			mid := box.Min.Y + box.Dy()/2
			p.pill(k, image.Rect(button.Max.X+pad, mid-2, box.Max.X-r, mid+2), color.RGBA{173, 179, 184, 255})
		}
		return
	}
	if n.DataAtom == atom.Meter {
		fraction, ink := meterLevel(n)

		box.Min.Y += box.Dy() / 4
		box.Max.Y = box.Min.Y + max(1, box.Dy()*2/3)
		p.pill(k, box, color.RGBA{220, 220, 220, 255})
		width := int(math.Round(float64(box.Dx()) * fraction))
		if c.RTL {
			box.Min.X = box.Max.X - width
		} else {
			box.Max.X = box.Min.X + width
		}
		p.pill(k, box, ink)
		return
	}
	if n.DataAtom != atom.Input {
		return
	}
	checked := state.Checked(n)
	if _, ok := state.Attr(n, "switch"); ok && control.InputKind(n) == "checkbox" {
		ink := color.RGBA{114, 119, 126, 255}
		if checked {
			ink = color.RGBA{0, 117, 255, 255}
		}
		budget := 256
		if formstate.Matches(n, "disabled", &budget) {
			ink = color.RGBA{ink.R/2 + 127, ink.G/2 + 127, ink.B/2 + 127, 255}
		}
		p.pill(k, box, ink)
		thumb := box.Inset(max(1, min(box.Dx(), box.Dy())/9))
		size := min(thumb.Dx(), thumb.Dy())
		if checked != c.RTL {
			thumb.Min = thumb.Max.Sub(image.Pt(size, size))
		} else {
			thumb.Max = thumb.Min.Add(image.Pt(size, size))
		}
		p.pill(k, thumb, color.RGBA{255, 255, 255, 255})
		return
	}
	if img := decoration.Mark(control.InputKind(n), checked, c.Dark); img != nil {
		p.emit(k.inner, paint.Command{Bounds: box, Node: n, Image: img})
	}
}

func (p *painter) pill(k piece, box image.Rectangle, ink color.RGBA) {
	if box.Empty() {
		return
	}
	r := min(box.Dx(), box.Dy()) / 2
	pt := image.Pt(r, r)
	p.emit(k.inner, paint.Command{Node: k.f.Box.Node, Bounds: box, Colour: ink, Box: &paint.Box{Corners: [4]image.Point{pt, pt, pt, pt}}})
}

// A meter is green in the optimum region, red in the opposite outer
// region and yellow otherwise.
func meterLevel(n *html.Node) (float64, color.RGBA) {
	attr := func(key string, fallback float64) float64 {
		raw, _ := state.Attr(n, key)
		if x, err := value.Number(strings.TrimSpace(raw)); err == nil {
			return x
		}
		return fallback
	}
	lo := attr("min", 0)
	hi := max(lo, attr("max", 1))
	if hi == lo {
		return 0, color.RGBA{}
	}
	low := min(hi, max(lo, attr("low", lo)))
	high := min(hi, max(low, attr("high", hi)))
	v := min(hi, max(lo, attr("value", 0)))
	optimum := attr("optimum", (lo+hi)/2)
	ink := color.RGBA{20, 145, 50, 255}
	if optimum < low && v > high || optimum > high && v < low {
		ink = color.RGBA{202, 42, 35, 255}
	} else if optimum < low && v > low || optimum > high && v < high || optimum >= low && optimum <= high && (v < low || v > high) {
		ink = color.RGBA{226, 166, 0, 255}
	}
	return (v - lo) / (hi - lo), ink
}

// By default decorations omit spaces at the edges of the line.
func (p *painter) trimDecoration(s *styles.Inherited, items []Item, first, last bool, from, to unit) (unit, unit) {
	start, end := s.SkipSpaces != "end", s.SkipSpaces != "start"
	if s.RTL {
		start, end = end, start
	}
	if start && (first || s.SkipSpaces == "all") {
		for j := 0; j < len(items); j++ {
			item := items[j]
			if item.space || strings.TrimSpace(item.Text) == "" {
				from = max(from, item.X+item.Width)
				continue
			}
			if rest := strings.TrimLeftFunc(item.Text, unicode.IsSpace); len(rest) < len(item.Text) {
				_, width := p.e.faces.Measure(item.Box.Style.Style, rest)
				from = max(from, item.X+item.Width-width)
			}
			break
		}
	}
	if end && (last || s.SkipSpaces == "all") {
		for j := len(items) - 1; j >= 0; j-- {
			item := items[j]
			if item.space || strings.TrimSpace(item.Text) == "" {
				to = min(to, item.X)
				continue
			}
			if rest := strings.TrimRightFunc(item.Text, unicode.IsSpace); len(rest) < len(item.Text) {
				_, width := p.e.faces.Measure(item.Box.Style.Style, item.Text[len(rest):])
				to = min(to, item.X+item.Width-width)
			}
			break
		}
	}
	if s.SkipSpaces == "all" {
		to -= units(s.LetterSpacing)
	}
	return from, to
}

// spaceGaps adds the interior spaces of a preserved run to the ink gaps.
func (p *painter) spaceGaps(line *paint.Line, s *styles.Inherited, item *Item, left, from unit, origin int) {

	x := item.X
	for text := item.Text; text != ""; {
		at := strings.IndexFunc(text, unicode.IsSpace)
		if at < 0 {
			break
		}
		rest := strings.TrimLeftFunc(text[at:], unicode.IsSpace)
		_, word := p.e.faces.Measure(s.Style, text[:at])
		_, spaces := p.e.faces.Measure(s.Style, text[at:len(text)-len(rest)])
		x += word
		x0, x1 := x-units(s.LetterSpacing), x+spaces
		if item.rtl() {
			right := 2*item.X + item.Width
			x0, x1 = right-x1, right-x0
		}
		if at != 0 || len(text) != len(item.Text) || item.X > from {
			line.Gaps = append(line.Gaps, [2]float64{pixels(left+x0) - float64(origin), pixels(left+x1) - float64(origin)})
		}
		x += spaces
		text = rest
	}
}
