package box

import (
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/css/colour"
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Edit is how a page differs from the one that was laid out. Its document and
// styles have changed already.
type Edit struct {
	Parents []*html.Node // the elements whose children are others than before
	Added   []*html.Node // what is new in them, without what is in that
	// Restyled has the styles that elements had which look different now.
	Restyled styles.Map
	// What the page is laid out with now, see Page.
	Controls *forms.Document
	Scroll   map[*html.Node]paint.Scroller
	Hidden   func(*html.Node) bool
}

// Fresh lays out the same page again without keeping anything, for tests.
func (r *Result) Fresh() *Result { return Layout(r.page) }

// fate is what becomes of a box in an edit. It is only of use during the turn
// that it is from.
type fate struct {
	turn uint32
	kind fateKind
	by   int  // how far down it moves
	unit *Box // the outermost box that moves as one with it
	path bool // it is painted in more than one place, or holds a box that is
}

type fateKind uint8

const (
	unknown fateKind = iota
	moved            // with all that is in it, and looks the same
	around           // its contents changed, or those of something in it
	fresh            // it wasn't there
	again            // it is as it was, but is painted again
	gone
)

func (r *Result) fate(b *Box) fate {
	if b.fate.turn != r.turn {
		return fate{}
	}
	return b.fate
}

// Edit builds and lays out the boxes of what an edit changed, and keeps the rest.
// It returns the list of the page as it is then, for which what only moved is
// taken from the last list. It returns nil if more than that can differ, and the
// layout can't be used any more in that case.
func (r *Result) Edit(edit Edit, last *paint.List, backgrounds decoration.Images) *paint.List {
	t := r.trace
	if !t.of(last) || r.page.Record || len(last.Snaps) > 0 || len(r.page.Idle) > 0 || r.page.Selection != nil || r.page.Highlights != nil {
		return nil
	}
	r.index()
	if n := len(edit.Restyled); n > maxRestyled && n > len(r.boxes)/4 {
		return nil // it is as quick to lay out the page again
	}
	r.turn++
	r.page.Controls, r.page.Hidden = edit.Controls, edit.Hidden
	scroll := r.page.Scroll
	r.page.Scroll = edit.Scroll
	changed, ok := r.rebuild(edit)
	if !ok {
		return nil
	}
	if edit.Controls != nil {
		for n, id := range edit.Controls.Index {
			for _, b := range r.boxes[n] {
				if b.Field != nil {
					b.Field = &edit.Controls.Controls[id]
				}
			}
		}
	}
	before := r.Root
	r.e.Stats = Stats{}
	r.Root = r.e.layout(r.e.view, space(px(r.Width)))
	r.Stats = r.e.Stats
	if r.pins = nil; r.sticky {
		r.pins = r.findPins()
	}
	if !r.compare(before, r.Root, point{}, scroll) {
		return nil
	}
	list := r.splice(last, changed.around, backgrounds)
	if list == nil {
		return nil
	}
	for _, b := range changed.old {
		if r.fate(b).kind == gone {
			delete(r.e.sizes, b)
			delete(r.e.known, b)
			delete(r.e.contained, b)
		}
	}
	return list
}

type rebuilt struct {
	old    []*Box // what was in the boxes that were built again
	made   []*Box
	seq    map[*html.Node]int // the places of the old ones
	around map[*Box]bool      // the boxes built again, and those that they are in
}

// rebuild builds the boxes again that hold what changed. The blocks in them that
// are as they were stay.
func (r *Result) rebuild(edit Edit) (rebuilt, bool) {
	out := rebuilt{seq: map[*html.Node]int{}}
	edit = r.restyled(edit)
	var roots []*Box
	seen := map[*Box]bool{}
	for _, n := range edit.Parents {
		b, shown, ok := r.holder(n)
		if !ok {
			return out, false
		}
		if shown && !seen[b] {
			seen[b] = true
			roots = append(roots, b)
		}
	}
	// A box that holds another of these stays itself, as does what is between.
	holds := map[*Box]bool{}
	out.around = holds
	for _, b := range roots {
		for a := b; a != nil && !holds[a]; a = a.Parent {
			holds[a] = true
			a.fate = fate{turn: r.turn, kind: around}
		}
	}
	changed := map[*html.Node]bool{}
	for _, n := range edit.Added {
		changed[n] = true
	}
	for _, n := range edit.Parents {
		for ; n != nil; n = n.Parent {
			if boxes := r.boxes[n]; len(boxes) != 1 || !holds[boxes[0]] {
				changed[n] = true // its box can't stay, as it holds what changed
			}
		}
	}
	for _, b := range roots {
		if !r.build(b, holds, changed, &out) {
			return out, false
		}
	}
	for a := range holds {
		if a.Kind != Block || a.Part != "" || a.grid != nil || len(a.Chain) > 0 || a.base != nil || a.resizes() || a.Style.Outline.Style != "" || a.Style.Skipped {
			return out, false
		}
	}
	for _, b := range out.old {
		if r.fate(b).kind != gone || b.Node == nil {
			continue
		}
		if b.seq != 0 {
			out.seq[b.Node] = b.seq
		}
		delete(r.boxes, b.Node)
	}
	r.drawings = slices.DeleteFunc(r.drawings, func(b *Box) bool { return r.fate(b).kind == gone })
	for _, b := range out.made {
		if b.Node == nil || b.Kind == Text {
			continue
		}
		r.boxes[b.Node] = append(r.boxes[b.Node], b)
		if b.Node.DataAtom == atom.Svg {
			r.drawings = append(r.drawings, b)
		}
	}
	return out, r.number(edit, out)
}

// restyled adds what elements with other styles need. Where only the size of a
// block differs, the blocks in it stay. Otherwise it is as if the element was
// taken out and a new one put there.
func (r *Result) restyled(edit Edit) Edit {
	fresh := map[*html.Node]bool{}
	var resized []*html.Node
	for n, was := range edit.Restyled {
		now, ok := r.page.Styles[n]
		if boxes := r.boxes[n]; ok && len(boxes) == 1 && !generated(n) && n.Namespace == "" {
			b := boxes[0]
			if b.Kind == Block && b.Part == "" && b.Format != Table && !b.Replaced && !b.Control && !floated(b) && !b.Out &&
				(now.Display == styles.Block || now.Display == styles.Flex || now.Display == styles.Grid) && was.Resizes(&now) {
				resized = append(resized, n)
				continue
			}
		}
		// What a style generates comes and goes with its element, and a drawing
		// is one picture.
		for n.Parent != nil && (generated(n) || n.Type != html.ElementNode || n.Namespace == "svg" && n.DataAtom != atom.Svg) {
			n = n.Parent
		}
		fresh[n] = true
	}
	for _, b := range r.drawings {
		if !samePicture(r.page.Images[b.Node], b.Image) {
			fresh[b.Node] = true
		}
	}
	// The boxes of what is in a new one are new as well.
	inside := func(n *html.Node) bool {
		for ; n != nil; n = n.Parent {
			if fresh[n] {
				return true
			}
		}
		return false
	}
	parents := slices.DeleteFunc(append(slices.Clip(edit.Parents), resized...), inside)
	added := slices.Clip(edit.Added)
	for n := range fresh {
		if n.Parent != nil && !inside(n.Parent) {
			parents, added = append(parents, n.Parent), append(added, n)
		}
	}
	edit.Parents, edit.Added = parents, added
	return edit
}

// holder returns the box to build again when the children of an element change,
// which is that of the nearest block that isn't itself on a line. Shown is false
// if the element has no box, and nothing to see changes.
func (r *Result) holder(n *html.Node) (b *Box, shown, ok bool) {
	for ; n != nil && n.Type == html.ElementNode && n.DataAtom != atom.Html; n = n.Parent {
		boxes := r.boxes[n]
		c, styled := r.page.Styles[n]
		if len(boxes) == 0 && (!styled || !c.Contents) {
			return nil, false, true
		}
		if len(boxes) != 1 {
			continue
		}
		b := boxes[0]
		if b.Kind != Block || b.Part != "" || b.Replaced || b.Control || b.Field != nil || b.Held != nil || b.Style.RunIn || b.Parent == nil {
			continue
		}
		// What is inside a box on a line depends on the whole of that line.
		out := b
		for a := b; a != nil; a = a.Parent {
			if a.Kind != Block || a.Node == nil && a.Format == Lines {
				out = nil
				for a != nil && a.Node == nil {
					a = a.Parent
				}
				if a == nil {
					return nil, false, false
				}
				n = a.Node
				break
			}
		}
		if out != nil {
			return out, true, true
		}
	}
	return nil, false, false
}

// build gives a box the contents that its element has now.
func (r *Result) build(b *Box, holds map[*Box]bool, changed map[*html.Node]bool, out *rebuilt) bool {
	kept := map[*Box]bool{}
	g := generator{Page: r.page}
	g.reuse = func(n *html.Node) *Box {
		// What a style generates can hold the children of an element.
		if changed[n] || n.Parent != b.Node || generated(n) || len(r.boxes[n]) != 1 {
			return nil
		}
		k := r.boxes[n][0]
		// A float or a positioned box is tied to what is beside it.
		if k.Kind != Block || k.Out || floated(k) || k.Part != "" || k.grid != nil && k.Format != Table || k.Held != nil || len(k.Chain) > 0 || k.base != nil || len(k.carried)+len(k.splitAnchors)+len(k.masked) > 0 || k.faded || k.kept {
			return nil
		}
		kept[k] = true
		return k
	}
	made := g.appendBoxes(nil, b.Node, b.Parent)
	if len(made) != 1 {
		return false
	}
	next := made[0]
	if next.Kind != b.Kind || next.Out != b.Out || next.Part != b.Part || next.Node != b.Node || floated(next) != floated(b) {
		return false
	}
	r.stale(b)
	next.Parent, next.scopeParent, next.seq, next.fate = b.Parent, b.scopeParent, b.seq, b.fate
	next.carried, next.splitAnchors, next.masked, next.faded, next.kept = b.carried, b.splitAnchors, b.masked, b.faded, b.kept
	var drop func(*Box)
	drop = func(k *Box) {
		if !kept[k] {
			k.fate = fate{turn: r.turn, kind: gone}
			out.old = append(out.old, k)
			k.each(drop)
		}
	}
	b.each(drop)
	*b = *next
	r.e.characters(b.Style)
	ok := true
	var set func(k, parent *Box)
	set = func(k, parent *Box) {
		if k == next {
			ok = false // something else refers to the box that this one replaces
			return
		}
		k.Parent = parent
		if k.scopeParent == next {
			k.scopeParent = b
		}
		if kept[k] {
			if !holds[k] {
				k.fate = fate{turn: r.turn, kind: moved}
			}
			return
		}
		k.fate = fate{turn: r.turn, kind: fresh}
		out.made = append(out.made, k)
		if k.Kind != Text {
			r.e.characters(k.Style)
			r.sticky = r.sticky || k.Style.Position == "sticky"
		}
		if k.grid != nil {
			k.columnWidths()
		}
		k.each(func(in *Box) { set(in, k) })
	}
	b.each(func(k *Box) { set(k, b) })
	return ok
}

// maxRestyled is how many elements can look different in an edit of any page.
const maxRestyled = 200

// maxRuns is how many places an edit can put new boxes in.
const maxRuns = 50

// number gives new boxes their places in document order, between those of what
// is before and after them.
func (r *Result) number(edit Edit, out rebuilt) bool {
	type run struct {
		first *html.Node
		boxes []*Box
	}
	var runs []*run
	of := map[*html.Node]*run{}
	for _, n := range edit.Added {
		if prev := n.PrevSibling; prev != nil && of[prev] != nil {
			of[n] = of[prev]
			continue
		}
		of[n] = &run{first: n}
		runs = append(runs, of[n])
	}
	waiting := map[*Box]bool{}
	for _, b := range out.made {
		if b.seq == 0 {
			continue
		}
		if seq, ok := out.seq[b.Node]; ok && b.Node != nil {
			b.seq = seq
			continue
		}
		n := b.Node
		if n == nil {
			return false // an annotation, which is put in order with others
		}
		for n != nil && of[n] == nil {
			n = n.Parent
		}
		if n == nil {
			return false
		}
		of[n].boxes = append(of[n].boxes, b)
		waiting[b] = true
	}
	runs = slices.DeleteFunc(runs, func(run *run) bool { return len(run.boxes) == 0 })
	if len(runs) > maxRuns {
		return false // as each of them looks at the whole page
	}
	for _, run := range runs {
		low := 0
		see := func(n *html.Node) {
			for _, b := range r.boxes[n] {
				b.walk(nil, func(k, _ *Box) {
					if !waiting[k] {
						low = max(low, k.seq)
					}
				})
			}
		}
		for prev := run.first.PrevSibling; prev != nil && low == 0; prev = prev.PrevSibling {
			see(prev)
			for k := range prev.Descendants() {
				see(k)
			}
		}
		first := low == 0
		for up := run.first.Parent; up != nil && low == 0; up = up.Parent {
			for _, b := range r.boxes[up] {
				low = max(low, b.seq)
			}
		}
		const most = 1 << 62
		high := most
		r.e.view.walk(nil, func(k, _ *Box) {
			if !waiting[k] && k.seq > low {
				high = min(high, k.seq)
			}
		})
		// Stay near the end that the next ones are likely to be put at.
		const near = 1 << 10
		count := len(run.boxes)
		step := (high - low) / (count + 1)
		if step == 0 {
			return false
		}
		start := low
		if step > near {
			step = near
			if first && high != most {
				start = high - near*(count+1)
			}
		}
		slices.SortFunc(run.boxes, func(a, b *Box) int { return a.seq - b.seq })
		for i, b := range run.boxes {
			b.seq = start + step*(i+1)
			delete(waiting, b)
		}
	}
	return true
}

// compare finds how far everything that stays in a fragment has moved from where
// it was in the one before. What didn't only move is painted again. It is false
// if the two don't hold the same boxes.
func (r *Result) compare(was, now *Fragment, by point, scroll map[*html.Node]paint.Scroller) bool {
	if was.Box != now.Box || was.part != nil || now.part != nil {
		return false
	}
	if n := now.Box.Node; n != nil {
		a, b := scroll[n], r.page.Scroll[n]
		if a.Offset != b.Offset || a.Placed != b.Placed {
			return false
		}
		// It can't have been pulled back by its contents getting shorter.
		if a.Offset != (image.Point{}) {
			for _, f := range []*Fragment{was, now} {
				if _, most := f.scrolls(); a.Offset.X > most.X || a.Offset.Y > most.Y || a.Offset.X < 0 {
					return false
				}
			}
		}
	}
	if c := now.Box.Style; (c.ClipX || c.ClipY || c.Scrolls()) && (by != point{} || was.Size != now.Size) {
		now.Box.fate.path = true // what it clips may not stay where it is
	}
	type placed struct {
		f  *Fragment
		at point
	}
	var old []placed
	was.each(func(k *Fragment, at point) {
		if r.fate(k.Box).kind != gone {
			old = append(old, placed{k, at})
		}
	})
	i, same := 0, true
	now.each(func(k *Fragment, at point) {
		to := r.fate(k.Box).kind
		if !same || to == fresh {
			return
		}
		if i >= len(old) || old[i].f.Box != k.Box {
			same = false
			return
		}
		o := old[i]
		i++
		d := by.Add(at.Sub(o.at))
		if to == around {
			same = r.compare(o.f, k, d, scroll)
			return
		}
		next := fate{turn: r.turn, kind: moved, by: d.Y.Round(), unit: k.Box}
		// Only whole pixels leave the rounding of everything in it as it was.
		if k.made == nil || k.made != o.f.made || k.Size != o.f.Size || k.Shift != o.f.Shift || d.X != 0 || d.Y != px(d.Y.Round()) {
			next.kind = again
		}
		settle(k, next)
	})
	return same && i == len(old)
}

func settle(f *Fragment, to fate) {
	f.Box.fate = to
	f.each(func(k *Fragment, _ point) { settle(k, to) })
}

// edit is a list that is painted from the last one.
type edit struct {
	r      *Result
	last   *paint.List
	old    *trace
	groups map[source][]*copied
	used   int
	total  int
	failed bool
}

// source is what painted the first of some stretches.
type source struct {
	box  *Box
	part phase
}

// copied is a run of stretches that stay together.
type copied struct{ from, to int }

// splice paints what changed and copies what didn't from the last list.
func (r *Result) splice(last *paint.List, around map[*Box]bool, backgrounds decoration.Images) *paint.List {
	t := r.trace
	defer func() {
		clear(r.links)
		clear(r.groups)
	}()
	e := &edit{r: r, last: last, old: t}
	if !e.group() {
		return nil
	}
	list := &paint.List{Zoom: last.Zoom, Dark: last.Dark, Bounds: image.Rect(0, 0, r.Width, max(1, r.Root.Size.Y.Round()))}
	canvas, _ := colour.System("canvas", list.Dark)
	room := func(n int) int { return n + n/64 + 16 }
	list.Commands = make([]paint.Command, 1, room(len(last.Commands)))
	list.Commands[0] = paint.Command{Bounds: list.Bounds, Colour: canvas}
	list.Hits = make([]paint.Hit, 0, room(len(last.Hits)))
	if len(last.Links) > 0 {
		list.Links = make([]paint.Link, 0, room(len(last.Links)))
	}
	if len(last.Cursors) > 0 {
		list.Cursors = make([]paint.Cursor, 0, room(len(last.Cursors)))
	}
	only := func(b, in *Box) bool {
		to := r.fate(b)
		return to.kind != moved || to.path || r.fate(in).kind != moved
	}
	layers := r.layersOf(only)
	shifted, ok := r.clipped(layers)
	if ok && shifted {
		// Look again, as more has to be painted.
		if ok = e.group(); ok {
			layers = r.layersOf(only)
		}
	}
	if !ok || len(layers.snaps) > 0 {
		return nil
	}
	p := r.painter(list, backgrounds)
	p.isolate(r.e.view)
	// What is painted again can't share a group with what is copied.
	for a := range around {
		if a.Node != nil && p.group(a.Node) != nil {
			return nil
		}
	}
	p.trace, p.edit = &trace{stages: []int32{0}, spans: make([]stretch, 0, room(len(t.spans)))}, e
	layers.paint(p)
	if e.failed || p.trace == nil || p.letters != nil || e.used != e.total {
		return nil
	}
	p.trace.end = extentsOf(list)
	p.viewportBars(r.Root)
	r.finish(p)
	return list
}

// clipped finds what moves inside something that clips it and doesn't move along,
// and has it painted again. It isn't ok if what changed is in a transformed box.
func (r *Result) clipped(layers *layer) (found, ok bool) {
	ok = true
	clips := map[*Box]bool{}
	layers.pieces(func(k piece) {
		b := k.f.Box
		if r.fate(b).kind != around {
			return
		}
		in := k.inner
		if in.m != nil || in.turned || in.part != nil || in.scene != nil || in.depth != nil || k.gripped {
			ok = false
		}
		clips[b] = in.clip != nil && (k.own.clip == nil || *in.clip != *k.own.clip)
	})
	if !ok {
		return false, false
	}
	inside := func(b *Box) (*Box, bool) {
		for ; b != nil; b = b.Parent {
			if clips[b] {
				return b, true
			}
		}
		return nil, false
	}
	for i := range r.trace.spans {
		b := r.trace.spans[i].box
		to := r.fate(b)
		if to.kind != moved {
			continue
		}
		// The clip itself can have moved, or have another size.
		if in, ok := inside(to.unit.Parent); ok && (to.by != 0 || in.fate.path) {
			b.fate.kind, found = again, true
		}
	}
	return found, true
}

// group finds the runs of stretches that are to be copied. They are of boxes that
// move as one, and are painted during one stage of the layer that the first is in.
func (e *edit) group() bool {
	r, t := e.r, e.old
	e.groups, e.total = map[source][]*copied{}, 0
	// What is in front is small, and is moved about by how the page scrolls.
	for i := range t.spans {
		if s := &t.spans[i]; s.front && r.fate(s.box).kind == moved {
			s.box.fate.kind = again
		}
	}
	for i := range t.spans {
		if s := &t.spans[i]; s.front && r.fate(s.box).kind == again && s.box.Parent != nil && r.fate(s.box.Parent).kind == moved {
			return false // it is inside something that is copied
		}
	}
	done := extents{1}
	for i := 0; i < len(t.spans); {
		s := &t.spans[i]
		to := r.fate(s.box)
		if s.front {
			i = int(s.last)
			continue
		}
		// All but the canvas has to be the work of some box.
		if s.from != done || to.kind == unknown {
			return false
		}
		if to.kind != moved {
			done, i = s.to, int(s.last)
			continue
		}
		g := &copied{from: i}
		for i < len(t.spans) {
			k := &t.spans[i]
			if in := r.fate(k.box); k.front || in.kind != moved || in.unit != to.unit || k.from != done || !t.inside(k.stage, s.stage) {
				break
			}
			done, i = k.to, int(k.last)
		}
		if g.to = i; g.to == g.from {
			return false
		}
		at := source{s.box, s.phase}
		e.groups[at] = append(e.groups[at], g)
		e.total++
		for a := s.box; a != nil && a != to.unit; a = a.Parent {
			a.fate.path = true
		}
	}
	return done == t.end
}

// copy puts what a box painted in a list, with what was painted along with it,
// if the box hasn't changed. It is false if the box has to be painted.
func (e *edit) copy(p *painter, b *Box, part phase) bool {
	to := e.r.fate(b)
	if to.kind != moved {
		return false
	}
	at := source{b, part}
	groups := e.groups[at]
	if len(groups) == 0 {
		return true // it goes with another
	}
	if p.list != p.doc {
		e.failed = true
		return true
	}
	g := groups[0]
	e.groups[at] = groups[1:]
	e.used++
	t, last, list := e.old, e.last, p.list
	first, end := t.spans[g.from], extents{}
	for i := g.from; i < g.to; i = int(t.spans[i].last) {
		end = t.spans[i].to
	}
	start, count := extentsOf(list), int32(len(p.trace.spans))
	list.Commands = append(list.Commands, last.Commands[first.from[0]:end[0]]...)
	list.Hits = append(list.Hits, last.Hits[first.from[1]:end[1]]...)
	list.Links = append(list.Links, last.Links[first.from[2]:end[2]]...)
	list.Cursors = append(list.Cursors, last.Cursors[first.from[3]:end[3]]...)
	list.Boxes = append(list.Boxes, last.Boxes[first.from[4]:end[4]]...)
	delta := image.Pt(0, to.by)
	for i := range list.Commands[start[0]:] {
		c := &list.Commands[int(start[0])+i]
		if c.Scroller != nil {
			// Its number is by its place in the document.
			if now := e.r.page.Scroll[c.Node]; now.ID != c.Scroller.ID {
				next := *c.Scroller
				next.ID = now.ID
				c.Scroller = &next
			}
		}
		if to.by == 0 {
			continue
		}
		// What is behind it, or fixed to the window, doesn't move along.
		if c.Backdrop != nil || slices.ContainsFunc(c.Layers, func(l paint.Layer) bool { return l.Fixed }) {
			e.failed = true
			return true
		}
		c.Move(delta)
	}
	if to.by != 0 {
		for i := range list.Hits[start[1]:] {
			h := &list.Hits[int(start[1])+i]
			h.Bounds = h.Bounds.Add(delta)
		}
		for i := range list.Links[start[2]:] {
			l := &list.Links[int(start[2])+i]
			l.Bounds = l.Bounds.Add(delta)
		}
		for i := range list.Cursors[start[3]:] {
			c := &list.Cursors[int(start[3])+i]
			c.Bounds = c.Bounds.Add(delta)
		}
		for i := range list.Boxes[start[4]:] {
			list.Boxes[int(start[4])+i].Move(delta)
		}
	}
	// The stages that it was painted in are inside the present one.
	stages := map[int32]int32{first.stage: p.trace.stage}
	var stage func(int32) int32
	stage = func(k int32) int32 {
		now, ok := stages[k]
		if !ok {
			now = p.trace.within(stage(t.stages[k]))
			stages[k] = now
		}
		return now
	}
	for _, k := range t.spans[g.from:g.to] {
		for c := range k.from {
			k.from[c] += start[c] - first.from[c]
			k.to[c] += start[c] - first.from[c]
		}
		k.last += count - int32(g.from)
		k.stage = stage(k.stage)
		p.trace.spans = append(p.trace.spans, k)
	}
	return true
}
