package box

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func gaugeValue(n *html.Node) (float64, color.RGBA) {
	number := func(name string, fallback float64) float64 {
		raw, _ := state.Attr(n, name)
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return fallback
		}
		return v
	}
	ink := color.RGBA{0, 108, 223, 255}
	lo, hi, v := 0.0, number("max", 1), number("value", 0)
	switch n.DataAtom {
	case atom.Input:
		lo, hi = number("min", 0), number("max", 100)
		v = number("value", lo/2+hi/2)
	case atom.Progress:
		if hi <= 0 {
			hi = 1
		}
	case atom.Meter:
		return meterLevel(n)
	}
	if hi <= lo {
		return 0, ink
	}
	return (min(hi, max(lo, v)) - lo) / (hi - lo), ink
}

// gauge draws from inline-start, reversing the track and thumb together.
func (p *painter) gauge(k piece, bounds image.Rectangle) {
	if bounds.Empty() {
		return
	}
	n, c := k.f.Box.Node, k.f.Box.Style
	fraction, ink := gaugeValue(n)
	length, thick, reverse := bounds.Dx(), bounds.Dy(), startsRight(c)
	if c.Sideways {
		length, thick, reverse = thick, length, startsBottom(c)
	}
	draw := func(start, end, height int, colour color.RGBA) {
		if start >= end || height <= 0 {
			return
		}
		if reverse {
			start, end = length-end, length-start
		}
		top := (thick - height) / 2
		r := image.Rect(start, top, end, top+height)
		if c.Sideways {
			r = image.Rect(top, start, top+height, end)
		}
		cmd := paint.Command{Node: n, Bounds: r.Add(bounds.Min), Colour: colour}
		if !c.NoAppearance {
			radius := min(height, end-start) / 2
			cmd.Box = &paint.Box{}
			for i := range cmd.Box.Corners {
				cmd.Box.Corners[i] = image.Pt(radius, radius)
			}
		}
		p.emit(k.inner, cmd)
	}
	track := color.RGBA{218, 222, 227, 255}
	if n.DataAtom == atom.Input {
		thumb := min(length, thick, scaled(px(16), c.Magnified()).Round())
		at := int(math.Round(float64(length-thumb) * fraction))
		if !c.NoAppearance {
			rail := max(1, thumb/3)
			draw(0, length, rail, track)
			draw(0, at+thumb/2, rail, ink)
		}
		draw(at, at+thumb, thumb, ink)
		return
	}
	height := thick
	if !c.NoAppearance {
		height = max(1, thick/2)
	}
	draw(0, length, height, track)
	draw(0, int(math.Round(float64(length)*fraction)), height, ink)
}
