package style

import (
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Styles keep the lengths that a page gave, whatever its zoom property says, as
// those are what scripts read and what other lengths are worked out from. Layout
// is given a copy with the lengths of what is zoomed multiplied by its zoom.

// zoomed takes on the zoom of an element inside another.
func (c *Computed) zoomed(parent *Computed) {
	c.Zoom = parent.Zoom
	if own, err := value.Number(c.SVGLine["zoom"]); err == nil && own > 0 {
		c.Zoom = own * parent.Magnified()
	}
	if c.Zoom == 1 {
		c.Zoom = 0
	}
}

// Magnified is how many times larger than usual the zoom property makes things.
func (c *Inherited) Magnified() float64 {
	if c.Zoom == 0 {
		return 1
	}
	return c.Zoom
}

// Zooms reports whether anything on the page is zoomed.
func (m Map) Zooms() bool {
	for n := range m {
		if m[n].Zoom != 0 {
			return true
		}
	}
	return false
}

// Magnified is how many times larger layout makes the lengths of an element. A
// drawing is zoomed as a whole, so what is in it is not zoomed again.
func (m Map) Magnified(n *html.Node) float64 {
	c, ok := m[n]
	if !ok {
		return 1
	}
	by := c.Magnified()
	for up := n.Parent; up != nil; up = up.Parent {
		if up.DataAtom != atom.Svg || up.Namespace != "svg" || up.Parent != nil && up.Parent.Namespace == "svg" && up.Parent.Data != "foreignObject" {
			continue
		}
		if n.Namespace == "svg" && (n.DataAtom != atom.Svg || n.Parent.Namespace == "svg" && n.Parent.Data != "foreignObject") {
			return 1
		}
		outer := m[up]
		return by / outer.Magnified()
	}
	return by
}

// Laid is the style of an element with its lengths as layout has them.
func (m Map) Laid(n *html.Node) Computed {
	c := m[n]
	if c.Zoom != 0 {
		c.magnify(m.Magnified(n))
	}
	return c
}

// ScrollZoom is how many times larger than what scripts say that a box is
// scrolled by. The page itself is scrolled in the pixels of its window.
func (m Map) ScrollZoom(n *html.Node) float64 {
	if n == nil || n.Parent == nil || n.Parent.Type == html.DocumentNode {
		return 1
	}
	return m.Magnified(n)
}

// Zoomed returns the styles to lay out, which are the same ones if nothing is
// zoomed. The Zoom of each is then how many times its lengths were multiplied.
func (m Map) Zoomed() Map {
	if !m.Zooms() {
		return m
	}
	out := make(Map, len(m))
	for n := range m {
		out[n] = m.Laid(n)
	}
	return out
}

// Enlarged returns the styles of a page that is all zoomed.
func (m Map) Enlarged(by float64) Map {
	out := make(Map, len(m))
	for n, c := range m {
		c.Zoom = c.Magnified() * by
		out[n] = c
	}
	return out
}

func each[T any](list []T, change func(*T)) []T {
	list = slices.Clone(list)
	for i := range list {
		change(&list[i])
	}
	return list
}

// magnify multiplies every length of a style. What it points to can be shared
// with other styles, so that is copied.
func (c *Computed) magnify(by float64) {
	was := c.Magnified()
	c.Inherited.magnify(by)
	c.ClipMargin *= by
	c.BorderImage = c.BorderImage.times(by)
	lengths := func(list ...*Length) {
		for _, l := range list {
			*l = l.Times(by)
		}
	}
	extents := func(list []paint.Extent) {
		for i := range list {
			list[i].Pixels *= by
		}
	}
	shape := func(s *Shape) *Shape {
		if s == nil {
			return nil
		}
		out := *s
		out.Zoom = by
		out.Round *= by
		extents(out.Insets[:])
		extents(out.Centre[:])
		extents(out.Radii[:])
		out.Corners = out.Corners.times(by)
		out.Commands = each(out.Commands, func(c *ShapeCommand) {
			extents(c.To[:])
			extents(c.Radii[:])
			c.Controls = each(c.Controls, func(p *ShapeControl) { extents(p.At[:]) })
		})
		out.Points = each(out.Points, func(p *[2]paint.Extent) { extents(p[:]) })
		return &out
	}
	point := func(p *[2]paint.Extent) *[2]paint.Extent {
		if p == nil {
			return nil
		}
		out := *p
		extents(out[:])
		return &out
	}
	tracks := func(list []Track) []Track {
		return each(list, func(t *Track) { lengths(&t.Min, &t.Fixed, &t.Fit) })
	}
	backgrounds := func(b *Backgrounds) {
		b.Zoom = by
		b.Images = each(b.Images, func(im *LayerImage) { im.Gradient = im.Gradient.Times(by) })
		b.Positions = each(b.Positions, func(p *ObjectPosition) { lengths(&p[0], &p[1]) })
		b.Sizes = each(b.Sizes, func(s *LayerSize) { lengths(&s.Width, &s.Height) })
	}
	inner := func(other *Computed) *Computed {
		if other == nil {
			return nil
		}
		out := *other
		out.magnify(by)
		return &out
	}

	lengths(&c.Width, &c.MaxWidth, &c.Height, &c.MinHeight, &c.MaxHeight, &c.ObjectPosition[0], &c.ObjectPosition[1])
	lengths(&c.IntrinsicWidth, &c.IntrinsicHeight, &c.ColumnWidth, &c.ColumnHeight, &c.BlockStep)
	lengths(&c.Basis, &c.MinWidth, &c.RowGap, &c.ColumnGap, &c.Lanes.Tolerance, &c.thickness.Length)
	lengths(&c.Left.Length, &c.Right.Length, &c.Top.Length, &c.Bottom.Length)
	for i := range c.Margin {
		lengths(&c.Margin[i], &c.Padding[i])
		c.Borders[i].Magnify(by)
	}
	c.ColumnRule.Magnify(by)
	c.Corners = c.Corners.times(by)
	c.Shadows = each(c.Shadows, func(s *Shadow) { s.magnify(by) })
	c.ShapeOutside = shape(c.ShapeOutside)
	c.ShapeMargin.Pixels *= by
	if c.ShapeImage != nil {
		im := *c.ShapeImage
		im.Gradient = im.Gradient.Times(by)
		c.ShapeImage = &im
	}
	c.ViewBox, c.ClipPath = shape(c.ViewBox), shape(c.ClipPath)
	if c.ClipRect != nil {
		rect := *c.ClipRect
		for i := range rect {
			rect[i].At *= by
		}
		c.ClipRect = &rect
	}
	c.Transform = c.Transform.Times(by)
	c.Origin, c.PerspectiveOrigin = point(c.Origin), point(c.PerspectiveOrigin)
	c.OriginZ *= by
	c.Perspective *= by
	c.Raise *= by
	if c.Outline.Width *= by; c.Outline.Width > 0 {
		c.Outline.Width = max(1, c.Outline.Width)
	}
	c.Outline.Offset *= by
	c.Columns, c.AutoColumns, c.Rows, c.AutoRows = tracks(c.Columns), tracks(c.AutoColumns), tracks(c.Rows), tracks(c.AutoRows)
	backgrounds(&c.Backgrounds)
	if c.Mask != nil {
		mask := *c.Mask
		backgrounds(&mask.Backgrounds)
		c.Mask = &mask
	}
	if c.Snap != nil {
		snap := *c.Snap
		for i := range snap.Margin {
			snap.Margin[i] *= by
			lengths(&snap.Padding[i])
		}
		c.Snap = &snap
	}
	if c.Backdrop != nil {
		backdrop := *c.Backdrop
		backdrop.Filters = each(backdrop.Filters, func(f *paint.Filter) { f.Blur *= by })
		c.Backdrop = &backdrop
	}
	c.Filters = each(c.Filters, func(f *paint.Filter) {
		f.Blur *= by
		if f.Shadow != nil {
			shadow := *f.Shadow
			shadow.Offset.X, shadow.Offset.Y = times(shadow.Offset.X, by), times(shadow.Offset.Y, by)
			shadow.Blur, shadow.Spread = shadow.Blur*by, times(shadow.Spread, by)
			f.Shadow = &shadow
		}
	})
	c.FirstLine, c.OnFirstLine = inner(c.FirstLine), inner(c.OnFirstLine)
	if c.Placeholder != nil {
		look := *c.Placeholder
		// It can have a zoom of its own, on top of the field's.
		look.magnify(by * look.Magnified() / was)
		c.Placeholder = &look
	}
}

func (c *Inherited) magnify(by float64) {
	c.Zoom = by
	c.BorderSpacing[0], c.BorderSpacing[1] = c.BorderSpacing[0].Times(by), c.BorderSpacing[1].Times(by)
	c.TextIndent.Length = c.TextIndent.Times(by)
	c.UnderlineOffset.Length = c.UnderlineOffset.Times(by)
	c.Line = c.Line.Times(by)
	c.TabLength *= by
	c.Size, c.OpticalSize = c.Size*by, c.OpticalSize*by
	c.LetterSpacing, c.WordSpacing = c.LetterSpacing*by, c.WordSpacing*by
	c.TextShadows = each(c.TextShadows, func(s *Shadow) { s.magnify(by) })
	c.Lines = each(c.Lines, func(l *TextLine) {
		// A line can be that of an element outside what is zoomed. What is in a
		// drawing is no larger, and so neither are the lines on it.
		if own := l.zoom; by != 1 && own != 0 {
			l.Thickness, l.Size, l.Offset = l.Thickness*own, l.Size*own, l.Offset*own
		}
	})
}

// times keeps a whole number of pixels, as some lengths are kept.
func times(pixels int, by float64) int { return int(math.Round(float64(pixels) * by)) }

// magnify leaves any border that there is at least a pixel wide.
func (s *Shadow) magnify(by float64) {
	s.X, s.Y, s.Spread, s.Blur = times(s.X, by), times(s.Y, by), times(s.Spread, by), s.Blur*by
}

func (c *Corners) times(by float64) *Corners {
	if c == nil {
		return nil
	}
	out := *c
	for i := range out {
		out[i][0], out[i][1] = out[i][0].Times(by), out[i][1].Times(by)
	}
	return &out
}

// times moves things further and leaves how it turns or stretches them. The
// distance that a perspective is seen from grows as well.
