package box

import (
	"image"
	"reflect"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// Relayout lays out a page that is a later state of the one this layout was
// made for, such as after a script has added or removed elements. From maps
// each node that the page still has to the node it was. A box is kept, with
// what layout found for it, if it and everything in it is as it was, so only
// the boxes that differ and those around them are laid out again.
//
// The old layout is used up: only Close may be called on it afterwards.
func (r *Result) Relayout(page Page, from map[*html.Node]*html.Node) *Result {
	if page.Zoom == 0 {
		page.Zoom = 1
	}
	old := &r.page
	if page.Width != old.Width || page.Height != old.Height || page.Zoom != old.Zoom || page.Layers != old.Layers || page.Sticky != old.Sticky ||
		page.Record != old.Record || page.Hits != old.Hits || page.GeometryOnly != old.GeometryOnly || page.Scripted != old.Scripted ||
		page.ContainersOnly != old.ContainersOnly || len(page.Idle) > 0 || len(old.Idle) > 0 {
		return Layout(page)
	}
	was := r.e
	// The old boxes have their own styles. Release both references to the
	// old cascade before building another full set of boxes.
	r.page.Styles, was.page.Styles = nil, nil
	e := &engine{zoom: page.Zoom, faces: was.faces, sizes: map[*Box][2]unit{}, known: map[*Box]unit{}, contained: map[*Box]*content{}, leadings: map[*styles.Inherited]extent{}, viewport: image.Pt(page.Width, page.Height)}
	was.faces = typography.Faces{}
	e.view, e.page = Build(page), &page
	e.lineDefaults(page.Root)
	e.view.walk(nil, func(b, parent *Box) {
		b.Parent = parent
		if b.Kind != Text {
			e.characters(b.Style)
		}
	})
	g := graft{from: from, was: was, e: e, old: map[*html.Node]*Box{}, made: map[*html.Node]int{}, known: styles.Likeness{}}
	// Only an element with one box, then and now, can be told apart.
	several := map[*html.Node]bool{}
	was.view.walk(nil, func(b, _ *Box) {
		if b.Node == nil || b.Kind == Text {
			return
		}
		if g.old[b.Node] != nil {
			several[b.Node] = true
		}
		g.old[b.Node] = b
	})
	for n := range several {
		delete(g.old, n)
	}
	e.view.walk(nil, func(b, _ *Box) {
		if b.Node != nil && b.Kind != Text {
			g.made[b.Node]++
		}
	})
	if g.same(e.view, was.view) {
		g.adopt(e.view, was.view)
		e.view = was.view
	}
	next := &Result{Width: page.Width, page: page, e: e}
	sticky := false
	e.view.walk(nil, func(b, parent *Box) {
		b.Parent = parent
		if b.Kind != Text {
			sticky = sticky || b.Style.Position == "sticky"
		}
		if b.grid != nil && !g.kept[b] {
			b.columnWidths() // again, as some may have been in characters
		}
	})
	next.Root = e.layout(e.view, space(px(page.Width)))
	next.Stats = e.Stats
	if next.sticky = sticky; sticky {
		next.pins = next.findPins()
	}
	return next
}

// graft moves boxes from an old layout into the box tree of a new one.
type graft struct {
	from   map[*html.Node]*html.Node
	was, e *engine
	old    map[*html.Node]*Box // the one box that an old node had
	made   map[*html.Node]int  // how many a new node has
	kept   map[*Box]bool       // old boxes that are in the new tree
	known  styles.Likeness     // what the two pages' styles share
}

// same reports whether a new box and all in it are as an old box was. Where
// they are not, the boxes in it that are take the place of the new ones. The
// old box is nil if the new one has none to be like.
func (g *graft) same(b, old *Box) bool {
	shape := old != nil && g.alike(b, old)
	all := shape
	type slot struct {
		at  **Box
		old *Box
	}
	var found []slot
	visit := func(at **Box, before *Box) {
		k := *at
		if k == nil {
			return
		}
		if before == nil || !g.pair(k, before) {
			before = nil
			if n := k.Node; n != nil && k.Kind != Text && g.made[n] == 1 {
				before = g.old[g.from[n]]
			}
			all = false
		}
		if g.same(k, before) {
			found = append(found, slot{at, before})
		} else {
			all = false
		}
	}
	list := func(now, before []*Box) {
		for i := range now {
			var o *Box
			if i < len(before) {
				o = before[i]
			}
			visit(&now[i], o)
			if now[i].Held != nil {
				var held *Box
				if o != nil {
					held = o.Held
				}
				visit(&now[i].Held, held)
			}
		}
	}
	var o Box
	if shape {
		o = *old
	}
	list(b.Children, o.Children)
	visit(&b.Marker, o.Marker)
	visit(&b.Legend, o.Legend)
	list(b.Outs, o.Outs)
	list(b.Foreign, o.Foreign)
	if all {
		return true
	}
	for _, s := range found {
		g.keep(b, s.at, s.old)
	}
	return false
}

// keep reuses an unchanged subtree inside a box that changed. A table's
// grid points at its new rows and cells, so keep those boxes in place and
// reuse the independent boxes inside them instead.
func (g *graft) keep(parent *Box, at **Box, old *Box) {
	k := *at
	if k.Part != "" {
		for i := range k.Children {
			g.keep(k, &k.Children[i], old.Children[i])
		}
		return
	}
	if len(k.Chain) > 0 || len(old.Chain) > 0 || k.Kind == Text || k.Kind == Placeholder || k.base != nil || old.base != nil {
		return
	}
	g.adopt(k, old)
	old.Parent = parent
	*at = old
}

// pair reports whether a new box stands for the same thing as an old one.
func (g *graft) pair(b, old *Box) bool {
	switch {
	case b.Node == nil || old.Node == nil:
		return b.Node == old.Node
	case g.from[b.Node] == old.Node:
		return true
	}
	// What a style generates has nodes of its own each time.
	return generated(b.Node) && generated(old.Node) && b.Node.Type == old.Node.Type && b.Node.Data == old.Node.Data
}

// generated reports whether a node is, or is in, what a style adds to an
// element, such as ::before.
func generated(n *html.Node) bool {
	for range 4 {
		if n == nil {
			break
		}
		if strings.HasPrefix(n.Data, "::") {
			return true
		}
		n = n.Parent
	}
	return false
}

// alike reports whether a new box is as an old one was, leaving aside what
// is in them.
func (g *graft) alike(b, old *Box) bool {
	if !g.pair(b, old) || b.Kind != old.Kind || b.Format != old.Format || b.Part != old.Part || b.Text != old.Text || b.Selected != old.Selected || b.Out != old.Out ||
		b.Replaced != old.Replaced || b.Control != old.Control || b.Bullet != old.Bullet || b.Broken != old.Broken || b.Density != old.Density ||
		b.noStart != old.noStart || b.noEnd != old.noEnd || b.faded != old.faded || b.kept != old.kept ||
		len(b.Children) != len(old.Children) || len(b.Outs) != len(old.Outs) || len(b.Foreign) != len(old.Foreign) || len(b.Chain) != len(old.Chain) ||
		(b.Held == nil) != (old.Held == nil) || (b.Marker == nil) != (old.Marker == nil) || (b.Legend == nil) != (old.Legend == nil) ||
		(b.base == nil) != (old.base == nil) || (b.Field == nil) != (old.Field == nil) || !samePicture(b.Image, old.Image) || !samePicture(b.shape, old.shape) {
		return false
	}
	if b.Field != nil && !reflect.DeepEqual(b.Field, old.Field) {
		return false
	}
	if b.Node != nil && g.e.page.Scroll[b.Node] != g.was.page.Scroll[old.Node] {
		return false
	}
	// Text has the style of the box that it is in.
	shared := b.Parent != nil && b.Style == b.Parent.Style
	if shared != (old.Parent != nil && old.Style == old.Parent.Style) {
		return false
	}
	return shared || b.Style.Alike(old.Style, g.known)
}

func samePicture(a, b image.Image) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return reflect.TypeOf(a) == reflect.TypeOf(b) && reflect.TypeOf(a).Comparable() && a == b
}

// adopt gives the boxes of an old subtree the nodes and the order of the new
// ones that they stand in for, and the new engine what was found for them.
func (g *graft) adopt(b, old *Box) {
	if g.kept == nil {
		g.kept = map[*Box]bool{}
	}
	var move func(b, old *Box)
	list := func(now, before []*Box) {
		for i := range now {
			move(now[i], before[i])
		}
	}
	move = func(b, old *Box) {
		if b == nil {
			return
		}
		g.kept[old] = true
		// The new style is like the old one, but names the nodes of this page.
		old.Node, old.seq, old.Style, old.own = b.Node, b.seq, b.Style, b.own
		if v, ok := g.was.sizes[old]; ok {
			g.e.sizes[old] = v
		}
		if v, ok := g.was.known[old]; ok {
			g.e.known[old] = v
		}
		if v, ok := g.was.contained[old]; ok {
			g.e.contained[old] = v
		}
		list(b.Children, old.Children)
		for i, k := range b.Children {
			move(k.Held, old.Children[i].Held)
		}
		move(b.Marker, old.Marker)
		move(b.Legend, old.Legend)
		list(b.Outs, old.Outs)
		list(b.Foreign, old.Foreign)
	}
	move(b, old)
}
