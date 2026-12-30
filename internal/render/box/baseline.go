package box

import (
	"cmp"
	"math"
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"golang.org/x/net/html"
)

// extent is a distance above and below a baseline.
type extent struct{ rise, drop unit }

func (a extent) shift(up unit) extent { return extent{a.rise + up, a.drop - up} }

func (a extent) join(b extent) extent {
	return extent{max(a.rise, b.rise), max(a.drop, b.drop)}
}

// Only explicit transitional and frameset doctypes omit the block's
// minimum line height. The parser supplies a standard doctype when absent.
func looseLines(n *html.Node) bool {
	if n == nil {
		return false
	}
	for n.Parent != nil {
		n = n.Parent
	}
	for c := range n.ChildNodes() {
		if c.Type != html.DoctypeNode {
			continue
		}
		for _, a := range c.Attr {
			if a.Key != "public" {
				continue
			}
			id := strings.ToLower(a.Val)
			for _, old := range []string{"-//w3c//dtd xhtml 1.0 transitional//", "-//w3c//dtd xhtml 1.0 frameset//", "-//w3c//dtd html 4.01 transitional//", "-//w3c//dtd html 4.01 frameset//"} {
				if strings.HasPrefix(id, old) {
					return true
				}
			}
		}
		return false
	}
	return false
}

// leading returns the room a style's line height takes around its baseline.
func (e *engine) leading(s *styles.Inherited) extent {
	size, ok := e.leadings[s]
	if !ok {
		rise, drop := s.LineSize(e.faces, e.zoom)
		height := rise + drop
		if !s.Line.Percent {
			// Chrome rounds a line height that is a length to a 64th, and cuts
			// one that is a multiple of the font size down to it.
			height = math.Round(height*64) / 64
		}
		size = extent{units(rise), units(height) - units(rise)}
		e.leadings[s] = size
	}
	return size
}

// spread returns the room that some text of a style takes around its baseline.
func (e *engine) spread(s *styles.Inherited, text string, size extent) extent {
	if s.Line.Set || s.First == nil && !strings.ContainsFunc(text, func(r rune) bool { return r >= 0x300 }) {
		return size
	}
	rise, drop := s.TextSize(e.faces, e.zoom, text)
	return size.join(extent{units(rise), units(drop)})
}

// glyphs returns the content area of a style's font, which is what an
// inline box covers however tall its line is.
func (e *engine) glyphs(s *styles.Inherited) extent {
	up, down := e.faces.Extent(s.LineStyle())
	return extent{px(up), px(down)}
}

// tuck moves a ruby's annotation into the space that the line height leaves
// beside its text, as far as it fits there, so that a line with room for it
// is no taller.
func (e *engine) tuck(f *Fragment) {
	base := f.Box.base
	if len(f.Children) != 2 || !base.Style.Line.Set {
		return // a line of no set height is as tall as what is on it
	}
	line, text := e.leading(&base.Style.Inherited), e.glyphs(&base.Style.Inherited)
	spare := max(0, (line.rise+line.drop-text.rise-text.drop)/2)
	first, second := f.Children[0], f.Children[1]
	note := first
	if first.Box == base {
		note = second
	}
	if text := first.Size.Y + second.Size.Y - note.Size.Y; text != line.rise+line.drop {
		return // the text isn't one plain line, with that space in it
	}
	second.Pos.Y = first.Pos.Y + first.Size.Y - min(spare, note.Size.Y)
	f.Size.Y = second.Pos.Y + second.Size.Y
}

// verticalRise measures from the line-over edge to the atomic inline's
// baseline. Inline tables use the first row, inline blocks the last line.
func (e *engine) verticalRise(f *Fragment, parent *styles.Computed, width unit) unit {
	b := f.Box
	central := centralBaseline(parent)
	rise := width
	if central {
		rise = width / 2
	}
	hasLine := f.vertical && len(f.Lines) > 0 || len(f.Children) > 0
	explicit := b.usesBaselineSource()
	if hasLine && b.Style.Sideways && !b.Replaced && (explicit || !b.Control && !b.Style.ClipX) && !b.contains(styles.ContainLayout) {
		last := b.Format != Table
		if explicit {
			last = b.Style.BaselineSource == "last"
		}
		x := f.columnBaseline(last)
		if b.Style.ClipX {
			x = max(0, min(f.Size.X, x))
		}
		x += f.Margin[3]
		rise = width - x
		if parent.BottomUp {
			rise = x
		}
	}
	if central {
		text := e.leading(&parent.Inherited)
		rise += (text.rise - text.drop) / 2
	}
	return rise
}

func baselineRaise(c *styles.Computed, parentSize float64) unit {
	switch c.BaselineShift {
	case "super":
		return units(parentSize/3 + 1)
	case "sub":
		return -units(parentSize/5 + 1)
	}
	return units(c.Raise)
}

// fontBaseline measures an alignment point above the origin of the glyphs.
func (e *engine) fontBaseline(s *styles.Inherited, name string) unit {
	face := s.LineStyle()
	at := func(tag string) (unit, bool) { y, ok := face.BaselinePosition(tag, s.Sideways); return units(y), ok }
	roman, _ := at("romn")
	switch name {
	case "alphabetic":
		return roman
	case "middle":
		return (roman + units(e.faces.XHeight(face))) / 2
	case "central":
		over, ok1 := at("idtp")
		under, ok2 := at("ideo")
		if ok1 && ok2 {
			return (over + under) / 2
		}
		g := e.glyphs(s)
		return (g.rise - g.drop) / 2
	case "ideographic":
		if y, ok := at("ideo"); ok {
			return y
		}
		return -e.glyphs(s).drop
	case "mathematical":
		if y, ok := at("math"); ok {
			return y
		}
		return e.glyphs(s).rise / 2
	case "hanging":
		if y, ok := at("hang"); ok {
			return y
		}
		return e.glyphs(s).rise * 4 / 5
	}
	return 0
}

// raise returns how far vertical-align lifts a box of the given size above
// its parent's baseline.
func (e *engine) raise(b *Box, size extent) unit {
	parent := &b.Parent.Style.Inherited
	up := baselineRaise(b.Style, parent.Size)
	name := b.Style.Vertical
	if (name == "" || name == "baseline") && parent.DominantBaseline != "" {
		name = parent.DominantBaseline
	}
	if name == "" || name == "baseline" {
		if centralBaseline(b.Parent.Style) {
			name = "central"
		} else {
			name = "alphabetic"
		}
		if _, ok := parent.LineStyle().BaselinePosition("romn", parent.Sideways); !ok {
			if _, ok = b.Style.LineStyle().BaselinePosition("romn", parent.Sideways); !ok {
				name = ""
			}
		}
	}
	switch name {
	case "-webkit-baseline-middle":
		return (size.drop - size.rise) / 2
	case "middle":
		if _, ok := parent.LineStyle().BaselinePosition("romn", parent.Sideways); ok {
			break
		}
		// Chrome halves the two apart, and rounds the first to a 64th.
		up += unit(math.Round(e.faces.XHeight(parent.Style)*32)) - (size.rise-size.drop)/2
		if centralBaseline(b.Parent.Style) {
			line := e.leading(parent)
			up += (line.rise - line.drop) / 2
		}
		return up
	case "text-top":
		return up + e.glyphs(parent).rise - size.rise
	case "text-bottom":
		return up + size.drop - e.glyphs(parent).drop
	}
	if name != "" {
		own := unit(0)
		if b.Kind == Inline {
			own = e.fontBaseline(&b.Style.Inherited, name)
		} else {
			switch name {
			case "middle", "central", "mathematical":
				own = (size.rise - size.drop) / 2
			case "hanging":
				own = size.rise
			case "ideographic":
				own = -size.drop
			case "alphabetic":
				if centralBaseline(b.Parent.Style) {
					own = -size.drop
				}
			}
		}
		return up + e.fontBaseline(parent, name) - own
	}
	if b.Kind == Inline && centralBaseline(b.Parent.Style) && centralBaseline(b.Style) {
		// Line coordinates are alphabetic. Align the two font centers
		// before applying any explicit baseline shift.
		line := e.leading(parent)
		up += (line.rise - line.drop - size.rise + size.drop) / 2
	}
	return up
}

// lift returns the height of a box's baseline above the line's. A box
// aligned with the top or bottom of the line has no fixed height, so it and
// the boxes inside it are measured from its own baseline and it is returned
// as their anchor. size is the box's own, for an atomic box.
func (e *engine) lift(b *Box, size *extent) (up unit, anchor *Box) {
	for i := 0; i <= len(b.Chain); i++ {
		k := b
		if i < len(b.Chain) {
			k = b.Chain[i]
		}
		if k.Kind != Inline && k.Kind != Atomic {
			continue
		}
		switch k.Style.BaselineShift {
		case "top", "bottom", "center":
			up, anchor = 0, k
			continue
		}
		own := size
		if k != b || own == nil {
			line := e.leading(&k.Style.Inherited)
			own = &line
		}
		up += e.raise(k, *own)
	}
	return up, anchor
}

// align sets how high each item sits on a line and returns the line's
// extent, which is at least the strut's.
func align(items []Item, strut extent) extent {
	line := strut
	var anchored map[*Box]extent
	for _, it := range items {
		if it.hollow {
			continue
		}
		if it.anchor == nil {
			line = line.join(it.extent.shift(it.up))
			continue
		}
		if anchored == nil {
			anchored = map[*Box]extent{}
		}
		size := it.extent.shift(it.up)
		if old, ok := anchored[it.anchor]; ok {
			size = size.join(old)
		}
		anchored[it.anchor] = size
	}
	// Resolve the two edges before splitting any remaining space for
	// centered boxes. The result must not depend on map iteration order.
	var top, bottom, center unit
	for b, size := range anchored {
		height := size.rise + size.drop
		switch b.Style.BaselineShift {
		case "top":
			top = max(top, height)
		case "bottom":
			bottom = max(bottom, height)
		case "center":
			center = max(center, height)
		}
	}
	line.drop = max(line.drop, top-line.rise)
	line.rise = max(line.rise, bottom-line.drop)
	if spare := center - line.rise - line.drop; spare > 0 {
		line.rise += spare / 2
		line.drop += spare - spare/2
	}
	for i := range items {
		it := &items[i]
		if it.anchor == nil {
			continue
		}
		it.shift = line.anchorShift(anchored[it.anchor], it.anchor.Style.BaselineShift)
		it.up += it.shift
	}
	return line
}

func (line extent) anchorShift(size extent, edge string) unit {
	switch edge {
	case "center":
		return (line.rise - line.drop - size.rise + size.drop) / 2
	case "top":
		return line.rise - size.rise
	case "bottom":
		return size.drop - line.drop
	}
	return 0
}

// inlineRects joins each inline box's items on a line into one rectangle,
// as tall as the box's font and its own vertical padding and border. It moves
// the items in boxes with relative positions, in a content area w wide and h
// high, and the lines keep the room that they had.
func (e *engine) inlineRects(lines []Line, w, h unit, vertical bool) []InlineRect {
	var out []InlineRect
	// Keep the last rectangle of each inline across lines so the painter
	// can tell which edges to omit without searching the other lines.
	index := map[*Box]int{}
	// Text put in another order can leave a box in pieces along a line, with
	// something else between them. open is the boxes on the line so far, and
	// parted those that something has come after.
	var open []*Box
	var order []int
	parted := map[*Box]bool{}
	for n, line := range lines {
		open = open[:0]
		clear(parted)
		// The items of a line that is not all left to right are kept in the
		// order they are read in, so go through them as they are seen.
		seen := line.Items
		if !slices.IsSortedFunc(seen, func(a, b Item) int { return cmp.Compare(a.X, b.X) }) {
			order = order[:0]
			for k := range seen {
				order = append(order, k)
			}
			slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(seen[a].X, seen[b].X) })
		} else {
			order = nil
		}
		// In bidi lines a fragment may start visually after its first
		// logical item. Paint all backgrounds before those items.
		bidi := order != nil && (line.RTL || slices.ContainsFunc(seen, func(it Item) bool { return it.level%2 != 0 }))
		for k := range seen {
			if order != nil {
				k = order[k]
			}
			it := &line.Items[k]
			if it.Width != 0 {
				for _, b := range open {
					if !slices.Contains(it.Chain, b) {
						parted[b] = true
					}
				}
			}
			for _, b := range it.Chain {
				if b.Style.Position == "relative" {
					shift := relative(b, w, h)
					if vertical {
						if b.Style.BottomUp {
							shift = pt(-shift.Y, shift.X)
						} else {
							shift = pt(shift.Y, -shift.X)
						}
					}
					it.moved = it.moved.Add(shift)
				}
				left, right := line.Left+it.X+it.moved.X, line.Left+it.X+it.Width+it.moved.X
				i, continued := index[b]
				if continued && out[i].Line == n && (!parted[b] || it.Width == 0 && left == out[i].Rect.Max.X) {
					r := &out[i].Rect
					r.Min.X, r.Max.X = min(r.Min.X, left), max(r.Max.X, right)
					continue
				}
				// The piece on the side the box starts at keeps that edge.
				piece := continued && out[i].Line == n
				started := piece && b.Style.RTL && !out[i].noStart
				if piece {
					delete(parted, b)
				} else {
					open = append(open, b)
				}
				up, anchor := e.lift(b, nil)
				if anchor != nil {
					up += it.shift
				}
				look := b.styled(it.lined)
				u, font := used(look, 0), e.glyphs(&look.Style.Inherited)
				if b.Style.TrimStart || b.Style.TrimEnd {
					edge := e.textEdge(&look.Style.Inherited)
					over, under := b.Style.TrimStart, b.Style.TrimEnd
					if vertical && !b.Style.VerticalRL && !b.Style.BottomUp {
						over, under = under, over
					}
					if over {
						font.rise = edge.rise
					}
					if under {
						font.drop = edge.drop
					}
				}
				above, below := 0, 2
				if vertical {
					above, below = 1, 3
					if b.Style.BottomUp {
						above, below = 3, 1
					}
				}
				baseline := line.Top + line.Ascent - up + it.moved.Y
				if line.Empty {
					baseline += font.rise
				}
				// Each piece of a box that clones its decoration has every edge.
				cut := continued && !b.Style.Cloned
				if cut {
					out[i].noEnd = true
				}
				if piece && b.Style.RTL {
					out[i].noStart, out[i].noEnd = true, false
				}
				index[b] = len(out)
				first := k
				if bidi {
					first = 0
				}
				out = append(out, InlineRect{Box: b, Line: n, lined: it.lined, firstItem: first, noStart: cut && !started, noEnd: piece && b.Style.RTL, Rect: rect{
					Min: pt(left, baseline-font.rise-u.pad[above]-u.border[above]),
					Max: pt(right, baseline+font.drop+u.pad[below]+u.border[below]),
				}})
			}
		}
	}
	return out
}
