package box

import (
	"fmt"
	"image"
	"net/url"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Result is a finished layout. Painting and geometry only read it.
type Result struct {
	Root  *Fragment
	Width int
	Stats Stats

	page       Page
	e          *engine
	boxes      map[*html.Node][]*Box
	drawings   []*Box // those of inline SVG
	sticky     bool   // whether any box is sticky, pinned or not
	turn       uint32 // counts removals, see fate
	trace      *trace // what each box painted in the last list, if that is kept
	pins       []Pin
	tableParts int
	// Only scratch storage is reused. The previous list may still be on screen.
	flow                             []piece
	links                            map[*html.Node]*link
	groups                           map[*html.Node]*paint.Group
	hitCount, linkCount, cursorCount int
}

// Page is what there is to lay out. Only the document, its styles and the
// width are needed. Fixed boxes, and absolutely positioned ones with no
// positioned ancestor, are placed in the viewport.
type Page struct {
	AnchorMotion *styles.Motion
	// ExternalAnchor records subtrees whose anchors position outside boxes.
	ExternalAnchor func(*html.Node)
	// PreferredPosition keeps the fitting placement during a scroll.
	PreferredPosition func(*html.Node, *styles.Anchoring) int
	// PositionChoice records the fitting alternative, or returns the
	// previous frame's choice when none fit. Zero is the base placement.
	PositionChoice func(*html.Node, *styles.Anchoring, int) int

	URL           *url.URL
	Root          *html.Node
	Styles        styles.Map
	Images        map[*html.Node]image.Image
	Density       map[*html.Node]float64             // of the pixels in an image
	Shapes        map[styles.ImageSource]image.Image // pictures that floats can take their shapes from
	Broken        map[*html.Node]bool                // pictures that failed to load
	Width, Height int                                // of the viewport
	Zoom          float64                            // the pixel grid that lines of text snap to

	// Layers keeps fixed boxes apart from the page, and Sticky does the same
	// for sticky boxes that have room to move. Both need a height.
	Layers, Sticky bool

	// Record adds the box of every element to the list that Paint returns, and
	// those of the lines of inline elements and of text.
	Record bool
	// ImageBoxes keeps positions of placeholders even where nothing paints.
	ImageBoxes bool
	// Hits records where the pointer is on each element.
	Hits bool
	// GeometryOnly records boxes for one-shot measurements without painting content.
	GeometryOnly bool
	// NoScrollbars leaves out the scrollbars that the page styles.
	NoScrollbars bool
	// Scripted leaves the controls of a video to the page, unless it asks for them.
	Scripted bool
	// ContainersOnly restricts a size probe to its query containers.
	ContainersOnly bool
	// ProbeStyles reuses boxes and styles between sequential measurements.
	// Discard the previous box tree before using it again.
	ProbeStyles *StyleBuffer

	Hidden func(*html.Node) bool // elements to leave out, such as ads
	// Idle are the elements whose contents content-visibility: auto skips,
	// being far from view.
	Idle map[*html.Node]bool
	Link func(*html.Node) *url.URL // where an a element goes, if anywhere
	// Controls are the form controls that the view places over the page.
	Controls *forms.Document
	// Scroll has the ID and offset of each box that can scroll.
	Scroll map[*html.Node]paint.Scroller
	// Selection has the style of selected text in each element, if any is.
	Selection  styles.Map
	Highlights map[*html.Node][]Highlight
	// Frame returns the page inside an iframe, with all that is in it made some
	// times larger, and whether its links work.
	Frame func(n *html.Node, size image.Point, by float64) (page *paint.List, links bool)
}

// Layout builds the box tree of a page and lays it out.
func Layout(page Page) *Result {
	if page.Zoom == 0 {
		page.Zoom = 1
	}
	width := page.Width
	e := &engine{zoom: page.Zoom, faces: typography.Faces{}, sizes: map[*Box][2]unit{}, known: map[*Box]unit{}, contained: map[*Box]*content{}, leadings: map[*styles.Inherited]extent{}, viewport: image.Pt(width, page.Height)}
	if page.ProbeStyles != nil {
		e.advances = &page.ProbeStyles.widths
	} else {
		// Intrinsic sizing and final layout often measure the same words.
		e.advances = new(memo.Cache[typography.Style, *typography.Advances])
	}
	e.view, e.page = Build(page), &page
	e.lineDefaults(page.Root)
	page.ProbeStyles = nil // Do not retain unused boxes from a larger measurement.
	r := &Result{Width: width, page: page, e: e}
	sticky := false
	var tables []*Box
	e.view.walk(nil, func(b, parent *Box) {
		b.Parent = parent
		if b.Kind != Text {
			e.characters(b.Style)
			sticky = sticky || b.Style.Position == "sticky"
		}
		if b.grid != nil {
			tables = append(tables, b)
		}
	})
	for _, b := range tables {
		r.tableParts += len(b.grid.rows) + len(b.Children)
		b.columnWidths() // again, as some may have been in characters
	}
	r.Root = e.layout(e.view, space(px(width)))
	e.advances = nil // Do not retain measurements with the result.
	r.Stats = e.Stats
	if r.sticky = sticky; sticky {
		r.pins = r.findPins()
	}
	return r
}

// walk includes positioned boxes and markers with their layout parents.
func (b *Box) walk(parent *Box, visit func(*Box, *Box)) {
	visit(b, parent)
	b.each(func(k *Box) { k.walk(b, visit) })
}

// each visits what is directly in a box, in the order of walk.
func (b *Box) each(visit func(*Box)) {
	for _, k := range b.Children {
		visit(k)
		if k.Held != nil {
			visit(k.Held)
		}
	}
	if b.Marker != nil {
		visit(b.Marker)
	}
	if b.Legend != nil {
		visit(b.Legend)
	}
	for _, k := range b.Outs {
		visit(k)
	}
	for _, k := range b.Foreign {
		visit(k)
	}
}

// index finds the boxes of each element, which one-shot layouts never need.
func (r *Result) index() {
	if r.boxes != nil {
		return
	}
	r.boxes = make(map[*html.Node][]*Box)
	r.e.view.walk(nil, func(b, _ *Box) {
		if b.Node == nil || b.Kind == Text {
			return
		}
		r.boxes[b.Node] = append(r.boxes[b.Node], b)
		if b.Node.DataAtom == atom.Svg {
			r.drawings = append(r.drawings, b)
		}
	})
}

// characters turns widths in ch units into pixels, which takes the font. The
// space that the page puts between letters is not part of one.
func (e *engine) characters(c *styles.Computed) {
	for _, l := range []*styles.Length{&c.Width, &c.MaxWidth} {
		if l.Characters {
			l.Value, l.Characters = value.Characters(l.Value, e.faces.Advance(c.Style, '0')), false
		}
	}
}

// Update gives an element a new computed style and lays the page out again.
// Only the element's boxes and their ancestors are laid out: every other
// box is given the same input as before, so its fragment is reused.
//
// It covers a change of style. A change that adds or removes boxes, such as
// a new display value or a new child, would also rebuild the boxes of the
// parent container, which it does not do.
func (r *Result) Update(n *html.Node, c styles.Computed) {
	r.index()
	r.e.characters(&c)
	for _, b := range r.boxes[n] {
		b.Style, b.own = &c, nil
		r.stale(b)
	}
	r.e.Stats = Stats{}
	r.Root = r.e.layout(r.e.view, space(px(r.Width)))
	r.Stats = r.e.Stats
	r.pins = r.findPins()
}

// stale forgets what was found for a box and those that it is in.
func (r *Result) stale(b *Box) {
	for a := b; a != nil; a = a.Parent {
		delete(r.e.sizes, a)
		delete(r.e.known, a)
		a.cache = nil
		delete(r.e.contained, a)
		if a.Format == Table {
			a.tabulate(nil)
		}
	}
}

// Repaint takes on the new styles of some elements, given their old ones. The
// page's styles already have them. It returns the boxes that can look different,
// or false, with nothing changed, if they need more than painting again.
func (r *Result) Repaint(old styles.Map) ([]*Box, bool) {
	for n, was := range old {
		if n.Data == "rect" && n.Namespace == "svg" {
			continue // Its size is only that of a shape in a drawing.
		}
		now, ok := r.page.Styles[n]
		if !ok || !was.Repaints(&now) {
			return nil, false
		}
	}
	r.index()
	// Layout finds the parts of a table that there is something to paint behind.
	shown := func(c *styles.Computed) bool { return c.Background.A != 0 || len(c.Backgrounds.Images) > 0 }
	for n, was := range old {
		now := r.page.Styles[n]
		for _, b := range r.boxes[n] {
			if b.Part != "" && b.Part != TableCell && shown(&was) != shown(&now) {
				return nil, false
			}
		}
	}
	type fresh struct {
		style *styles.Computed
		from  styles.Computed
		all   bool
	}
	var list []fresh
	var touched []*Box
	drawn := map[*Box]image.Image{}
	for _, b := range r.drawings {
		if img := r.page.Images[b.Node]; !samePicture(img, b.Image) {
			if !sameSize(img, b.Image) {
				return nil, false
			}
			drawn[b] = img
			touched = append(touched, b)
		}
	}
	for n, was := range old {
		now := r.page.Styles[n]
		// The text and anonymous boxes of an element have its style, or a copy
		// of what they inherit. They end where those of another element start.
		var inside func(b, parent *Box) bool
		inside = func(b, parent *Box) bool {
			if b.Node != nil && b.Kind != Text {
				return true
			}
			touched = append(touched, b)
			if b.Style != parent.Style && b.Kind != Placeholder {
				if !was.Inherited.Painted(&b.Style.Inherited) {
					return false
				}
				list = append(list, fresh{b.Style, now, false})
			}
			same := true
			b.each(func(k *Box) { same = same && inside(k, b) })
			return same
		}
		for _, b := range r.boxes[n] {
			touched = append(touched, b)
			if b.Parent == nil || b.Style != b.Parent.Style {
				if !was.Painted(b.Style) {
					return nil, false
				}
				list = append(list, fresh{b.Style, now, true})
			}
			same := true
			b.each(func(k *Box) { same = same && inside(k, b) })
			if !same {
				return nil, false
			}
		}
	}
	for _, f := range list {
		if f.all {
			f.style.Repaint(&f.from)
		} else {
			f.style.Inherited.Repaint(&f.from.Inherited)
		}
	}
	for b, img := range drawn {
		b.Image = img
	}
	return touched, true
}

// sameSize is whether one drawing takes the space of another.
func sameSize(a, b image.Image) bool {
	v, ok := a.(*svg.Scalable)
	w, other := b.(*svg.Scalable)
	return ok && other && v.Bounds() == w.Bounds() && v.Ratio == w.Ratio && v.Fluid == w.Fluid && v.Natural == w.Natural
}

// Close releases the fonts the layout holds.
func (r *Result) Close() { r.e.faces.Close() }

// Geometry is the border box of an element, with one rectangle per line for
// an inline box or a text node.
type Geometry struct {
	Bounds image.Rectangle
	Rects  []image.Rectangle
}

// walk visits every fragment with its place on the page and that of its
// contents, including inline-blocks placed on lines.
func (r *Result) walk(visit func(f *Fragment, own, inner spot)) {
	var step func(*Fragment, spot)
	step = func(f *Fragment, p spot) {
		p = p.enter(f)
		inner := p.contents(f)
		visit(f, p, inner)
		f.each(func(k *Fragment, pos point) {
			next := inner
			next.at = inner.at.Add(pos)
			step(k, next)
		})
	}
	step(r.Root, spot{at: r.Root.Pos, root: true})
}

func (r *Result) Geometry() map[*html.Node]Geometry {
	out := map[*html.Node]Geometry{}
	add := func(n *html.Node, p spot, area rect) {
		if n == nil {
			return
		}
		rect := p.bounds(snap(area))
		g := out[n]
		g.Rects = append(g.Rects, rect)
		g.Bounds = g.Bounds.Union(rect)
		out[n] = g
	}
	r.walk(func(f *Fragment, own, _ spot) {
		at := own.at
		add(f.Box.Node, own, f.bounds(at))
		for _, in := range f.Inlines {
			add(in.Box.Node, own, in.Rect.Add(at))
		}
		for _, line := range f.Lines {
			var node *html.Node
			var area rect
			var end unit
			if f.vertical && f.Box.Style.BottomUp {
				_, end = line.span()
			}
			for _, it := range line.Items {
				if it.Text == "" || it.space {
					continue
				}
				if it.Box.Node != node {
					add(node, own, area)
					node, area = it.Box.Node, rect{}
				}
				r := box(line.Left+it.X, line.Top, line.Left+it.X+it.Width, line.Top+line.Height).Add(it.moved)
				if f.vertical {
					r = line.verticalRect(r, f.Box.Style.BottomUp, end)
				}
				area = area.Union(r.Add(at))
			}
			add(node, own, area)
		}
	})
	return out
}

// Dump prints the fragment tree, one box per line with its border box.
func (r *Result) Dump() string {
	var out strings.Builder
	depth := map[*Fragment]int{}
	var index func(*Fragment, int)
	index = func(f *Fragment, d int) {
		depth[f] = d
		for _, k := range f.Children {
			index(k, d+1)
		}
		for _, line := range f.Lines {
			for _, it := range line.Items {
				if it.Frag != nil {
					index(it.Frag, d+2)
				}
			}
		}
	}
	index(r.Root, 0)
	formats := [...]string{"flow", "lines", "row", "grid", "column", "table"}
	r.walk(func(f *Fragment, own, _ spot) {
		pad := strings.Repeat("  ", depth[f])
		fmt.Fprintf(&out, "%s%s %s %v margin=%v\n", pad, name(f.Box), formats[f.Box.Format], own.bounds(snap(f.bounds(own.at))), snapEdges(f.Margin))
		for i, line := range f.Lines {
			var words []string
			for _, it := range line.Items {
				if it.Text != "" && !it.space {
					words = append(words, it.Text)
				} else if it.Frag != nil {
					words = append(words, "["+name(it.Box)+"]")
				}
			}
			fmt.Fprintf(&out, "%s  line %d y=%d h=%d %q\n", pad, i, (own.at.Y + line.Top).Round(), line.Height.Round(), strings.Join(words, " "))
		}
	})
	return out.String()
}

// Highlight applies a custom highlight style to a byte range in a node.
type Highlight struct {
	Name     string
	From, To int
	Style    *styles.Computed
}
