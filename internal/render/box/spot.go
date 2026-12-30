package box

import (
	"image"
	"math"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html/atom"
)

// spot is where a fragment ends up on the page. Moving by whole pixels
// changes only its origin, so most pages need no matrix.
type spot struct {
	// depth is the space that the children of an element with perspective, or
	// that keeps its children's depth, are turned in. Scene is set for the second.
	depth *styles.TransformSpace
	scene *scene
	// part is the scene that this is in, and plane where in it.
	part  *scene
	plane *styles.TransformSpace
	// hidden is set when only the back of this is seen, and veiled when it is
	// for everything in the scene.
	hidden, veiled bool
	reference      *Fragment
	windowSize     point
	rowShift       point // row translation excluded from row group backgrounds
	// lost is what moving the boxes around this one to whole pixels took from
	// its place. How far a sticky box moves counts from where it was.
	lost  point
	shift point // accumulated sticky offsets and translations folded into at
	moved point // the part of shift that is translations
	stuck point // displacement from the normal flow position
	// item is set for a flex or grid item, and exact is from at to where
	// scripts see it. Items end where their container does, and the outermost
	// container starts on a whole pixel, as pages scroll by.
	item  bool
	exact point
	at    point          // of the border box, before the matrix
	m     *affine.Matrix // from there to the page
	// turned is set in what has a transform, even one that does nothing.
	turned bool
	clip   *image.Rectangle // on the page
	cuts   *cut             // the clip paths that are not boxes
	// rounds are the clips with round corners, on the page.
	rounds *paint.RoundClip
	// ink is the clip on what is painted inside an element with filters, which
	// may spread what its own surroundings clip. The filtered picture is then
	// clipped to outer.
	filtered   bool
	ink, outer *image.Rectangle
	// outerRounds are for the filtered picture too.
	outerRounds *paint.RoundClip
	// port is the visible part of the nearest box that scrolls, and hold the
	// inside of the box that holds what is in it, for sticky boxes.
	port *rect
	// snap is what scrolls it along each axis, for the areas that snap.
	snap    [2]*snapping
	nearest *styles.Computed // writing mode of the nearest scroll container
	hold    rect
	// root is set while overflow still belongs to the viewport.
	root bool
	// grid is what a table with captions clips its rows to.
	grid *image.Rectangle
}

// turn applies a fragment's own transform.
func (p spot) turn(f *Fragment) spot {
	if f.Box.Part == TableRow {
		p.rowShift = point{}
	}
	if f.Placed != nil {
		return p.place(f.Placed) // with its own transform
	}
	if c := f.Box.Style; f.Box.Node != nil && (c.Transform != nil || c.WillTransform()) {
		p.turned = true
	}
	if c := f.Box.Style; (c.Transform != nil || c.Deep() || p.depth != nil) && f.Box.Node != nil {
		start, size := point{}, f.Size
		if c.TransformBox == "content-box" || c.TransformBox == "fill-box" {
			start = pt(f.Border[3]+f.Pad[3], f.Border[0]+f.Pad[0])
			size = size.Sub(start).Sub(pt(f.Border[1]+f.Pad[1], f.Border[2]+f.Pad[2]))
		}
		w, h := pixels(size.X), pixels(size.Y)
		var m affine.Matrix
		if c.Route == nil && (c.Deep() || p.depth != nil || c.OriginZ != 0 && c.Transform != nil) {
			return p.enterSpace(c, p.at.Add(start), w, h)
		}
		p.depth, p.scene = nil, nil
		if c.OneSided && c.Transform != nil {
			_, own := c.ProjectIn(nil, nil, 0, 0, w, h)
			p.hidden = p.hidden || own.Away()
		}
		if route := c.Route; route != nil {
			x, y := w/2, h/2
			if c.Origin != nil {
				x, y = c.Origin[0].Of(w), c.Origin[1].Of(h)
			}
			at, box := f.Pos.Add(f.Shift), p.hold.Max.Sub(p.hold.Min)
			if parent := p.reference; f.Box.Out && (parent == nil || !holds(parent.Box)) {
				at, box = p.at, p.windowSize
			} else if parent != nil {
				route = route.WithCorners(parent.Box.Style)
				box = parent.Size
				if route.Box == "content-box" || route.Box == "padding-box" {
					left, top, right, bottom := parent.Border[3], parent.Border[0], parent.Border[1], parent.Border[2]
					if route.Box == "content-box" {
						left += parent.Pad[3]
						top += parent.Pad[0]
						right += parent.Pad[1]
						bottom += parent.Pad[2]
					}
					at = at.Sub(pt(left, top))
					box = box.Sub(pt(left+right, top+bottom))
				}
			}
			m = c.ApplyMotion(route.Matrix(pixels(at.X), pixels(at.Y), pixels(box.X), pixels(box.Y), w, h, x, y, c.Magnified()), w, h)
		} else {
			m = c.Transform.Matrix(w, h)
		}
		dx, dy := math.Round(m[2]), math.Round(m[5])
		if !m.Flat() {
			dx, dy = 0, 0 // It moves near points further than far ones.
		}
		by := pt(units(dx), units(dy))
		p.at = p.at.Add(by)
		p.shift = p.shift.Add(by)
		p.moved = p.moved.Add(by)
		if f.Box.Part == TableRow {
			p.rowShift = by
		}
		m[2] -= dx
		m[5] -= dy
		if m != affine.Translate(0, 0) {
			x, y := w/2, h/2
			if c.Origin != nil {
				x, y = c.Origin[0].Of(w), c.Origin[1].Of(h)
			}
			x, y = x+pixels(start.X), y+pixels(start.Y)
			m = m.Around(pixels(p.at.X)+x, pixels(p.at.Y)+y)
			if p.m != nil {
				m = p.m.Mul(m)
			}
			p.m = &m
		}
	}
	return p
}

// enterSpace turns an element in the space of its parent, or in one of its own.
func (p spot) enterSpace(c *styles.Computed, start point, w, h float64) spot {
	m, space := c.ProjectIn(p.depth, p.m, pixels(start.X), pixels(start.Y), w, h)
	if p.scene != nil {
		p.hidden = p.veiled
	}
	deep := c.Deep()
	if deep && p.scene == nil {
		p.veiled, p.scene = p.hidden, new(scene)
	}
	p.hidden = p.hidden || c.OneSided && space.Away()
	// Turning there and back leaves only rounding errors.
	if m.Flat() && math.Abs(m[0]-1) < 1e-9 && math.Abs(m[1]) < 1e-9 && math.Abs(m[3]) < 1e-9 && math.Abs(m[4]-1) < 1e-9 {
		dx, dy := math.Round(m[2]), math.Round(m[5])
		by := pt(units(dx), units(dy))
		p.at, p.shift, p.moved = p.at.Add(by), p.shift.Add(by), p.moved.Add(by)
		space = space.Moved(-dx, -dy)
		p.m = nil
		if x, y := m[2]-dx, m[5]-dy; math.Abs(x) > 1e-9 || math.Abs(y) > 1e-9 {
			p.m = new(affine.Translate(x, y))
		}
	} else {
		p.m = &m
	}
	if p.scene != nil {
		p.part, p.plane = p.scene, space
	}
	if p.depth = space; !deep {
		p.depth, p.scene = nil, nil
	}
	return p
}

// view gives the children of an element its perspective.
func (p spot) view(f *Fragment) spot {
	c := f.Box.Style
	if f.Box.Node == nil || !c.ViewedFrom() {
		return p
	}
	w, h := pixels(f.Size.X), pixels(f.Size.Y)
	x, y := w/2, h/2
	if o := c.PerspectiveOrigin; o != nil {
		x, y = o[0].Of(w), o[1].Of(h)
	}
	if p.depth == nil {
		p.depth = styles.Flattened(p.m)
	}
	p.depth = p.depth.Seen(pixels(p.at.X)+x, pixels(p.at.Y)+y, c.Perspective)
	return p
}

// turns reports whether a fragment's transform does more than move it.
func turns(f *Fragment) bool {
	c := f.Box.Style
	if c.Transform == nil || f.Placed != nil {
		return false
	}
	m := c.Transform.Matrix(pixels(f.Size.X), pixels(f.Size.Y))
	return m != affine.Translate(m[2], m[5]) || c.Deep()
}

// cut is a clip path, from the corner of a box, and those around it.
type cut struct {
	*paint.Outline
	at    image.Point
	m     *affine.Matrix
	outer *cut
}

// shapes returns the clip paths as they are seen from a point of the page.
func (c *cut) shapes(from image.Point) (out []*paint.Shape) {
	for ; c != nil; c = c.outer {
		s := &paint.Shape{Fill: true, EvenOdd: c.EvenOdd}
		for _, line := range slices.Concat(c.Lines, c.Letters) {
			moved := make([][2]float64, len(line))
			for i, q := range line {
				moved[i] = [2]float64{q[0] + float64(c.at.X), q[1] + float64(c.at.Y)}
			}
			if c.m != nil {
				moved = c.m.Polygon(moved)
			}
			s.Lines = append(s.Lines, measuredFrom(moved, from))
		}
		out = append(out, s)
	}
	return out
}

// measuredFrom measures some points from another.
func measuredFrom(line [][2]float64, from image.Point) [][2]float64 {
	for i := range line {
		line[i][0] -= float64(from.X)
		line[i][1] -= float64(from.Y)
	}
	return line
}

// cutsOf returns what cuts an area of the box off from its bounds on the page:
// its clip paths, and its own edges if it is turned.
func (p spot) cutsOf(area image.Rectangle, from image.Point) []*paint.Shape {
	out := p.cuts.shapes(from)
	if m := p.m; m != nil && (m[1] != 0 || m[3] != 0 || !m.Flat()) {
		out = append(out, &paint.Shape{Fill: true, Lines: [][][2]float64{measuredFrom(m.Polygon(affine.Corners(area)), from)}})
	}
	return out
}

// enter applies a fragment's own transform, clip-path and clip.
func (p spot) enter(f *Fragment) spot {
	c := f.Box.Style
	if grid := p.grid; grid != nil {
		// A caption is outside the box that its table clips to.
		if p.grid = nil; f.Box.Part != TableCaption {
			p.narrow(*grid)
		}
	}
	if f.Box.Node == nil {
		return p
	}
	if c.Snapped() || turns(f) {
		at := whole(snapPoint(p.at))
		by := p.at.Sub(at)
		p.lost, p.exact, p.at = p.lost.Add(by), p.exact.Add(by), at
	}
	p = p.turn(f)
	if state.Flagged(f.Box.Node, "view-transition-clip") {
		p.narrow(f.decorated(p.at).Bounds)
	}
	if c.ClipPath != nil {
		box := f.decorated(p.at)
		for c := range decoration.Clips(c) {
			area, outline := decoration.Clip(c, box)
			p.narrow(area)
			if outline != nil {
				p.cuts = &cut{outline, box.Bounds.Min, p.m, p.cuts}
			}
		}
	}
	if c.ClipRect != nil && f.Box.Out {
		p.narrow(decoration.RectClip(c.ClipRect, snap(f.bounds(p.at))))
	}
	if paint.Reach(c.Filters) > 0 {
		if p.outer = p.clip; p.filtered {
			p.outer = p.ink
		}
		p.outerRounds, p.rounds = p.rounds, nil
		p.filtered, p.ink = true, nil
	}
	return p
}

// contents applies a fragment's overflow, which clips what is inside it but
// not its own decoration.
func (p spot) contents(f *Fragment) spot {
	p.reference = f
	p = p.view(f)
	if f.Cropped {
		p.narrow(snap(f.bounds(p.at)))
	}
	c := f.Box.Style
	n := f.Box.Node
	if n == nil {
		return p
	}
	if f.Box.Control && n.DataAtom == atom.Select && c.NoAppearance {
		p.narrow(f.decorated(p.at).Content()) // with no arrow for its label to give way to
	}
	viewport := p.viewport(f)
	p.root = viewport && n.DataAtom == atom.Html && !c.ClipX && !c.ClipY && !c.Confined()
	if x, y := c.Clips(); (x || y) && !viewport {
		box := f.decorated(p.at)
		if x && y && c.Corners != nil {
			if r := decoration.InnerCorners(c, box); r != [4]image.Point{} {
				p.rounds = &paint.RoundClip{Bounds: box.PaddingBox(), Corners: r, Transform: p.m, Outer: p.rounds}
			}
		}
		clip := decoration.Overflow(c, box)
		if y && f.Box.Legend != nil && !c.Sideways {
			// Only the anonymous content box scrolls. Its top is below the legend.
			clip.Min.Y = max(clip.Min.Y, (p.at.Y + f.Border[0]).Round())
		} else if y && f.Caption != [2]unit{} {
			// A table's captions are outside the box that it clips to.
			grid := clip
			p.grid = &grid
			clip.Min.Y -= f.Caption[0].Round()
			clip.Max.Y += f.Caption[1].Round()
		}
		if x && y && p.m != nil && (p.m[1] != 0 || p.m[3] != 0 || !p.m.Flat()) {
			p.rounds = &paint.RoundClip{Bounds: clip, Transform: p.m, Outer: p.rounds}
		}
		p.narrow(clip)
	}
	return p
}

// viewport reports whether the overflow of a fragment belongs to the viewport.
func (p spot) viewport(f *Fragment) bool {
	n := f.Box.Node
	return p.root && n != nil && (n.DataAtom == atom.Html || f.Box.scrollsPage())
}

// narrow reduces the clip to an area in the fragment's own coordinates.
func (p *spot) narrow(area image.Rectangle) {
	area = p.bounds(area)
	reduce := func(clip *image.Rectangle) *image.Rectangle {
		less := area
		if clip != nil {
			less = area.Intersect(*clip)
		}
		return &less
	}
	p.clip = reduce(p.clip)
	if p.filtered {
		p.ink = reduce(p.ink)
	}
}

// bounds returns the area of the page that a rectangle covers.
func (p spot) bounds(r image.Rectangle) image.Rectangle {
	if p.m == nil {
		return r
	}
	return p.m.Bounds(r)
}

// apply clips and transforms a command laid out in the fragment's own
// coordinates.
func (p spot) apply(cmd paint.Command) paint.Command {
	if cmd.Clip == nil {
		cmd.Clip = p.clip
	} else {
		// A background that is larger than its box has a clip of its own.
		p.narrow(*cmd.Clip)
		cmd.Clip = p.clip
	}
	if p.m != nil {
		m := p.m.Around(-float64(cmd.Bounds.Min.X), -float64(cmd.Bounds.Min.Y))
		cmd.Transform = &m
	}
	if cmd.Mask == nil && cmd.Cut == nil {
		cmd.Rounds = p.rounds // which already clip what is in a group with those
	}
	return cmd
}
