package layout

import (
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"
)

// pinMembers holds the pin that each node moves with, if any.
type pinMembers map[*html.Node]*paint.Sticky

func newPinMembers(pins []box.Pin) pinMembers {
	members := make(pinMembers)
	for i := range pins {
		members[pins[i].Node] = &pins[i].Sticky
	}
	return members
}

// find looks up through the parents, as generated content is not among the
// children of its element.
func (m pinMembers) find(n *html.Node) *paint.Sticky {
	if n == nil {
		return nil
	}
	pin, ok := m[n]
	if !ok {
		pin = m.find(n.Parent)
		m[n] = pin
	}
	return pin
}

// arrangePins chooses how the foreground follows the page as it scrolls. Pinned
// boxes start in it at their places on the page.
func arrangePins(list *paint.List, pins []box.Pin, controls *forms.Document, bands bool) {
	fg := list.Fixed
	if fg == nil || len(pins) == 0 {
		return
	}
	members := newPinMembers(pins)
	for i := range fg.Cursors {
		members.find(fg.Cursors[i].Node) // which notes the pin for later
	}
	for i := range fg.Hits {
		members.find(fg.Hits[i].Node)
	}
	any, only := false, true
	see := func(n *html.Node) {
		pinned := members.find(n) != nil
		any, only = any || pinned, only && pinned
	}
	for i := range fg.Commands {
		see(fg.Commands[i].Node)
	}
	for i := range fg.Boxes {
		see(fg.Boxes[i].Node)
	}
	for i := range fg.Links {
		see(fg.Links[i].Node)
	}
	if !any {
		if only {
			list.Fixed = nil
		}
		return
	}
	start, end := 0, list.Bounds.Dy()
	var bars []paint.StickyBand
	for _, pin := range pins {
		start = max(start, pin.Start-pin.Top)
		end = min(end, pin.End-pin.Top)
		bars = append(bars, paint.StickyBand{Start: pin.Start, Top: pin.Top, Height: pin.Height})
	}
	if only && len(pins) == 1 && pins[0].Top+pins[0].Height <= fg.Bounds.Dy() {
		// The native view can translate a single sticky surface without repainting.
		fg.Sticky = &pins[0].Sticky
		moveList(fg, image.Pt(0, -pins[0].Start))
	} else if only && bands && start > 0 && end >= list.Bounds.Dy()-fg.Bounds.Dy() && canSplit(fg, members, bars, controls) {
		// Each strip can slide down independently from its packed position.
		fg.Pins = members
		movePins(fg, 0, start, true)
		fg.Pins = nil
		fg.Bands = bars
	} else {
		list.StickyOnly = &[2]int{start, end}
		list.ScrollDependent = true
		fg.Pins = members
		movePins(fg, 0, 0, true)
	}
}

// Both the normal and pinned boxes must be disjoint and ordered. Then
// max(start,scroll+top) preserves that separation throughout the scroll.
// Keep snapshots for bars that release early, overlap, or paint outside
// their strip, and for interactive controls requiring native child views.
func canSplit(fg *paint.List, members map[*html.Node]*paint.Sticky, bars []paint.StickyBand, controls *forms.Document) bool {
	heights := make(map[int]int, len(bars))
	var start, top int
	for _, b := range bars {
		if b.Top < top || b.Start < start {
			return false
		}
		heights[b.Start] = b.Height
		start, top = b.Start+b.Height, b.Top+b.Height
	}
	fits := func(n *html.Node, r image.Rectangle) bool {
		p := members[n]
		return p != nil && r.Min.Y >= p.Start && r.Max.Y <= p.Start+heights[p.Start]
	}
	for _, c := range fg.Commands {
		if !fits(c.Node, c.Bounds) || c.Scroller != nil || c.Box != nil && len(c.Box.Shadows) > 0 {
			return false
		}
		for _, layer := range c.Layers {
			if layer.Fixed {
				return false
			}
		}
	}
	if controls != nil {
		for _, b := range fg.Boxes {
			if _, ok := controls.Index[b.Node]; ok {
				return false
			}
		}
	}
	for _, link := range fg.Links {
		if !fits(link.Node, link.Bounds) {
			return false
		}
	}
	return true
}

func movePins(fg *paint.List, from, to int, initial bool) {
	delta := func(p *paint.Sticky) image.Point {
		y := func(t int) int { return min(p.End, max(p.Start, t+p.Top)) - t }
		old := p.Start
		if !initial {
			old = y(from)
		}
		return image.Pt(0, y(to)-old)
	}
	for i := range fg.Commands {
		if pin := fg.Pins[fg.Commands[i].Node]; pin != nil {
			moveCommand(&fg.Commands[i], delta(pin))
		}
	}
	for i := range fg.Links {
		link := &fg.Links[i]
		if pin := fg.Pins[link.Node]; pin != nil {
			link.Bounds = link.Bounds.Add(delta(pin))
		}
	}
	for i := range fg.Cursors {
		c := &fg.Cursors[i]
		if pin := fg.Pins[c.Node]; pin != nil {
			c.Bounds = c.Bounds.Add(delta(pin))
		}
	}
	for i := range fg.Hits {
		if pin := fg.Pins[fg.Hits[i].Node]; pin != nil {
			fg.Hits[i].Bounds = fg.Hits[i].Bounds.Add(delta(pin))
		}
	}
	for i := range fg.Boxes {
		if pin := fg.Pins[fg.Boxes[i].Node]; pin != nil {
			moveBox(&fg.Boxes[i], delta(pin))
		}
	}
}

// moveList translates everything in a list.
func moveList(list *paint.List, delta image.Point) {
	for i := range list.Commands {
		moveCommand(&list.Commands[i], delta)
	}
	for i := range list.Links {
		list.Links[i].Bounds = list.Links[i].Bounds.Add(delta)
	}
	for i := range list.Cursors {
		list.Cursors[i].Bounds = list.Cursors[i].Bounds.Add(delta)
	}
	for i := range list.Hits {
		list.Hits[i].Bounds = list.Hits[i].Bounds.Add(delta)
	}
	for i := range list.Boxes {
		moveBox(&list.Boxes[i], delta)
	}
}

func moveCommand(cmd *paint.Command, delta image.Point) {
	cmd.Bounds = cmd.Bounds.Add(delta)
	cmd.Clip = moveClip(cmd.Clip, delta)
	cmd.Rounds = cmd.Rounds.Moved(delta)
	cmd.Dot = cmd.Dot.Add(fixed.P(delta.X, delta.Y))
	cmd.Letters = cmd.Letters.Moved(delta)
}

func moveBox(b *paint.ElementBox, delta image.Point) {
	b.Bounds = b.Bounds.Add(delta)
	b.Clip = moveClip(b.Clip, delta)
}

// Several commands can share one clip, so never change it in place.
func moveClip(clip *image.Rectangle, delta image.Point) *image.Rectangle {
	if clip == nil {
		return nil
	}
	moved := clip.Add(delta)
	return &moved
}

// AtScroll returns a snapshot without mutating the list retained by tile workers.
func AtScroll(list *paint.List, top int) *paint.List {
	if !list.ScrollDependent || list.ScrollTop == top {
		return list
	}
	next := *list
	next.ScrollTop = top
	if list.Fixed != nil && list.Fixed.Pins != nil {
		fg := *list.Fixed
		fg.Commands = slices.Clone(fg.Commands)
		fg.Links = slices.Clone(fg.Links)
		fg.Cursors = slices.Clone(fg.Cursors)
		fg.Hits = slices.Clone(fg.Hits)
		fg.Boxes = slices.Clone(fg.Boxes)
		movePins(&fg, list.ScrollTop, top, false)
		next.Fixed = &fg
	}
	return &next
}
