package paint

import (
	"image/color"
	"testing"
)

func TestGradientHints(t *testing.T) {
	stops := func(hint float64) []ColourStop {
		g := Gradient{Stops: []ColourStop{{Colour: color.RGBA{A: 255}}, {Hint: true, Position: hint}, {Position: 1, Colour: color.RGBA{R: 200, A: 255}}}}
		g.ResolveStops(1)
		return g.Stops
	}
	if got := stops(.5); len(got) != 2 {
		t.Error("a hint in the middle changes nothing", got)
	}
	if got := stops(0); len(got) != 3 || got[1].Colour.R != 200 {
		t.Error("at the start", got)
	}
	if got := stops(1); len(got) != 3 || got[1].Colour.R != 0 {
		t.Error("at the end", got)
	}
	got := stops(.25)
	if half := got[hintSteps/2]; half.Colour.R != 100 || half.Position < .249 || half.Position > .251 {
		t.Error("half mixed", half)
	}
}
