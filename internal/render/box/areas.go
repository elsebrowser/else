package box

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// areas records the parts of a picture that its image map gives to others, for
// the pointer and as links. The first of them that covers a point is on top.
func (p *painter) areas(k piece) {
	n := k.f.Box.Node
	if n == nil || n.DataAtom != atom.Img || k.f.Box.Style.Untouchable || k.f.Box.Style.Invisible {
		return
	}
	name, ok := strings.CutPrefix(attribute(n, "usemap"), "#")
	if !ok || name == "" {
		return
	}
	picture := k.f.decorated(k.own.at).Content()
	at := k.own
	at.narrow(picture)
	d := drawing{p: p, at: at}
	for _, area := range slices.Backward(p.mapped(name)) {
		lines := areaLines(attribute(area, "shape"), attribute(area, "coords"), picture.Size())
		on := nowhere()
		for _, corner := range lines {
			on.add(corner[0], corner[1])
		}
		if on.empty() {
			continue
		}
		d.touch(area, [][][2]float64{lines}, on, affine.Translate(float64(picture.Min.X), float64(picture.Min.Y)), true, true, 0)
		if p.page.Link != nil {
			if to := p.page.Link(area); to != nil {
				if bounds := at.visible(on.pixels().Add(picture.Min)); !bounds.Empty() {
					p.list.Links = append(p.list.Links, paint.Link{Node: area, URL: to, Bounds: bounds})
				}
			}
		}
	}
}

// mapped returns the areas of the first map with a name.
func (p *painter) mapped(name string) []*html.Node {
	if p.maps == nil {
		p.maps = map[string][]*html.Node{}
		for m := range p.page.Root.Descendants() {
			if m.DataAtom != atom.Map {
				continue
			}
			own := attribute(m, "name")
			if _, known := p.maps[own]; known {
				continue
			}
			p.maps[own] = nil
			for a := range m.Descendants() {
				if a.DataAtom == atom.Area {
					p.maps[own] = append(p.maps[own], a)
				}
			}
		}
	}
	return p.maps[name]
}

// areaLines returns the corners of an area of a picture, or none if it is
// nowhere. A circle has enough corners to look round.
func areaLines(shape, coords string, picture image.Point) (lines [][2]float64) {
	var at []float64
	for _, v := range strings.FieldsFunc(coords, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			f = 0
		}
		at = append(at, f)
	}
	switch strings.ToLower(shape) {
	case "default":
		w, h := float64(picture.X), float64(picture.Y)
		return [][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}}
	case "circle", "circ":
		if len(at) < 3 || at[2] <= 0 {
			return nil
		}
		for i := range 48 {
			y, x := math.Sincos(float64(i) * math.Pi / 24)
			lines = append(lines, [2]float64{at[0] + x*at[2], at[1] + y*at[2]})
		}
		return lines
	case "poly", "polygon":
		if len(at) < 6 {
			return nil
		}
		for i := 0; i+1 < len(at); i += 2 {
			lines = append(lines, [2]float64{at[i], at[i+1]})
		}
		return lines
	}
	if len(at) < 4 {
		return nil
	}
	return [][2]float64{{at[0], at[1]}, {at[2], at[1]}, {at[2], at[3]}, {at[0], at[3]}}
}
