package box

import (
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box/alignment"

	"golang.org/x/net/html/atom"
)

// flow stacks block children and collapses their vertical margins. A box with
// no padding or border above its first child shares that child's margin.
func (e *engine) flow(f *Fragment, w, h unit, ctx context) unit {
	b := f.Box
	y, margin, first := unit(0), strut{}, true
	held := false // the margin at the end is under something that cleared a float
	u := edges{pad: f.Pad}
	for _, k := range b.Children {
		if k.Kind == Placeholder {
			at, left, room := y+margin.sum(), unit(0), w
			if k.Held.onLine() {
				left, room = (&shape{ctx: ctx, width: w}).at(at, 0)
			}
			held := pending{box: k.Held, staticWidth: room, at: pt(b.start(k.Held, left, room), at), rtl: b.Style.RTL}
			if first && k.Held.onLine() && !b.Style.IndentHanging {
				indent, _ := b.Style.TextIndent.Used(pixels(w))
				if held.rtl {
					held.at.X -= units(indent)
				} else {
					held.at.X += units(indent)
				}
			}
			if b.Style.VerticalRL {
				held.at.X, held.rtl = w, true // lines start from the right
			}
			f.Pending = append(f.Pending, held)
			continue
		}
		if floated(k) {
			f.Children = append(f.Children, e.float(k, w, h).settle(ctx, w, y+margin.sum()))
			continue
		}
		if k.spans() {
			// It goes under everything before it, and its margins meet none
			// of theirs. The columns around it leave the room for them.
			y = max(y+margin.sum(), ctx.floats.clear("both")-ctx.y)
			in := space(ctx.span)
			in.height = h
			kid := e.layout(k, in)
			// The outer flow has already accounted for the parent’s
			// adjoining top margin.
			if first && !ctx.root && !b.divided(0, u) {
				top := used(b, w).margin[0]
				kid.Margin[0] = strut{}.with(top).with(kid.Margin[0]).sum() - top
			}
			kid.Pos = pt(kid.Margin[3], y)
			y += kid.Size.Y
			f.Children = append(f.Children, kid)
			margin, first, held = strut{}, false, false
			continue
		}
		// The child's place in the float context is fixed before it is
		// laid out, so its lines can be shortened by the floats there.
		through := first && !ctx.root && !b.divided(0, u)
		top := lead{floats: ctx.floats}
		if through {
			top.at = func(strut) unit { return ctx.y }
		} else {
			top.at = func(m strut) unit { return ctx.y + y + margin.join(m).sum() }
		}
		hollow := e.lead(&top, k, w, h, true)
		cleared := top.cleared
		if through {
			cleared = ctx.cleared // as its parent was placed by it
		}
		in := input{avail: w, height: h, forceW: -1, forceH: -1, floats: ctx.floats, x: ctx.x, cleared: cleared, span: ctx.span}
		// During row measurement a percentage-height scroller in a
		// constrained cell contributes its minimum, not its scroll extent.
		// The second pass uses the row's resolved height.
		if h < 0 && b.Part == TableCell && k.Style.ScrollY && k.Style.Height.DependsOnBase() && b.restrictedCell() {
			in.height = 0
		}
		// A box apart from the floats before it, with no room beside them, is
		// put under them by aside. Its margin stays out of its parent's, and
		// counts for nothing when nothing in the parent comes before it.
		apart := cleared == k && !clears(k)
		if cleared == k && !apart {
			// It goes right under the floats.
			y = ctx.floats.clear(k.Style.Clear) - ctx.y
			top = lead{floats: ctx.floats, at: func(strut) unit { return ctx.y + y }}
			hollow = e.lead(&top, k, w, h, false)
			in.y, in.cleared = ctx.y+y, top.cleared
			if hollow {
				kid := e.layout(k, in)
				kid.Pos = pt(kid.Margin[3], y)
				f.Children = append(f.Children, kid)
				y -= top.above.sum()
				margin, first, held = top.margin, false, true
				continue
			}
		} else if hollow {
			at := y
			if !through {
				at += margin.join(top.above).sum()
				margin = margin.join(top.margin)
				// Chrome measures an empty block that clears from the top of
				// the box it is in, so floats that end below there and the
				// margins before it keep those margins inside that box.
				if clears(k) && ctx.y-f.Pad[0]-f.Border[0]+margin.sum() < ctx.floats.clear(k.Style.Clear) {
					held = true
				}
			}
			in.y = ctx.y + at
			kid := e.layout(k, in)
			kid.Pos = pt(kid.Margin[3], at)
			f.Children = append(f.Children, kid)
			continue
		} else if !through {
			y += margin.join(top.margin).sum()
		}
		var kid *Fragment
		if len(ctx.floats.list) > 0 && (independent(k) || k.Replaced || k.Control) {
			kid = e.aside(k, ctx, w, h, y)
			y = kid.Pos.Y
		} else {
			in.y = ctx.y + y
			// The width of vertical text is its block size, which follows the line widths.
			in.shrink = k.verticalAutoWidth()
			kid = e.layout(k, in)
			kid.Pos = pt(kid.Margin[3], y)
		}
		// Step the margin box, sharing extra space across both ends.
		if k.Style.BlockStep.Set {
			step := units(k.Style.BlockStep.Evaluate(0))
			if size := kid.Size.Y + kid.Margin[0] + kid.Margin[2]; step > 0 && size > 0 {
				extra := (step - size%step) % step
				kid.Pos.Y += extra / 2
				y += extra
			}
		}
		y += kid.Size.Y
		margin, first, held = kid.under, false, false
		if ctx.span > 0 {
			if extra, ok := f.splitSpanners(kid); ok {
				y += extra
				continue
			}
		}
		f.Children = append(f.Children, kid)
	}
	if !ctx.root && h < 0 && !b.divided(2, u) && !held {
		// A limit on the height keeps the margins apart.
		if y >= f.least && y <= f.most {
			f.collapsedEnd = true
			f.under = f.under.join(margin)
			f.Margin[2] = f.under.sum()
		}
		return y
	}
	if !ctx.root && !b.divided(2, u) && !held {
		return y // the last margin is outside the height it has
	}
	return y + margin.sum()
}

// aside lays out a block that keeps clear of the floats around it, as one that
// starts its own float context does. It goes beside them if there is room, and
// is narrowed to fit if its width is automatic. Otherwise it goes below them.
func (e *engine) aside(k *Box, ctx context, w, h, y unit) *Fragment {
	c, u := k.Style, used(k, w)
	l, r := ctx.x+u.margin[3], ctx.x+w-u.margin[1]
	fluid := !set(c.Width) && (c.Width.Keyword == 0 || c.Width.Keyword == value.Stretch)
	// If a narrower query hides content, keep the bands it already
	// cleared. Going back to a wider band can reverse the query.
	bands := 0
	for bands < c.QueryFloatBands {
		next, ok := ctx.floats.below(ctx.y + y)
		if !ok {
			break
		}
		y = next - ctx.y
		bands++
	}
	for tall := unit(0); ; {
		in := input{avail: w, height: h, forceW: -1, forceH: -1}
		left, right := ctx.floats.band(l, r, ctx.y+y, tall)
		narrow, room := left > l || right < r, right-left
		if narrow && fluid {
			wide := room
			if k.Format == Table || k.hugs() || k.across() != "" {
				least, most := e.content(k)
				wide = max(least+u.inner(1, 3), min(most+u.inner(1, 3), room))
			}
			if lo, hi := e.widths(k, u, w); !k.Replaced && room > u.inner(1, 3) {
				in.forceW = max(lo, min(hi, wide))
			}
		}
		var put func()
		if narrow {
			put = e.pin(k, u, room+u.margin[1]+u.margin[3], -1)
		}
		f := e.layout(k, in)
		if put != nil {
			put()
		}
		// Being taller can bring it beside more floats.
		if a, z := ctx.floats.band(l, r, ctx.y+y, f.Size.Y); (a != left || z != right) && f.Size.Y > tall {
			tall = f.Size.Y
			continue
		}
		// Its border box has to miss the floats, though its margins need not:
		// one too wide for the block can pass the far edge, but not a float.
		at := ctx.x + f.Margin[3]
		if narrow {
			at = left + k.beside(room-f.Size.X)
		}
		// The margin at its far side gives way before it goes under a float.
		// A negative one leaves it more room.
		from, to := l, max(r, ctx.x+w)
		if k.Parent != nil && k.Parent.Style.RTL {
			from, to = min(l, ctx.x), r
		}
		a, z := ctx.floats.band(from, to, ctx.y+y, tall)
		tight := (a > from || z < to) && f.Size.X > z-a
		if tight || narrow && room == 0 && fluid || ctx.floats.over(rect{Min: pt(at, ctx.y+y), Max: pt(at+f.Size.X, ctx.y+y+max(f.Size.Y, 1))}) {
			if next, ok := ctx.floats.below(ctx.y + y); ok {
				bands++
				y, tall = next-ctx.y, 0
				continue
			}
		}
		f.floatBands = bands
		f.Pos = pt(f.Margin[3], y)
		if narrow {
			f.Pos.X = left - ctx.x + k.beside(room-f.Size.X)
		}
		return f
	}
}

// strut is a run of margins that meet: the largest of them, and the most
// negative one.
type strut struct {
	up, down unit
}

func (s strut) with(m unit) strut  { return strut{max(s.up, m), min(s.down, m)} }
func (s strut) join(o strut) strut { return strut{max(s.up, o.up), min(s.down, o.down)} }
func (s strut) sum() unit          { return s.up + s.down }

// lead is what comes before the first content of a block. It needs no
// layout, so a parent can place the block among floats before laying it out.
type lead struct {
	margin strut // of the block and the first children whose margins meet it
	above  strut // that without the block's own bottom margin, if it is hollow
	// cleared is the box that has to go under a float, whose margin meets
	// none of these.
	cleared     *Box
	left, right bool // there are floats among them
	wide        unit // the width of those floats
	floats      *floats
	at          func(strut) unit // where the block goes with some margin
}

// lead adds a block to those whose margins meet, and reports whether the ones
// after it still do. Its own clear only counts if it is asked for.
func (e *engine) lead(l *lead, b *Box, avail, h unit, clears bool) bool {
	c, u := b.Style, used(b, avail)
	if side := c.Clear; clears && (side == "left" || side == "right" || side == "both") {
		// It clears a float that would come down with it, or one that is
		// further down than the box would be.
		loose := *l
		e.lead(&loose, b, avail, h, false)
		if l.left && side != "right" || l.right && side != "left" || l.at(loose.margin) < l.floats.clear(side) {
			l.cleared = b
			return false
		}
	}
	// One that lays out apart from floats and has no room beside those that
	// would come down with it goes under them, as if it cleared them.
	if l.left || l.right {
		if least, _ := e.outer(b); independent(b) && !floated(b) && l.wide+least > avail {
			l.cleared = b
			return false
		}
	}
	l.margin = l.margin.with(u.margin[0])
	// A vertical formatting context stacks its children horizontally.
	// Their inline margins cannot collapse with its top margin.
	if c.Sideways && b.verticalStack() {
		return false
	}
	if b.Format != Flow && b.Format != Lines || b.Replaced || b.Control || independent(b) || b.divided(0, u) {
		return false
	}
	inside := b.contentHeight(c.Height, h, u, -1)
	if len(b.Children) > 0 {
		avail = e.chooseWidth(b, input{avail: avail, height: h, forceW: -1, forceH: -1}, u, inside)
	}
	for _, k := range b.Children {
		switch {
		case floated(k):
			l.drift(e, k)
		case k.Kind == Placeholder:
		case k.spans():
			return false
		case b.Format == Lines:
			if !empty(k) {
				return false
			}
			l.drift(e, k)
		case !e.lead(l, k, avail, inside, true):
			return false
		}
	}
	if !b.hollow(inside, u) {
		return false
	}
	l.above = l.margin
	l.margin = l.margin.with(u.margin[2])
	return true
}

// drift notes a float, or those in an inline box with nothing else in it.
func (l *lead) drift(e *engine, b *Box) {
	if floated(b) {
		l.left = l.left || b.Style.Float == "left"
		l.right = l.right || b.Style.Float != "left"
		_, most := e.outer(b)
		l.wide += most
		return
	}
	for _, k := range b.Children {
		l.drift(e, k)
	}
}

// clears reports whether a box asks to go under floats.
func clears(b *Box) bool {
	side := b.Style.Clear
	return side == "left" || side == "right" || side == "both"
}

// independent reports whether a box always lays out its contents apart from
// the floats around it.
func independent(b *Box) bool { return b.apart() || b.fieldset() }

func (b *Box) fieldset() bool { return b.Node != nil && b.Node.DataAtom == atom.Fieldset }

func (b *Box) apart() bool {
	return b.Node != nil && (b.Style.Enclosed() || b.contains(styles.ContainWidth)) || b.separate()
}

// separate reports whether a box is apart for a reason other than containment,
// which leaves it free to go on from one column to the next.
func (b *Box) separate() bool {
	if b.Node == nil {
		return b.Format == Table || b.Style.FlowRoot
	}
	c := b.Style
	return b.Node.Parent == nil || b.Node.Data == "html" || b.Kind == Atomic || (c.ScrollsX() || c.ScrollsY()) && !b.scrollsPage() || c.FlowRoot || !alignment.Ordinary(c.AlignContent) || floated(b) || b.Format == FlexRow || b.Format == Grid || b.Format == FlexColumn || b.Format == Table || b.Part == TableCell || b.columned()
}

// scrollsPage reports whether a box is a body whose overflow is that of the
// page, as the root element has none of its own.
func (b *Box) scrollsPage() bool {
	if !state.FirstBody(b.Node) || b.Style.Confined() || b.Parent == nil {
		return false
	}
	root := b.Parent.Style
	return !root.ClipX && !root.ClipY && !root.Confined()
}

// edged reports whether a box has padding or a border on a side, which
// keeps margins apart even when it rounds to nothing.
func (b *Box) edged(side int) bool {
	p := b.Style.Padding[side]
	return b.Node != nil && (b.Style.Borders.Widths()[side] > 0 || set(p) && p.Evaluate(100) > 0)
}

// divided is edged for a box whose padding is known, as a percentage of no width
// is no padding.
func (b *Box) divided(side int, u edges) bool {
	return b.edged(side) && (u.pad[side] > 0 || b.Style.Borders.Widths()[side] > 0 || !b.Style.Padding[side].DependsOnBase())
}

// hollow reports whether a block with no content and some known height, or -1,
// has nothing else to keep its top and bottom margins apart.
func (b *Box) hollow(h unit, u edges) bool {
	c := b.Style
	return b.Bullet == "" && b.Marker == nil && !b.divided(2, u) && h <= 0 && b.ratio() == 0 &&
		(automatic(c.MinHeight) || set(c.MinHeight) && !c.MinHeight.Percent && c.MinHeight.Evaluate(100) <= 0)
}
