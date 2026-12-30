package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Pin is a sticky box that stays in view while its container scrolls past.
type Pin struct {
	paint.Sticky
	Node   *html.Node
	Height int
	// at is where it is painted before it moves. It has the fraction of a pixel
	// that it has once it is held, so that its lines are rounded as they are then.
	at unit
}

// front returns the boxes that stay put while the page scrolls: fixed ones
// and pinned ones. A fixed box behind the page is left in it, as it would
// otherwise cover the page.
func (r *Result) front() map[*html.Node]bool {
	front := map[*html.Node]bool{}
	if r.page.Layers {
		for _, k := range r.Root.Children {
			if k.Box.Style.Position == "fixed" && k.Box.Style.ZIndex >= 0 && !k.Box.inClip() {
				front[k.Box.Node] = true
			}
		}
	}
	for _, pin := range r.Pins() {
		front[pin.Node] = true
	}
	return front
}

// inClip reports whether a clip-path that scrolls with the page is around a box.
func (b *Box) inClip() bool {
	for a := b.Parent; a != nil && !b.raised(); a = a.Parent {
		if a.Node != nil && a.Style.ClipPath != nil && a.Style.Position != "fixed" {
			return true
		}
	}
	return false
}

// stick returns how far a sticky box moves from its place to stay in view in
// the box that scrolls it, without leaving the box it is in.
func (p spot) stick(k *Fragment) (by point) {
	c := k.Box.Style
	if p.port == nil {
		return by
	}
	size := pt(p.port.Max.X-p.port.Min.X, p.port.Max.Y-p.port.Min.Y)
	at, m := p.at, k.Margin
	for i, side := range c.Margin {
		if side.Auto {
			m[i] = 0
		}
	}
	by.Y = pull(at.Y, k.Size.Y, p.hold.Min.Y+m[0], p.hold.Max.Y-m[2], p.port.Min.Y, size.Y, c.Top, c.Bottom)
	if k.Box.Parent != nil && k.Box.Parent.Style.RTL {
		by.X = -pull(-at.X-k.Size.X, k.Size.X, -p.hold.Max.X+m[1], -p.hold.Min.X-m[3], -p.port.Max.X, size.X, c.Right, c.Left)
	} else {
		by.X = pull(at.X, k.Size.X, p.hold.Min.X+m[3], p.hold.Max.X-m[1], p.port.Min.X, size.X, c.Left, c.Right)
	}
	return by
}

// pull works along one axis. The first edge wins over the second.
func pull(at, size, low, high, view, length unit, first, second styles.Offset) unit {
	to := at
	near, held := offset(first, length)
	if far, ok := offset(second, length); ok {
		to = min(to, max(min(low, at), view+max(length-far-size, near)))
	}
	if held {
		to = max(to, min(max(high-size, at), view+near))
	}
	return to - at
}

// Pins returns the sticky boxes that have room to move, in tree order. One
// inside a box with a transform stays where it is.
// The returned slice belongs to the result and is read-only.
func (r *Result) Pins() []Pin { return r.pins }

func (r *Result) findPins() []Pin {
	if !r.page.Sticky {
		return nil
	}
	var pins []Pin
	var bars, covers []cover
	seen := 0
	view := r.e.viewport.Y
	// first and limit are the top and bottom of the box that holds the contents
	// of f, and edge the bottom of what clips them. nested is whether f is in a
	// stacking context of its own.
	var find func(f *Fragment, p spot, first, limit, edge unit, nested bool)
	find = func(f *Fragment, p spot, first, limit, edge unit, nested bool) {
		p = p.enter(f)
		inner := p.contents(f)
		// A table holds its cells and rows. Anonymous boxes hold nothing.
		if f.holds() {
			first, limit = p.at.Y+f.Border[0]+f.Pad[0], p.at.Y+f.Size.Y-f.Border[2]-f.Pad[2]
		}
		if _, y := f.Box.Style.Clips(); y && !p.viewport(f) {
			edge = min(edge, p.at.Y+f.Size.Y-f.Border[2])
		}
		f.each(func(k *Fragment, pos point) {
			next, c := inner, k.Box.Style
			next.at = next.at.Add(pos)
			z, positioned, isolated := c.Stacking(!k.Box.Out && f.Box.arranges())
			seen++
			own := cover{z: z, order: seen, left: next.at.X, right: next.at.X + k.Size.X, top: next.at.Y, bottom: next.at.Y + k.Size.Y}
			before := len(pins)
			switch {
			case c.Position == "sticky":
				at, height := next.at.Y, k.Size.Y
				if c.ZIndex < 0 || height <= 0 {
					break
				}
				start, end := at, min(limit-k.Margin[2], edge)-height
				top, ok := offset(c.Top, px(view))
				if !ok {
					// A box held at the bottom is one that starts as high as it can
					// go and is held at its own place.
					bottom, held := offset(c.Bottom, px(view))
					if !held {
						break
					}
					start, end = max(0, first+k.Margin[0]), at
					top = max(px(view)-bottom-height, 0)
				}
				// It is held as far from where it was before any snapping.
				top -= next.lost.Y
				if at < 0 {
					// One that begins above the page is held before it scrolls.
					start = max(start, top)
				}
				if start >= 0 && end > start {
					pins = append(pins, Pin{paint.Sticky{Start: start.Round(), End: end.Round(), Top: top.Round()}, k.Box.Node, (at + height).Round() - at.Round(), px(start.Round()-top.Round()) + top})
					own.top, own.bottom, own.nested = start, end+height, nested
					bars = append(bars, own)
				}
			case c.Position == "fixed", c.Transform != nil, c.Filters != nil, c.Holds() && !c.Enclosed(), (c.ScrollsX() || c.ScrollsY()) && !next.viewport(k):
			default:
				find(k, next, first, limit, edge, nested || isolated)
			}
			if len(pins) == before && !nested && positioned && c.Position != "fixed" && c.Background.A == 255 && !c.Invisible && !c.Grouped() && c.ClipPath == nil {
				covers = append(covers, own)
			}
		})
	}
	find(r.Root, spot{at: r.Root.Pos, root: true}, 0, r.Root.Size.Y, r.Root.Size.Y, false)
	kept := pins[:0]
	for i, pin := range pins {
		if !slices.ContainsFunc(covers, func(c cover) bool { return c.hides(bars[i], px(pin.Height)) }) {
			kept = append(kept, pin)
		}
	}
	return kept
}

// cover is the place of a box that is painted over the page, or everywhere that
// a pinned one goes.
type cover struct {
	z, order                 int
	left, right, top, bottom unit
	nested                   bool
}

// hides reports whether a box is painted over a pinned one for most of the way
// that it goes. Pinned boxes are painted in front of the page, so such a one is
// better left in its place.
func (c cover) hides(bar cover, height unit) bool {
	if bar.nested || c.z < bar.z || c.z == bar.z && c.order <= bar.order || c.left > bar.left || c.right < bar.right {
		return false
	}
	return 2*(min(c.bottom, bar.bottom)-max(c.top, bar.top)-height) > bar.bottom-bar.top-height
}

// holds reports whether a box keeps the sticky boxes inside it from leaving. A
// table holds its cells and rows. Anonymous boxes hold nothing.
func (f *Fragment) holds() bool {
	return f.Box.Node != nil && (f.Box.Part == "" || f.Box.Part == TableCell)
}

// stickyLines moves the decorations and contents of a sticky inline together.
// The layout can be painted again at another scroll position, so only move
// copies of the lines. A nested sticky starts where its parent moved it.
func (p spot) stickyLines(f *Fragment) *Fragment {
	if p.port == nil {
		return f
	}
	var bounds map[*Box]rect
	for _, in := range f.Inlines {
		if in.Box.Style.Position == "sticky" {
			if bounds == nil {
				bounds = make(map[*Box]rect)
			}
			bounds[in.Box] = bounds[in.Box].Union(in.Rect)
		}
	}
	if bounds == nil {
		return f
	}
	moves := make(map[*Box]point)
	var shift func(*Box) point
	shift = func(b *Box) point {
		if b == nil || b.Kind != Inline {
			return point{}
		}
		if by, ok := moves[b]; ok {
			return by
		}
		by := shift(b.Parent)
		if area, ok := bounds[b]; ok {
			at := p
			at.at = at.at.Add(area.Min).Add(by)
			by = by.Add(at.stick(&Fragment{Box: b, Size: area.Max.Sub(area.Min)}))
		}
		moves[b] = by
		return by
	}
	copy := *f
	copy.Inlines = slices.Clone(f.Inlines)
	for i, in := range copy.Inlines {
		copy.Inlines[i].Rect = in.Rect.Add(shift(in.Box))
	}
	copy.Children = slices.Clone(f.Children)
	for i, child := range f.Children {
		if !child.Box.Out {
			continue
		}
		if by := shift(child.Box.Parent); by != (point{}) {
			moved := *child
			moved.Pos = moved.Pos.Add(by)
			copy.Children[i] = &moved
		}
	}
	copy.Lines = slices.Clone(f.Lines)
	for i, line := range copy.Lines {
		items := slices.Clone(line.Items)
		for j, it := range items {
			if n := len(it.Chain); n > 0 {
				by := shift(it.Chain[n-1])
				// Items are painted in line coordinates, before the vertical rotation.
				if f.vertical {
					by = pt(by.Y, -by.X)
					if f.Box.Style.BottomUp {
						by = pt(-by.X, -by.Y)
					}
				}
				items[j].moved = it.moved.Add(by)
			}
		}
		copy.Lines[i].Items = items
	}
	return &copy
}
