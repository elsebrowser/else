package main

import (
	"math"
	"reflect"
	"slices"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"

	"golang.org/x/net/html"
)

// clock follows the page that is shown while it moves.
type clock struct {
	page     *layout.Prepared
	start    float64 // of the page, in the reader's time
	moved    bool    // links or text are not where the last layout reply had them
	outgrown bool    // the page needs a new layout, as its size or layers differ
}

// A cached document starts a new visit with no :hover or :active state.
// Restyle only the affected nodes, even if the last frame was waiting
// for a size change. Never reuse pixels from a different pointer state.
func (e *engine) resetPointer() error {
	p := e.prepared
	if e.list == nil || !p.Points() {
		return nil
	}
	changes := p.Point(e.list, layout.Pointer{Away: true})
	// A transition may still be fading out after the pointer left.
	p.Motion.VisitTransitions(func(node *html.Node, _ string) {
		changes = append(changes, style.Restyle{Node: node})
	})
	if len(changes) == 0 {
		return nil
	}
	still := p.Motion.Still
	p.Motion.Still = true
	list, err := p.Advance(p.Motion.Now, changes, e.list.Bounds.Dx(), e.fixedHeight, e.list.Zoom)
	p.Motion.Still = still
	if err != nil {
		return err
	}
	if list != nil {
		e.list, e.nodes, e.clock = list, nil, clock{}
		e.layoutID++
		e.painter.Close()
	}
	return nil
}

// moveOn answers a request for the page at a later time, or with the pointer
// elsewhere.
func (e *engine) moveOn(r request) (event, error) {
	if e.list == nil || e.prepared == nil || r.LayoutID != e.layoutID || r.Generation != e.generation {
		return event{}, errStaleLayout
	}
	reply := event{Type: "frame", LayoutID: e.layoutID, Motion: &ipc.Motion{Relayout: e.clock.outgrown}}
	reply.Motion.CookieOutcome = e.cookieOutcome()
	p := e.prepared
	if p.Motion == nil || e.clock.outgrown {
		return reply, nil
	}
	if e.clock.page != p {
		e.clock = clock{page: p, start: r.Time - p.Motion.Now}
	}
	p.Motion.Still = r.ReducedMotion
	at := layout.Pointer{Away: true}
	if on := r.Pointer; on != nil {
		at = layout.Pointer{Page: on.Page, Fixed: on.Fixed, Pressed: on.Pressed}
	}
	old := e.list
	var edited []style.Restyle
	if e.live != nil {
		reply.Motion.Prevented, reply.Motion.Told, edited = e.tell(r, at)
		p = e.prepared
		reply.Motion.CookieOutcome = e.cookieOutcome()
	} else if d := p.Controls; d != nil && d.HasCheckbox && p.Page.URL != nil && p.Page.URL.Scheme != "else" {
		changed := false
		for _, use := range r.Uses {
			if use.Clicked && d.ClickControl(use.ID) {
				changed = true
			}
		}
		if r.Pointer != nil && r.Pointer.Clicked && d.ClickCheckbox(layout.Over(old, at)) {
			changed = true
		}
		if changed {
			// :checked can affect siblings and ancestors. Refresh native
			// form data even if the page looks exactly the same.
			p.Point(old, at)
			p.Styles = nil
			e.clock.outgrown, reply.Motion.Relayout = true, true
			reply.Motion.Pointer = p.Points()
			return reply, nil
		}
	}
	if s := e.live; s != nil {
		reply.Motion.Scripted = true
		reply.Motion.Scroll, s.scroll = s.scroll, nil
		reply.Motion.OpenTab, s.openTab = s.openTab, ""
	}
	now := e.list
	list, err := p.Advance(r.Time-e.clock.start, append(edited, p.Point(now, at)...), now.Bounds.Dx(), e.fixedHeight, now.Zoom)
	if err != nil {
		return event{}, err
	}
	wake := p.Motion.Wake() + e.clock.start
	if e.live != nil && e.live.wake > 0 {
		wake = min(wake, e.live.wake)
	}
	if next := e.consent.next; next > r.Time && r.CookieOptOut && e.live != nil && e.consent.outcome != "rejected" {
		wake = min(wake, next)
	}
	if !math.IsInf(wake, 0) {
		reply.Motion.Wake = &wake
		reply.Motion.TransitionsOnly = e.live == nil && p.Points() && p.Motion.TransitionsOnly()
	}
	reply.Motion.Pointer = p.Points()
	if list != nil {
		list = layout.AtScroll(list, now.ScrollTop)
	} else if now != old {
		list = now
	} else {
		// Scripts can put a menu back as it was, which the reader's isn't.
		reply.Motion.Relayout = e.live != nil && slices.ContainsFunc(r.Uses, func(u ipc.Use) bool { return u.Selected != nil })
		return reply, nil
	}
	if !alike(old, list) {
		reply.Motion.Relayout = true
		if now == old {
			e.clock.outgrown = true
			return reply, nil
		}
		// The scripts' page has been laid out already.
		e.list, e.nodes, e.clock.moved = list, nil, false
		e.layoutID++
		reply.LayoutID = e.layoutID
		return reply, nil
	}
	reply.Motion.Changed = raster.Changed(old, list)
	reply.Motion.Moved = moved(old, list)
	if list.Fixed != nil {
		reply.Motion.Fixed = raster.Changed(old.Fixed, list.Fixed)
		reply.Motion.Moved = reply.Motion.Moved || moved(old.Fixed, list.Fixed)
	}
	e.list = list
	// Links and controls can lead elsewhere from the same place.
	reply.Motion.Moved = reply.Motion.Moved || now != old
	if m := reply.Motion; !m.Moved && len(m.Changed)+len(m.Fixed) == 0 {
		return reply, nil // It is the same picture.
	}
	e.clock.moved = e.clock.moved || reply.Motion.Moved
	e.nodes = nil
	e.layoutID++
	reply.LayoutID = e.layoutID
	return reply, nil
}

// alike is whether the tiles of one list can be painted over with another's.
func alike(old, now *paint.List) bool {
	if old.Bounds != now.Bounds || old.Commands[0].Colour != now.Commands[0].Colour || old.ScrollDependent != now.ScrollDependent ||
		!reflect.DeepEqual(old.StickyOnly, now.StickyOnly) || (old.Backdrop == nil) != (now.Backdrop == nil) || (old.Fixed == nil) != (now.Fixed == nil) {
		return false
	}
	if old.Backdrop != nil && len(raster.Changed(old.Backdrop, now.Backdrop)) > 0 {
		return false
	}
	a, b := old.Fixed, now.Fixed
	return a == nil || a.Bounds == b.Bounds && reflect.DeepEqual(a.Sticky, b.Sticky) && slices.Equal(a.Bands, b.Bands)
}

// moved is whether anything that the reader's side places over the pixels is
// somewhere else.
func moved(old, now *paint.List) bool {
	// Compare the two streams in place, skipping decoration commands.
	next := func(commands []paint.Command) []paint.Command {
		for len(commands) > 0 && commands[0].Text == "" && commands[0].Scroller == nil {
			commands = commands[1:]
		}
		return commands
	}
	differ := func(a, b []paint.Command) bool {
		a, b = next(a), next(b)
		for len(a) > 0 && len(b) > 0 {
			if a[0].Bounds != b[0].Bounds || a[0].Text != b[0].Text {
				return true
			}
			a, b = next(a[1:]), next(b[1:])
		}
		return len(a) != len(b)
	}
	if edits, ok := now.Edits(old); ok {
		return slices.ContainsFunc(edits, func(e paint.Edit) bool {
			return differ(old.Commands[e.From:e.To], now.Commands[e.Start:e.End])
		})
	}
	return differ(old.Commands, now.Commands) || !slices.Equal(old.Cursors, now.Cursors) ||
		!slices.EqualFunc(old.Links, now.Links, func(a, b paint.Link) bool {
			return a.Node == b.Node && a.Bounds == b.Bounds && a.Inert == b.Inert
		}) ||
		!slices.EqualFunc(old.Boxes, now.Boxes, func(a, b paint.ElementBox) bool { return a.Node == b.Node && a.Bounds == b.Bounds })
}
