package box

import (
	"image"
	"image/color"

	"github.com/elsebrowser/else/internal/render/paint"
)

// bullet draws the shape that marks a list item beside its first line. Shapes have
// the size and place Chrome gives them, which depend only on the font.
func (p *painter) bullet(f *Fragment, at spot) {
	s := &f.Box.Style.Inherited
	if n := f.Box.Style.Marker; n != nil {
		marker := p.page.Styles[n].Inherited
		s = &marker
	}
	if s.Invisible {
		return
	}
	edge := at.at.X + f.markerShift
	base, ok := f.firstBaseline()
	if !ok {
		base = f.Border[0] + f.Pad[0] + p.e.leading(s).rise
	}
	left, baseline := edge.Round(), (at.at.Y + base).Round()
	font := p.e.glyphs(s)
	ascent := font.rise.Round()
	cmd := paint.Command{Node: f.Box.Node, Colour: s.Fill()}
	reach := ascent * 2 / 3
	size := (reach + 1) / 2
	corner := image.Pt(left-reach-7, baseline-ascent+3*(ascent-reach)/2)
	if f.Box.Style.RTL {
		right := (edge + f.Size.X).Round()
		corner.X = right + reach + 7 - size
	}
	cmd.Bounds = image.Rectangle{Min: corner, Max: corner.Add(image.Pt(size, size))}
	corners := [4]image.Point{}
	for i := range corners {
		corners[i] = image.Pt((size+1)/2, (size+1)/2)
	}
	switch f.Box.Bullet {
	case "square":
	case "disc":
		cmd.Box = &paint.Box{Corners: corners}
	case "circle":
		cmd.Colour = color.RGBA{}
		cmd.Box = &paint.Box{Corners: corners, Border: [4]int{1, 1, 1, 1}, BorderColour: [4]color.RGBA{s.Fill(), s.Fill(), s.Fill(), s.Fill()}}
	}
	p.hit(f.Box, cmd.Bounds, at)
	if p.page.GeometryOnly {
		return
	}
	p.emit(at, cmd)
}
