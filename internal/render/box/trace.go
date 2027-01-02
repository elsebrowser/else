package box

import (
	"cmp"
	"reflect"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	domframe "github.com/elsebrowser/else/internal/dom/frame"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// trace is which commands of a list each box painted, so that one that changes
// colour can be painted again without the rest of the page.
type trace struct {
	spans    []stretch // in the order that they were painted
	isolated map[*html.Node]bool
	first    *paint.Command // the list's own, while nothing has replaced them
	count    int
}

// stretch is what a box painted itself, or what is on its lines. Last is how many
// stretches there were once it was painted, which counts any that are inside it.
type stretch struct {
	box      *Box
	from, to int32
	last     int32
	content  bool
	front    bool // not in the list of the page itself
}

// traced paints a part of a box, and notes the commands for it.
func (p *painter) traced(k piece, content bool, draw func(piece)) {
	if p.trace == nil {
		draw(k)
		return
	}
	at := len(p.trace.spans)
	p.trace.spans = append(p.trace.spans, stretch{box: k.f.Box, content: content, from: int32(len(p.list.Commands)), front: p.list != p.doc})
	draw(k)
	if p.trace != nil {
		s := &p.trace.spans[at]
		s.to, s.last = int32(len(p.list.Commands)), int32(len(p.trace.spans))
	}
}

// target is a box to paint again, with the spans that it has.
type target struct {
	own, content int  // or -1
	repaint      bool // its own part, and not only what is on its lines
}

// Retouch paints the boxes that Repaint returned again, and nothing else. It
// returns the last list with what they painted in it replaced. It returns nil if
// anything else could look different, and the page has to be painted in full.
func (r *Result) Retouch(old styles.Map, touched []*Box, last *paint.List, backgrounds decoration.Images) *paint.List {
	t := r.trace
	if t == nil || last == nil || last.Backdrop != nil || len(last.Commands) != t.count || &last.Commands[0] != t.first {
		return nil
	}
	for n, was := range old {
		now := r.page.Styles[n]
		if reflect.DeepEqual(&was, &now) {
			continue
		}
		// The canvas has the background of the root or body.
		if n.DataAtom == atom.Html || n.DataAtom == atom.Body || now.Contents || !was.Recolours(&now) {
			return nil
		}
	}
	targets := r.targets(touched)
	if targets == nil {
		return nil
	}
	only := map[*Box]bool{}
	for b := range targets {
		for ; b != nil && !only[b]; b = b.Parent {
			only[b] = true
		}
	}
	pieces, able := map[*Box]piece{}, true
	r.layersOf(only).pieces(func(k piece) {
		if b := k.f.Box; targets[b] != nil {
			_, twice := pieces[b]
			pieces[b] = k
			able = able && !twice && k.plain()
		}
	})
	if !able || len(pieces) != len(targets) {
		return nil
	}
	// Scratch takes what is painted. Its links and hits are those of the page
	// already, as colours don't move them.
	scratch := &paint.List{Dark: last.Dark, Zoom: last.Zoom, Bounds: last.Bounds}
	p := r.painter(scratch, backgrounds)
	p.isolated = t.isolated
	defer func() {
		clear(r.links)
		clear(r.groups)
	}()
	type part struct {
		span int
		made []paint.Command
	}
	var parts []part
	again := func(at int, k piece, draw func(piece)) bool {
		if at < 0 {
			return true
		}
		scratch.Commands = nil
		draw(k)
		made := scratch.Commands
		parts = append(parts, part{at, made})
		// The commands of a group have to share it with others.
		grouped := func(c paint.Command) bool { return c.Group != nil || c.Backdrop != nil }
		s := t.spans[at]
		return !slices.ContainsFunc(made, grouped) && !slices.ContainsFunc(last.Commands[s.from:s.to], grouped)
	}
	for b, to := range targets {
		if to.repaint && !again(to.own, pieces[b], p.box) || !again(to.content, pieces[b], p.content) {
			return nil
		}
	}
	if len(p.outlines)+len(p.collapsed)+len(p.front.Commands) > 0 || p.letters != nil {
		return nil
	}
	slices.SortFunc(parts, func(a, b part) int { return cmp.Compare(a.span, b.span) })
	grown := 0
	for _, e := range parts {
		grown += len(e.made) - int(t.spans[e.span].to-t.spans[e.span].from)
	}
	commands := make([]paint.Command, 0, len(last.Commands)+grown)
	edits := make([]paint.Edit, 0, len(parts))
	done := 0
	for _, e := range parts {
		from, to := int(t.spans[e.span].from), int(t.spans[e.span].to)
		commands = append(commands, last.Commands[done:from]...)
		start := len(commands)
		commands = append(commands, e.made...)
		edits = append(edits, paint.Edit{From: from, To: to, Start: start, End: len(commands)})
		done = to
	}
	commands = append(commands, last.Commands[done:]...)
	// Move the spans after each part along, and the ends of those around it.
	moved := make([]int32, len(t.spans)+1)
	for i, e := range parts {
		moved[e.span+1] = int32(len(e.made) - (edits[i].To - edits[i].From))
	}
	for i := range t.spans {
		moved[i+1] += moved[i]
	}
	for i := range t.spans {
		if s := &t.spans[i]; !s.front {
			s.from += moved[i]
			s.to += moved[s.last]
		}
	}
	t.first, t.count = &commands[0], len(commands)
	return last.Edited(commands, edits)
}

// targets are the boxes with spans that hold some boxes, or nil if one of them
// can't be painted apart from what is around it.
func (r *Result) targets(touched []*Box) map[*Box]*target {
	// Most boxes are not near one that changed. Only look for those.
	near := map[*Box]*target{}
	for _, b := range touched {
		if c := b.Style; b.Part != "" || b.grid != nil || c.Scrolls() || b.resizes() {
			return nil
		}
		for ; b != nil && near[b] == nil; b = b.Parent {
			near[b] = &target{own: -1, content: -1}
		}
	}
	twice := map[*Box]bool{}
	for i := range r.trace.spans {
		s := &r.trace.spans[i]
		to := near[s.box]
		if to == nil {
			continue
		}
		at := &to.own
		if s.content {
			at = &to.content
		}
		// A box on a line has stretches inside the one of that line.
		if *at >= 0 || s.front || int(s.last) != i+1 {
			twice[s.box] = true
		}
		*at = i
	}
	out := map[*Box]*target{}
	for _, b := range touched {
		a := b
		for a != nil && near[a].own < 0 {
			a = a.Parent
		}
		if a == nil || twice[a] || near[a].content < 0 {
			return nil
		}
		near[a].repaint = near[a].repaint || a == b
		out[a] = near[a]
	}
	return out
}

// plain reports whether painting a piece gives all that there is of its box, in
// one place, and nothing that only fits in with what is around it.
func (k piece) plain() bool {
	at, f := k.own, k.f
	if at.m != nil || at.turned || at.part != nil || at.scene != nil || at.depth != nil || k.lifted || k.gripped || k.skip || k.scroll != nil {
		return false
	}
	n := f.Box.Node
	return n == nil || !domframe.IsFrame(n)
}

// pieces visits every piece in a layer.
func (l *layer) pieces(visit func(piece)) {
	if l.inline != nil || l.grip != nil {
		return // Its piece is in the layer around it.
	}
	units := slices.Concat(l.floats, l.stacked)
	for _, k := range l.flow {
		visit(k)
		if k.marker != nil {
			units = append(units, k.marker)
		}
		units = append(units, k.items...)
		for _, unit := range k.atoms {
			units = append(units, unit)
		}
	}
	for _, unit := range units {
		unit.pieces(visit)
	}
}
