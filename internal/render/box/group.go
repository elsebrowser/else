package box

import (
	"image"
	"math"
	"reflect"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// group returns what an element and its contents fade with: itself or the
// nearest element around it that is partly transparent, filtered, cut, masked or blended. Nothing
// is painted if one of them is wholly transparent.
func (p *painter) group(n *html.Node) *paint.Group {
	if n == nil || p.lined == nil {
		return p.groupOf(n)
	}
	// A filter that takes the colour of the text has that of the first line
	// for what is on it, which is then a group of its own.
	g, ok := p.lined[n]
	if !ok {
		c := p.page.Styles[n]
		filters, up := c.Filters, p.group(n.Parent)
		if c.OnFirstLine != nil {
			filters = c.OnFirstLine.Filters
		}
		switch {
		case up == p.groupOf(n.Parent) && reflect.DeepEqual(filters, c.Filters):
			g = p.groupOf(n)
		case (c.Grouped() || p.isolated[n]) && !c.Contents && (up == nil || up.Alpha > 0):
			g = &paint.Group{Parent: up, Alpha: 1 - c.Fade, Filters: filters, Blend: c.Blend}
		default:
			g = up
		}
		p.lined[n] = g
	}
	return g
}

// groupOf is the group of an element anywhere but on such a first line.
func (p *painter) groupOf(n *html.Node) *paint.Group {
	if n == nil {
		return nil
	}
	g, ok := p.groups[n]
	if !ok {
		g = p.groupOf(n.Parent)
		if c, ok := p.page.Styles[n]; ok && (c.Grouped() || p.isolated[n]) && !c.Contents && (g == nil || g.Alpha > 0) {
			g = &paint.Group{Parent: g, Alpha: 1 - c.Fade, Filters: p.groupFilters(n, c.Filters), Blend: c.Blend}
		}
		p.groups[n] = g
	}
	return g
}

// isolate finds the stacking contexts with something in them that blends with
// what is behind it, which must not be more than the rest of the context. The
// root isolates a transparent page from the default canvas backdrop.
func (p *painter) isolate(b *Box) {
	// Rectangular clips and will-change normally need no offscreen
	// buffer, but they must isolate a descendant backdrop filter.
	if b.Node != nil && b.Kind != Text && b.Style.Backdrop != nil {
		for n := b.Node.Parent; n != nil && n.Type == html.ElementNode; n = n.Parent {
			if c, ok := p.page.Styles[n]; ok && !c.Contents && c.BackdropRoot() {
				if !c.Grouped() {
					if p.isolated == nil {
						p.isolated = map[*html.Node]bool{}
					}
					p.isolated[n] = true
				}
				break
			}
		}
	}
	// An attribute can clip a foreignObject, and an inline box clips its parts on
	// every line to one shape.
	if b.Node != nil && b.Kind != Text && b.Style.ClipPath != nil && (b.Kind == Inline || b.Node.Data == "foreignObject") {
		if p.isolated == nil {
			p.isolated = map[*html.Node]bool{}
		}
		p.isolated[b.Node] = true
	}
	if b.Node != nil && b.Kind != Text && b.Style.Blend != "" {
		for n := b.Node.Parent; n != nil && n.Type == html.ElementNode && n.Parent != nil; n = n.Parent {
			c, outer := p.page.Styles[n], p.page.Styles[n.Parent]
			if _, _, context := c.Stacking(outer.Display.ItemsInside()); context || documentElement(n) && c.Background.A == 0 {
				if p.isolated == nil {
					p.isolated = map[*html.Node]bool{}
				}
				p.isolated[n] = true
				break
			}
		}
	}
	for _, kids := range [][]*Box{b.Children, b.Outs, b.Foreign} {
		for _, k := range kids {
			p.isolate(k)
		}
	}
	if b.Held != nil {
		p.isolate(b.Held)
	}
}

// gather puts the parts of each partly transparent or masked inline box together, from
// the first command for the lines that it is on. They would otherwise fade
// apart, as the backgrounds on a line come before its text.
func (p *painter) gather(list *paint.List, from int, b *Box) {
	for b != nil && b.Node == nil {
		b = b.Parent
	}
	if b == nil {
		return
	}
	block, added := p.group(b.Node), list.Commands[from:]
	inline := func(g *paint.Group) *paint.Group {
		for g != nil && g != block && g.Parent != block {
			g = g.Parent
		}
		if g == block {
			return nil
		}
		return g
	}
	var last map[*paint.Group]int
	for i := range added {
		if g := inline(added[i].Group); g != nil {
			if last == nil {
				last = map[*paint.Group]int{}
			}
			last[g] = i
		}
	}
	if len(last) == 0 {
		return
	}
	p.trace = nil // The commands don't stay where the boxes put them.
	parts := map[*paint.Group][]paint.Command{}
	out := make([]paint.Command, 0, len(added))
	for i, cmd := range added {
		g := inline(cmd.Group)
		if g == nil {
			out = append(out, cmd)
			continue
		}
		if parts[g] = append(parts[g], cmd); i == last[g] {
			out = append(out, parts[g]...)
		}
	}
	copy(added, out)
}

// nest returns the group in this page for one in a frame's page, given those
// already made and the group that the frame is in.
func nest(g *paint.Group, made map[*paint.Group]*paint.Group) *paint.Group {
	if made[nil] == nil {
		return g
	}
	own, ok := made[g]
	if !ok {
		copied := *g
		copied.Parent = nest(g.Parent, made)
		own = &copied
		made[g] = own
	}
	return own
}

// Group filters run on the already transformed source image. Convert shadow
// vectors and uniform blur radii to that image's coordinates once per box.
func (p *painter) transformFilters(b *Box, at spot) {
	if at.m == nil || b.Node == nil || len(b.Style.Filters) == 0 {
		return
	}
	m := *at.m
	group := p.groupOf(b.Node)
	if group == nil || group.Alpha == 0 || group == p.groupOf(b.Node.Parent) {
		return
	}
	scale := math.Sqrt(math.Abs(m[0]*m[4] - m[1]*m[3]))
	if !(scale > 0 && scale <= 256) {
		return
	}
	filters := p.groupFilters(b.Node, b.Style.Filters)
	if !slices.ContainsFunc(filters, func(f paint.Filter) bool { return f.Blur != 0 || f.Shadow != nil }) {
		return
	}
	group.Filters = slices.Clone(filters)
	for i := range group.Filters {
		f := &group.Filters[i]
		f.Blur *= scale
		if f.Shadow != nil {
			sh := *f.Shadow
			x, y := float64(sh.Offset.X), float64(sh.Offset.Y)
			sh.Offset = image.Pt(int(math.Round(m[0]*x+m[1]*y)), int(math.Round(m[3]*x+m[4]*y)))
			sh.Blur = f.Blur
			f.Shadow = &sh
		}
	}
}
