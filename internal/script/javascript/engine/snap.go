package engine

import (
	"bytes"
	"fmt"
	"image"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// rest is what a box that scrolls is snapped to, across and down.
type rest struct {
	to      [2]*html.Node
	aligned [2][]*html.Node // what it could have been
	focus   *html.Node      // what had the focus then
}

// scrollRange is how far a box can scroll each way.
func (d *dom) scrollRange(n *html.Node, g layout.Geometry) (least, most image.Point) {
	most = g.Scroll.Sub(g.Inside)
	most.X, most.Y = max(0, most.X), max(0, most.Y)
	c := d.styles[n]
	c.PrincipalFlow(n, d.styles)
	left, up := c.ScrollsBack()
	if left {
		least.X, most.X = -most.X, 0
	}
	if up {
		least.Y, most.Y = -most.Y, 0
	}
	return least, most
}

// snap says where a box comes to rest once it is scrolled from one place to
// another, or nothing for one that doesn't snap. The points are four numbers,
// and the target is that of the page's address. How is directed for a
// scroll by an amount, and page for one by a page.
func (d *dom) snap(n *html.Node, how, points string, target *html.Node) (any, error) {
	if d.root(n) != d.nodes[1] {
		return nil, nil
	}
	if err := d.layout(n); err != nil {
		return nil, err
	}
	shown := d.shown(n)
	g := d.boxes[shown]
	if g.Snap == nil || len(g.Snap.Areas) == 0 {
		delete(d.rests, n)
		return nil, nil
	}
	var from, to image.Point
	fmt.Sscan(points, &from.X, &from.Y, &to.X, &to.Y)
	least, most := d.scrollRange(shown, g)
	at := g.Snap.Snap(from, to, least, most, how == "directed")
	if how == "page" {
		at = g.Snap.Page(from, to, least, most)
	}
	d.settle(n, g.Snap, rest{}, at, least, most, target)
	targets := d.rests[n].to
	return []any{at.X, at.Y, d.id(targets[0]), d.id(targets[1])}, nil
}

// settle remembers what a box is snapped to, to follow it when it moves. It
// stays with what it was snapped to while that is still aligned.
func (d *dom) settle(n *html.Node, port *paint.SnapPort, was rest, at, least, most image.Point, target *html.Node) {
	now := rest{to: was.to, focus: d.focus}
	for axis := range now.aligned {
		for _, a := range port.Aligned(axis, at, least, most) {
			now.aligned[axis] = append(now.aligned[axis], d.original(a.Node))
		}
	}
	for axis, held := range now.aligned {
		if now.to[axis] == nil || !slices.Contains(held, now.to[axis]) {
			now.to[axis] = d.prefer(held, now.aligned[1-axis], target)
		}
	}
	if d.rests == nil {
		d.rests = map[*html.Node]rest{}
	}
	d.rests[n] = now
}

// resnap finds the boxes that no longer rest at a snap position, as the page
// has changed, with where they now do: a handle and two numbers for each.
func (d *dom) resnap(target, page *html.Node) (any, error) {
	if len(d.rests) == 0 && !d.asksSnap() {
		return nil, nil
	}
	// A read of the page offset need not settle nested scrollers. Leave
	// that work pending until a measurement or the next frame.
	if page != nil && d.boxes == nil {
		if _, held := d.rests[page]; !held {
			styles, err := d.holdingStyles(page)
			if err != nil {
				return nil, err
			}
			if snap := styles[d.shown(page)].Snap; snap == nil || snap.Axis == "" {
				return false, nil
			}
		}
	}
	if err := d.layout(d.nodes[1]); err != nil {
		return nil, err
	}
	var moved []any
	for shown, g := range d.boxes {
		n := d.original(shown)
		if g.Snap == nil || len(g.Snap.Areas) == 0 {
			if old, ok := d.rests[n]; ok && (old.to[0] != nil || old.to[1] != nil) {
				moved = append(moved, d.id(n), 0, 0, false, 0, 0, false)
			}
			delete(d.rests, n)
			continue
		}
		least, most := d.scrollRange(shown, g)
		held, zoom := d.rests[n], d.styles.ScrollZoom(shown)
		was, _ := state.Scrolled(n, zoom)
		if d.focus != nil && d.focus != held.focus {
			// What has the focus now is followed ahead of the rest.
			for axis, aligned := range held.aligned {
				held.to[axis] = d.prefer(aligned, held.aligned[1-axis], target)
			}
		}
		at, followed := d.follow(g.Snap, held, was, least, most, target, d.styles[shown].Sideways)
		d.settle(n, g.Snap, held, at, least, most, target)
		to := d.rests[n].to
		if at != was || to != held.to {
			moved = append(moved, d.id(n), float64(at.X)/zoom, float64(at.Y)/zoom, followed, d.id(to[0]), d.id(to[1]), at != was)
		}
	}
	return moved, nil
}

// follow is where a box rests once what it was snapped to may have moved, and
// whether it goes there to stay with that.
func (d *dom) follow(port *paint.SnapPort, held rest, was, least, most image.Point, target *html.Node, sideways bool) (at image.Point, followed bool) {
	var areas [2]*paint.SnapArea
	at = was
	for i := range port.Areas {
		a := &port.Areas[i]
		n := d.original(a.Node)
		for axis := range areas {
			if areas[axis] == nil && port.Axes[axis] && a.Align[axis] != paint.SnapNone && n == held.to[axis] {
				if areas[axis] = a; !port.Covered(a, axis, was) || port.At(a, axis, least, most) == 0 {
					at = port.To(at, a, axis, least, most)
				}
			}
		}
	}
	// What it was snapped to on each axis has to be seen on the other.
	x, y := areas[0], areas[1]
	if x != nil && y != nil && x != y && (!port.Seen(y, 0, at.X) || !port.Seen(x, 1, at.Y)) {
		// Of two that are never seen together it stays with the one that has
		// the focus, or the target of the address, or that along the block axis.
		wins := 1
		if sideways {
			wins = 0
		}
		for _, n := range []*html.Node{target, d.focus} {
			for axis, a := range areas {
				if n != nil && encloses(d.original(a.Node), n) && !encloses(d.original(areas[1-axis].Node), n) {
					wins = axis
				}
			}
		}
		a, other := areas[wins], 1-wins
		areas[other] = nil
		if at = port.To(was, a, wins, least, most); port.Axes[other] && a.Align[other] != paint.SnapNone {
			areas[other], at = a, port.To(at, a, other, least, most)
		}
		x, y = areas[0], areas[1]
	}
	if y != nil && !port.Seen(y, 0, at.X) {
		areas[1], at.Y = nil, was.Y
	}
	if x != nil && !port.Seen(x, 1, at.Y) {
		areas[0], at.X = nil, was.X
	}
	free := port.Snap(at, at, least, most, false)
	if areas[0] == nil {
		at.X = free.X
	}
	if areas[1] == nil {
		at.Y = free.Y
	}
	followed = (at.X == was.X || areas[0] != nil) && (at.Y == was.Y || areas[1] != nil)
	return at, followed
}

// prefer chooses which of the areas that a box is aligned with it is snapped
// to: one with the focus, then the target of the page's address, then one
// inside the others, then one that is aligned on both axes, then the first.
func (d *dom) prefer(held, others []*html.Node, target *html.Node) (best *html.Node) {
	most := -1
	for _, n := range held {
		score := 0
		if d.focus != nil && encloses(n, d.focus) {
			score += 8
		}
		if target != nil && encloses(n, target) {
			score += 4
		}
		if slices.ContainsFunc(held, func(o *html.Node) bool { return o != n && encloses(o, n) }) {
			score += 2
		}
		if slices.Contains(others, n) {
			score++
		}
		inside := best != nil && encloses(best, n) && score >= most
		if score > most || inside {
			best, most = n, score
		}
	}
	return best
}

// encloses is whether a node is another, or inside it.
func encloses(outer, n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == outer {
			return true
		}
	}
	return false
}

// asksSnap is whether anything in the page may snap.
func (d *dom) asksSnap() bool {
	if d.styles != nil && len(d.restyled) == 0 {
		return snapsAny(d.styles)
	}
	const name = "scroll-snap-type"
	sheets, err := d.sheets()
	if err != nil {
		return false
	}
	for _, sheet := range sheets {
		if sheet != nil && sheet.Document != nil && bytes.Contains(sheet.Body, []byte(name)) {
			return true
		}
	}
	for n := range d.view().Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if text, _ := state.Attr(n, "style"); strings.Contains(text, name) {
			return true
		}
		if n.DataAtom == atom.Style && n.FirstChild != nil && strings.Contains(n.FirstChild.Data, name) {
			return true
		}
	}
	return false
}

func snapsAny(styles style.Map) bool {
	for _, c := range styles {
		if c.Snap != nil && c.Snap.Axis != "" {
			return true
		}
	}
	return false
}
