package box

import (
	"math"

	"github.com/elsebrowser/else/internal/render/decoration"
)

// floats is the list of floats in one block formatting context, in that
// context's coordinates. Every block and line box in the context reads it,
// which is why a block's position has to be known before it is laid out.
type floats struct {
	list []placed
	// Lines of vertical text take the inline axis as X and the block axis as Y.
	// A float among them is laid out as it stands on the page, and turned.
	vertical, rl, up bool
}

type placed struct {
	rect    rect // margin box
	left    bool
	initial bool // exclusion made by an initial letter
	outline [][][2]float64
	margin  float64 // around the outline
}

// context is where a box sits in its block formatting context.
type context struct {
	floats *floats
	x, y   unit // content-box origin of the box in the context
	root   bool // the box established this context
	// cleared is the first box inside to go under a float, so that its margin
	// does not meet the top of this one.
	cleared *Box
	span    unit // the width of the columns around it, for a box across them all
}

// band narrows the span from l to r by the floats beside the rows from y.
func (fs *floats) band(l, r, y, h unit) (unit, unit) {
	return fs.span(l, r, y, h, false)
}

// Shapes only affect line boxes. Other floats still avoid the margin box.
func (fs *floats) span(l, r, y, h unit, inline bool) (unit, unit) {
	for _, f := range fs.list {
		if f.rect.Min.Y < y+max(h, 1) && f.rect.Max.Y > y && f.rect.Max.X > f.rect.Min.X {
			if inline && f.outline != nil {
				x0, x1 := f.extent(y, max(h, 1))
				if x0 < x1 {
					if f.left {
						l = max(l, x1)
					} else {
						r = min(r, x0)
					}
				}
			} else if f.left {
				l = max(l, f.rect.Max.X)
			} else {
				r = min(r, f.rect.Min.X)
			}
		}
	}
	return l, r
}

// over reports whether a float covers any of an area.
func (fs *floats) over(r rect) bool {
	for _, f := range fs.list {
		if !f.rect.Intersect(r).Empty() {
			return true
		}
	}
	return false
}

// beside reports whether a float on one side that takes any room is level
// with any of the height h down from y.
func (fs *floats) beside(y, h unit, left bool) bool {
	for _, f := range fs.list {
		if f.left == left && f.rect.Max.X > f.rect.Min.X && f.rect.Min.Y < y+max(h, 1) && f.rect.Max.Y > y {
			return true
		}
	}
	return false
}

// below returns the nearest float bottom under y.
func (fs *floats) below(y unit) (unit, bool) {
	next, ok := unit(0), false
	for _, f := range fs.list {
		if f.rect.Max.Y > y && (!ok || f.rect.Max.Y < next) {
			next, ok = f.rect.Max.Y, true
		}
	}
	return next, ok
}

// lower returns the next place under y where a line may have more room. It can
// be part of the way down a shape, which narrows a little at a time.
func (fs *floats) lower(y unit) (unit, bool) {
	next, ok := fs.below(y)
	for _, f := range fs.list {
		if f.outline != nil && f.rect.Min.Y <= y && f.rect.Max.Y > y {
			// A thousand steps are enough for the tallest shape.
			next = min(next, y+max(px(1), (f.rect.Max.Y-f.rect.Min.Y)/1024))
		}
	}
	return next, ok
}

// clear returns the bottom of the floats a box with this clear value avoids.
func (fs *floats) clear(side string) unit {
	y := -endless
	for _, f := range fs.list {
		if side == "both" || f.left == (side == "left") {
			y = max(y, f.rect.Max.Y)
		}
	}
	return y
}

// place finds room for a float of the given margin-box size at or below y,
// between the edges l and r of its containing block, and records it.
func (fs *floats) place(l, r, y unit, size point, left, initial bool) point {
	for _, f := range fs.list {
		if initial {
			if f.initial {
				y = max(y, f.rect.Max.Y)
			}
		} else if f.initial {
			if left == f.left {
				y = max(y, f.rect.Max.Y)
			}
		} else {
			y = max(y, f.rect.Min.Y)
		}
	}
	for {
		a, z := fs.band(l, r, y, size.Y)
		next, lower := fs.below(y)
		if z-a >= size.X || a == l && z == r || !lower {
			at := pt(a, y)
			if !left {
				at.X = z - size.X
			}
			// One too wide for its block still keeps off the floats that
			// are outside the block, and does not stick out of the block
			// beside a float on its own side.
			if area := (rect{Min: at, Max: at.Add(size)}); z-a < size.X && lower && (fs.over(area) || fs.beside(y, size.Y, left)) {
				y = next
				continue
			}
			fs.list = append(fs.list, placed{rect: rect{Min: at, Max: at.Add(size)}, left: left, initial: initial})
			return at
		}
		y = next
	}
}

// adrift is a float that has been laid out but not placed.
type adrift struct {
	frag *Fragment
	size point // of its margin box
}

func (e *engine) float(k *Box, w, h unit) adrift {
	f := e.layout(k, input{avail: w, height: h, forceW: -1, forceH: -1})
	size := f.Size.Add(pt(f.Margin[1]+f.Margin[3], f.Margin[0]+f.Margin[2]))
	return adrift{f, size}
}

// turned swaps the sides of a float for lines of vertical text.
func (a adrift) turned() adrift {
	a.size.X, a.size.Y = a.size.Y, a.size.X
	return a
}

// settle places the float at or below y in a block w wide.
func (a adrift) settle(ctx context, w, y unit) *Fragment {
	k := a.frag.Box.Style
	y += ctx.y
	if k.Clear == "left" || k.Clear == "right" || k.Clear == "both" {
		for _, f := range ctx.floats.list {
			if !f.initial && (k.Clear == "both" || f.left == (k.Clear == "left")) {
				y = max(y, f.rect.Max.Y)
			}
		}
	}
	at := ctx.floats.place(ctx.x, ctx.x+w, y, a.size, k.Float == "left", a.frag.Box.initialLetter())
	ctx.floats.list[len(ctx.floats.list)-1].wrap(a.frag, w)
	if ctx.floats.vertical {
		ctx.floats.turn(&ctx.floats.list[len(ctx.floats.list)-1])
		a.frag.Pos = at.Sub(pt(ctx.x, ctx.y)) // until upright moves it
		return a.frag
	}
	a.frag.Pos = at.Sub(pt(ctx.x, ctx.y)).Add(pt(a.frag.Margin[3], a.frag.Margin[0]))
	return a.frag
}

// turn takes the outline of a float to the axes of vertical text.
func (fs *floats) turn(f *placed) {
	high, wide := pixels(f.rect.Max.X-f.rect.Min.X), pixels(f.rect.Max.Y-f.rect.Min.Y)
	for _, line := range f.outline {
		for i, p := range line {
			if fs.rl {
				p[0] = wide - p[0]
			}
			if fs.up {
				p[1] = high - p[1]
			}
			line[i] = [2]float64{p[1], p[0]}
		}
	}
}

// upright puts a float among vertical lines at its place on the page, in a
// content area w wide and h high.
func (fs *floats) upright(k *Fragment, w, h unit) {
	x, y := k.Pos.Y, k.Pos.X
	if fs.rl {
		x = w - x - k.Margin[1] - k.Margin[3] - k.Size.X
	}
	if fs.up {
		y = h - y - k.Margin[0] - k.Margin[2] - k.Size.Y
	}
	k.Pos = pt(x+k.Margin[3], y+k.Margin[0])
}

// shape is the room a block's lines have once floats are taken out.
type shape struct {
	ctx    context
	width  unit
	height unit  // definite height of the block, or -1
	rtl    bool  // lines start at the right
	starts []int // the items that start a line, when they are chosen already
}

// at returns the left offset and width of a line starting at y.
func (s *shape) at(y, h unit) (unit, unit) {
	if s == nil || s.ctx.floats == nil {
		return 0, s.width
	}
	l, r := s.ctx.floats.span(s.ctx.x, s.ctx.x+s.width, s.ctx.y+y, h, true)
	if s.rtl {
		l = min(l, r) // A float wider than the block leaves no room past its near side.
	}
	return l - s.ctx.x, max(0, r-l)
}

// below returns where the line can move down to for more room.
func (s *shape) below(y unit) (unit, bool) {
	if s == nil || s.ctx.floats == nil {
		return 0, false
	}
	next, ok := s.ctx.floats.lower(s.ctx.y + y)
	return next - s.ctx.y, ok
}

// wrap resolves the outline once per placed float, relative to its margin box.
// Its containing block is w wide.
func (f *placed) wrap(k *Fragment, w unit) {
	c := k.Box.Style
	s := c.ShapeOutside
	if c.ShapeImage != nil {
		if k.Box.shape == nil && c.ShapeImage.Gradient == nil {
			return // until it loads, the float has no shape
		}
		f.margin = max(0, c.ShapeMargin.Of(pixels(w)))
		width := pixels(k.Size.X - k.Border[1] - k.Border[3] - k.Pad[1] - k.Pad[3])
		height := pixels(k.Size.Y - k.Border[0] - k.Border[2] - k.Pad[0] - k.Pad[2])
		x, y := pixels(k.Margin[3]+k.Border[3]+k.Pad[3]), pixels(k.Margin[0]+k.Border[0]+k.Pad[0])
		f.outline = [][][2]float64{}
		for _, r := range k.Box.pictured(width, height) {
			f.outline = append(f.outline, [][2]float64{{x + r.x0, y + r.y0}, {x + r.x1, y + r.y0}, {x + r.x1, y + r.y1}, {x + r.x0, y + r.y1}})
		}
		return
	}
	if s == nil || s.Kind == "url" {
		return
	}
	var in [4]float64 // from the border box
	for i := range in {
		switch border := pixels(k.Border[i]); s.Box {
		case "margin-box":
			in[i] = -pixels(k.Margin[i])
		case "half-border-box":
			in[i] = border / 2
		case "padding-box":
			in[i] = border
		case "content-box":
			in[i] = border + pixels(k.Pad[i])
		}
	}
	width, height := pixels(k.Size.X), pixels(k.Size.Y)
	if s.Kind == "" && c.Corners != nil {
		own := *s
		own.Corners = decoration.BoxCorners(c.Corners, width, height, in)
		s = &own
	}
	f.margin = max(0, c.ShapeMargin.Of(pixels(w)))
	f.outline = decoration.ShapeOutline(s, max(0, width-in[1]-in[3]), max(0, height-in[0]-in[2])).Lines
	if f.outline == nil {
		f.outline = [][][2]float64{}
	}
	x, y := pixels(k.Margin[3])+in[3], pixels(k.Margin[0])+in[0]
	for _, line := range f.outline {
		for i := range line {
			line[i][0] += x
			line[i][1] += y
		}
	}
}

// extent returns how far the shape and the margin around it reach on each side
// between two heights, within the float's margin box.
func (f placed) extent(y, h unit) (unit, unit) {
	top, bottom := pixels(y-f.rect.Min.Y), pixels(y+h-f.rect.Min.Y)
	wide := pixels(f.rect.Max.X - f.rect.Min.X)
	lo, hi := wide, 0.0
	side := func(a, b [2]float64) {
		if a[1] > b[1] {
			a, b = b, a
		}
		if a[1] >= bottom || b[1] <= top || a[1] == b[1] {
			return
		}
		slope := (b[0] - a[0]) / (b[1] - a[1])
		x := a[0] + slope*max(0, top-a[1])
		z := b[0] - slope*max(0, b[1]-bottom)
		lo, hi = min(lo, x, z), max(hi, x, z)
	}
	m := f.margin
	for _, line := range f.outline {
		if len(line) < 3 {
			continue
		}
		a := line[len(line)-1]
		for _, b := range line {
			if m == 0 {
				side(a, b)
				a = b
				continue
			}
			// The margin is what a disc covers as it goes along the side.
			if away := max(0, b[1]-bottom, top-b[1]); away < m {
				reach := math.Sqrt(m*m - away*away)
				lo, hi = min(lo, b[0]-reach), max(hi, b[0]+reach)
			}
			if long := math.Hypot(b[0]-a[0], b[1]-a[1]); long > 0 {
				x, y := (b[1]-a[1])/long*m, (a[0]-b[0])/long*m
				side([2]float64{a[0] + x, a[1] + y}, [2]float64{b[0] + x, b[1] + y})
				side([2]float64{a[0] - x, a[1] - y}, [2]float64{b[0] - x, b[1] - y})
			}
			a = b
		}
	}
	return f.rect.Min.X + units(max(lo, 0)), f.rect.Min.X + units(min(hi, wide))
}
