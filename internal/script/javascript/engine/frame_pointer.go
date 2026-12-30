package engine

import (
	"context"
	"fmt"
	"image"
	"math"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

// framePointer is what a foreign frame was last told of the pointer.
type framePointer struct {
	x, y          int
	over, pressed bool
}

// aimPointer works out which of a page and its foreign frames each hear what
// the pointer did. A press belongs to where it began until it is let go. It
// returns the event as the page has it, and the frame under the pointer, if any.
func (s *Session) aimPointer(event protocol.Event, target *html.Node) (protocol.Event, *frameLink, error) {
	var over *frameLink
	if l := s.dom.challenges[target]; target != nil && l != nil && l.current() {
		over = l
	}
	if (event.Pressed || event.Clicked) && !s.pressed {
		s.holder = over
	}
	holder := s.holder
	if s.pressed = event.Pressed; !event.Pressed {
		s.holder = nil
	}
	for _, l := range s.dom.challenges {
		if !l.current() || l != over && l != holder && !l.last.over {
			continue
		}
		at, size, ok, err := l.point(event.X, event.Y)
		if err != nil {
			return event, nil, err
		}
		if !ok {
			continue
		}
		now := framePointer{x: at.X, y: at.Y, over: l == over, pressed: l == holder && event.Pressed}
		clicked := l == holder && event.Clicked
		if now == l.last && !clicked {
			continue
		}
		l.last = now
		l.size = size
		l.pointer = &protocol.Event{X: at.X, Y: at.Y, Pressed: now.pressed, Clicked: clicked}
	}
	if holder != nil {
		event.Pressed, event.Clicked = false, false
	}
	return event, over, nil
}

// point is where a point in the view of the page is in that of the frame, with
// the size of the frame's view. The frame can be zoomed or scaled.
func (l *frameLink) point(x, y int) (at, size image.Point, ok bool, err error) {
	d := l.parent.dom
	boxes, err := d.sizes(l.node, false)
	if err != nil {
		return at, size, false, err
	}
	shown := d.shown(l.node)
	g, ok := boxes[shown]
	if !ok || g.Size.X <= 0 || g.Size.Y <= 0 || g.Bounds.Empty() {
		return at, size, false, nil
	}
	by := d.styles.Magnified(shown)
	left, top := d.scrolledBy(shown)
	edge := g.Client.Min.Sub(g.Bounds.Min).Add(image.Pt(g.Pad[3], g.Pad[0]))
	inner := g.Inside.Sub(image.Pt(g.Pad[1]+g.Pad[3], g.Pad[0]+g.Pad[2]))
	along := func(at int, scroll float64, start, shown, laid, edge int) int {
		from := (float64(at) + 0.5 + scroll - float64(start)) * float64(laid) / float64(shown)
		return int(math.Floor((from - float64(edge)) / by))
	}
	at = image.Pt(along(x, left, g.Bounds.Min.X, g.Bounds.Dx(), g.Size.X, edge.X), along(y, top, g.Bounds.Min.Y, g.Bounds.Dy(), g.Size.Y, edge.Y))
	size = image.Pt(int(math.Round(float64(inner.X)/by)), int(math.Round(float64(inner.Y)/by)))
	return at, size, true, nil
}

// deliverPointer gives the frame's own page what the pointer did in it.
func (l *frameLink) deliverPointer(ctx context.Context) (protocol.Turn, error) {
	event, s := *l.pointer, l.child
	l.pointer = nil
	d := s.dom
	// What is under the pointer depends on the size the frame is shown at.
	if l.size.X > 0 && l.size.Y > 0 && l.size != image.Pt(d.window.Width, d.window.Height) {
		d.window.Width, d.window.Height = l.size.X, l.size.Y
		d.changed()
		if err := s.call(ctx, "event.js", fmt.Sprintf("host.deliverSize(%d, %d)", l.size.X, l.size.Y)); err != nil {
			return protocol.Turn{}, err
		}
	}
	var target *html.Node
	if l.last.over {
		found, err := d.hit(fmt.Sprintf("%d,%d", event.X, event.Y))
		if err != nil {
			return protocol.Turn{}, err
		}
		if ids := found.([]any); len(ids) > 1 {
			if id, ok := ids[1].(int); ok && id > 0 && id < len(d.nodes) {
				target = d.nodes[id]
			}
		}
	}
	event.Top = s.top
	return s.Turn(ctx, event, target)
}

// pointerMarks copies to the snapshot of a frame what the pointer is on, as the
// renderer only marks that in the page itself.
func (d *dom) pointerMarks(from map[*html.Node]*html.Node) {
	for dst, src := range from {
		state.DropParsed(dst)
		for _, key := range []string{state.HoverMark, state.ActiveMark} {
			if _, ok := state.Attr(src, key); ok {
				mark(dst, key, "", true)
			}
		}
	}
}
