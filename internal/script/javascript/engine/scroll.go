package engine

import (
	"image"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// scrollBoxes moves what is in a box that a script has just scrolled, and
// reports whether that is all that layout would have done. The other node has
// how far the box was scrolled before.
func (d *dom) scrollBoxes(n, before *html.Node) bool {
	shown := d.shown(n)
	if d.boxes == nil || d.hits != nil || shown == nil {
		return false
	}
	for n := range d.styles {
		// These are placed by how far things are scrolled.
		if d.styles[n].Position == "sticky" || d.styles[n].Anchor != nil || d.styles[n].Skippable {
			return false
		}
	}
	if shown.Parent != nil && shown.Parent.Type == html.DocumentNode {
		return true // boxes are measured from the start of the page
	}
	g, boxed := d.boxes[shown]
	if !boxed {
		return true
	}
	c := d.styles[shown]
	if shown.DataAtom == atom.Body || shown.DataAtom == atom.Fieldset || c.Table || formstate.TextField(shown) || c.Ellipsis != "" || len(g.Rects) != 1 {
		return false
	}
	for up := shown; up != nil; up = up.Parent {
		// A transform turns the way that things move, and an area to snap to
		// is where it is in the box around this one.
		if d.styles[up].Transform != nil || up != shown && d.boxes[up].Snap != nil {
			return false
		}
	}
	least, most := d.scrollRange(shown, g)
	across, down := c.Moves()
	if !across {
		least.X, most.X = 0, 0
	}
	if !down {
		least.Y, most.Y = 0, 0
	}
	zoom, area := d.styles.ScrollZoom(shown), image.Rectangle{Min: least, Max: most.Add(image.Pt(1, 1))}
	from, _ := state.Scrolled(before, zoom)
	to, _ := state.Scrolled(n, zoom)
	if !from.In(area) || !to.In(area) {
		return false // layout stops it where its contents end
	}
	by := from.Sub(to)
	for k, g := range d.boxes {
		if k != shown && d.scrollsIn(k, shown) {
			g.Move(by)
			d.boxes[k] = g
		}
	}
	return true
}

// scrollsIn is whether a node moves as a box around it scrolls, which one that
// is placed in something further out does not.
func (d *dom) scrollsIn(n, scroller *html.Node) bool {
	for n != scroller {
		position := d.styles[n].Position
		if d.styles[n].Overlay && (position == "fixed" || position == "absolute") {
			return false // in the top layer
		}
		n = n.Parent
		switch position {
		case "fixed":
			n = d.placedIn(n, scroller, func(c *style.Computed) bool { return c.Holds() })
		case "absolute":
			n = d.placedIn(n, scroller, func(c *style.Computed) bool { return c.Places() })
		}
		if n == nil {
			return false
		}
	}
	return true
}

// placedIn is the closest box from n out that holds a positioned one, or nil
// when that is outside the box that scrolls.
func (d *dom) placedIn(n, scroller *html.Node, holds func(*style.Computed) bool) *html.Node {
	for ; n != nil; n = n.Parent {
		if c := d.styles[n]; !c.Contents && holds(&c) {
			return n
		}
		if n == scroller {
			return nil
		}
	}
	return nil
}
