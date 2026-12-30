package box

import (
	"image"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// snapping is a box that scrolls, as what is in it finds its place there.
type snapping struct {
	port  *paint.SnapPort
	style *styles.Computed
	start point          // of what scrolls, before the matrix
	m     *affine.Matrix // from there to the page
}

// newSnapping starts the record of a box that scrolls. Its areas are only of
// use if it snaps, so it keeps none otherwise.
func newSnapping(n *html.Node, c *styles.Computed, start point, m *affine.Matrix, size image.Point) *snapping {
	s := &snapping{port: &paint.SnapPort{Node: n, Size: size}, style: c, start: start, m: m}
	switch c.Snap.Axis {
	case "x", "y":
		s.port.Axes[0], s.port.Axes[1] = c.Snap.Axis == "x", c.Snap.Axis == "y"
	case "both", "pair":
		s.port.Pair = c.Snap.Axis == "pair"
		s.port.Axes = [2]bool{true, true}
	case "inline", "block":
		down := (c.Snap.Axis == "block") != c.Sideways
		s.port.Axes[0], s.port.Axes[1] = !down, down
	}
	s.port.Mandatory = c.Snap.Mandatory
	for i, side := range c.Snap.Padding {
		if base := size.Y; side.Set {
			if i%2 == 1 {
				base = size.X
			}
			s.port.Padding[i] = max(0, side.Pixels(base))
		}
	}
	return s
}

func (s *snapping) snaps() bool { return s.port.Axes[0] || s.port.Axes[1] }

// snapPage lets the page itself snap, as the root element says.
func (l *layer) snapPage(r *Result, start *spot) {
	var root *html.Node
	for n := range r.page.Styles {
		if n.DataAtom == atom.Html && n.Parent != nil && n.Parent.Type == html.DocumentNode {
			root = n
			break
		}
	}
	if c := r.page.Styles[root]; root != nil && c.Snap != nil {
		// The page is written the way that its body is.
		for n := range root.ChildNodes() {
			if n.DataAtom == atom.Body {
				body := r.page.Styles[n]
				c.Sideways, c.VerticalRL, c.BottomUp, c.RTL = body.Sideways, body.VerticalRL, body.BottomUp, body.RTL
			}
		}
		if s := newSnapping(root, &c, start.at.Sub(r.Root.Pos), nil, snapPoint(l.view.Max.Sub(l.view.Min))); s.snaps() {
			start.snap, start.nearest = [2]*snapping{s, s}, s.style
			l.snaps = append(l.snaps, s.port)
		}
	}
}

// snapPort makes a box that scrolls the one that what is in it snaps to, on the
// axes that it scrolls.
func (l *layer) snapPort(f *Fragment, own spot, inner *spot, across, down bool) {
	// A scroll container without snapping still hides its ancestor on
	// the axes it scrolls, and determines the writing mode for alignment.
	var s *snapping
	if f.Box.Style.Snap != nil {
		size := f.Size.Sub(pt(f.Border[1]+f.Border[3], f.Border[0]+f.Border[2]))
		start := inner.at.Add(pt(f.Border[3], f.Border[0]))
		s = newSnapping(f.Box.Node, f.Box.Style, start, own.m, snapPoint(size))
		if s.snaps() && f.Box.Node != nil {
			s.port.Least, s.port.Most = f.scrolls()
			l.snaps = append(l.snaps, s.port)
		}
	}
	if across {
		inner.snap[0] = s
	}
	if down {
		inner.snap[1] = s
	}
	inner.nearest = f.Box.Style
}

// snapArea records a box that something it scrolls in can snap to.
func (p spot) snapArea(f *Fragment) {
	p.snapRect(f, f.Box.Style.Snap, f.Size, f.part != nil)
}

func (p spot) snapRect(f *Fragment, c *styles.ScrollSnap, size point, split bool) {
	if c == nil || c.Align == [2]string{} || f.Box.Node == nil {
		return
	}
	for axis, s := range p.snap {
		if s == nil || !s.snaps() || axis == 1 && s == p.snap[0] {
			continue
		}
		area := paint.SnapArea{Node: f.Box.Node, Order: f.Box.seq, Always: c.Always}
		at := p.at.Sub(s.start)
		area.Bounds = snap(rect{Min: at, Max: at.Add(size)})
		if p.m != s.m {
			// It has a transform that what scrolls it does not.
			m := affine.Matrix{1, 0, 0, 0, 1, 0}
			if p.m != nil {
				m = *p.m
			}
			if s.m != nil {
				back, ok := s.m.Inverse()
				if !ok {
					continue
				}
				m = back.Mul(m)
			}
			area.Bounds = m.Bounds(snap(rect{Min: p.at, Max: p.at.Add(size)})).Sub(snapPoint(s.start))
		}
		area.Bounds.Min = area.Bounds.Min.Sub(image.Pt(int(c.Margin[3]), int(c.Margin[0])))
		area.Bounds.Max = area.Bounds.Max.Add(image.Pt(int(c.Margin[1]), int(c.Margin[2])))
		for i := range area.Align {
			if p.snap[i] != s {
				continue
			}
			// What doesn't fit goes by how it is written itself.
			names, by, size := p.nearest, s.style, area.Bounds.Dx()-s.port.Size.X+s.port.Padding[1]+s.port.Padding[3]
			if i == 1 {
				size = area.Bounds.Dy() - s.port.Size.Y + s.port.Padding[0] + s.port.Padding[2]
			}
			if size > 0 {
				names, by = f.Box.Style, f.Box.Style
			}
			area.Align[i] = snapAlign(names, by, c.Align, i)
		}
		if split {
			// The pieces of a box that is split between columns are one area.
			if i := slices.IndexFunc(s.port.Areas, func(a paint.SnapArea) bool { return a.Node == area.Node }); i >= 0 {
				s.port.Areas[i].Bounds = s.port.Areas[i].Bounds.Union(area.Bounds)
				continue
			}
		}
		if s.port.Pair && (area.Align[0] == paint.SnapNone || area.Align[1] == paint.SnapNone) {
			continue
		}
		if area.Align != [2]paint.SnapAlign{} {
			s.port.Areas = append(s.port.Areas, area)
		}
	}
}

// snapAlign is where an area aligns on an axis. Which way the block axis runs
// goes by one box, and which end the axis starts from by another.
func snapAlign(names, by *styles.Computed, align [2]string, axis int) paint.SnapAlign {
	name := align[0]
	if (axis == 0) != names.Sideways {
		name = align[1]
	}
	left, up := by.ScrollsBack()
	turned := axis == 0 && left || axis == 1 && up
	switch {
	case name == "":
		return paint.SnapNone
	case name == "center":
		return paint.SnapCenter
	case (name == "start") != turned:
		return paint.SnapStart
	}
	return paint.SnapEnd
}

// Rest scrolls each box that nothing has scrolled yet to where it snaps, and
// reports whether any moved.
func (r *Result) Rest(list *paint.List) (moved bool) {
	for _, port := range list.Snaps {
		least, most := port.Least, port.Most
		scroll, ok := r.page.Scroll[port.Node]
		if port.Node.DataAtom == atom.Html {
			if r.page.Layers {
				continue // the page is scrolled by what shows it
			}
			most = list.Bounds.Size().Sub(port.Size)
			most.X, most.Y = max(0, most.X), max(0, most.Y)
		}
		if ok && scroll.Placed {
			continue
		}
		at := port.Snap(image.Point{}, image.Point{}, least, most, false)
		if at == scroll.Offset {
			continue
		}
		if r.page.Scroll == nil {
			r.page.Scroll = map[*html.Node]paint.Scroller{}
		}
		scroll.Offset = at
		r.page.Scroll[port.Node] = scroll
		moved = true
	}
	return moved
}
