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
	stages   []int32   // of each, the one around it
	stage    int32
	end      extents // of the page's list, before the window's own scrollbars
	isolated map[*html.Node]bool
	first    *paint.Command // the list's own, while nothing has replaced them
	count    int
}

// stretch is what a box painted itself, or what is on its lines. Last is how many
// stretches there were once it was painted, which counts any that are inside it.
type stretch struct {
	box      *Box
	from, to extents
	last     int32
	stage    int32
	phase    phase
	front    bool // not in the list of the page itself
}

// phase is which part of a box a stretch is.
type phase uint8

const (
	ownPart  phase = iota // its decoration
	linePart              // what is on its lines
	liftPart              // those of its inline boxes that are painted apart
	barPart               // where it scrolls
)

// A layer is painted in stages, such as the boxes in its flow and then the
// floats. Whatever is painted during one is in it, and in those around it.
func (p *painter) stage() func() {
	if p.trace == nil {
		return func() {}
	}
	was := p.trace.stage
	p.trace.stage = p.trace.within(was)
	return func() {
		if p.trace != nil {
			p.trace.stage = was
		}
	}
}

func (p *painter) nextStage() {
	if t := p.trace; t != nil {
		t.stage = t.within(t.stages[t.stage])
	}
}

// within makes a stage inside another.
func (t *trace) within(stage int32) int32 {
	t.stages = append(t.stages, stage)
	return int32(len(t.stages) - 1)
}

// inside reports whether a stage is another or is in it.
func (t *trace) inside(stage, other int32) bool {
	for stage > other {
		stage = t.stages[stage]
	}
	return stage == other
}

// extents are how many commands, hits, links, cursors and boxes a list has.
type extents [5]int32

func extentsOf(l *paint.List) extents {
	return extents{int32(len(l.Commands)), int32(len(l.Hits)), int32(len(l.Links)), int32(len(l.Cursors)), int32(len(l.Boxes))}
}

// traced paints a part of a box, and notes the commands for it. In an edit, what
// only moved is copied.
func (p *painter) traced(k piece, part phase, draw func(piece)) {
	t := p.trace
	if t == nil {
		draw(k)
		return
	}
	if p.edit != nil && p.edit.copy(p, k.f.Box, part) {
		return
	}
	at, from := len(t.spans), extentsOf(p.list)
	t.spans = append(t.spans, stretch{box: k.f.Box, phase: part, stage: t.stage, from: from, front: p.list != p.doc})
	draw(k)
	if p.trace != nil {
		s := &t.spans[at]
		s.to, s.last = extentsOf(p.list), int32(len(t.spans))
	}
}

// of reports whether a list is the one that was traced, with its commands as
// they were.
func (t *trace) of(l *paint.List) bool {
	return t != nil && l != nil && l.Backdrop == nil && len(l.Commands) == t.count && &l.Commands[0] == t.first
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
	if !t.of(last) {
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
	r.layersOf(func(b, _ *Box) bool { return only[b] }).pieces(func(k piece) {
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
		s := t.spans[at]
		return !slices.ContainsFunc(made, grouped) && !slices.ContainsFunc(last.Commands[s.from[0]:s.to[0]], grouped)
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
		grown += len(e.made) - int(t.spans[e.span].to[0]-t.spans[e.span].from[0])
	}
	commands := make([]paint.Command, 0, len(last.Commands)+grown)
	edits := make([]paint.Edit, 0, len(parts))
	done := 0
	for _, e := range parts {
		from, to := int(t.spans[e.span].from[0]), int(t.spans[e.span].to[0])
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
			s.from[0] += moved[i]
			s.to[0] += moved[s.last]
		}
	}
	t.end[0] += int32(grown)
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
		switch s.phase {
		case ownPart:
		case linePart:
			at = &to.content
		default:
			twice[s.box] = true
			continue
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

// grouped reports whether a command has to share its group with others, or is
// made from what is behind it.
func grouped(c paint.Command) bool { return c.Group != nil || c.Backdrop != nil }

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
