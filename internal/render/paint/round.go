package paint

import (
	"image"

	"github.com/elsebrowser/else/internal/lib/affine"
)

// RoundClip is the box with round corners that an ancestor's overflow is
// clipped to. A command's own Clip already keeps to its bounds. Many commands
// share each one, so they never change.
type RoundClip struct {
	Bounds    image.Rectangle
	Corners   [4]image.Point
	Transform *affine.Matrix // from there to the page, if any
	Lines     [][2]float64   // in place of the box, the corners of an area of the page
	Outer     *RoundClip     // the next one that applies too
}

// Moved returns the same clips elsewhere on the page.
func (r *RoundClip) Moved(by image.Point) *RoundClip { return r.Placed(by, nil, nil) }

// Placed moves clips, then transforms them, and puts them inside others.
func (r *RoundClip) Placed(by image.Point, m *affine.Matrix, outer *RoundClip) *RoundClip {
	if r == nil {
		return outer
	}
	own := *r
	own.Bounds = own.Bounds.Add(by)
	if own.Lines != nil {
		shift := affine.Translate(float64(by.X), float64(by.Y))
		own.Lines = shift.Polygon(own.Lines)
		if m != nil {
			own.Lines = m.Polygon(own.Lines)
		}
		own.Outer = r.Outer.Placed(by, m, outer)
		return &own
	}
	if own.Transform != nil {
		t := own.Transform.Around(float64(by.X), float64(by.Y))
		own.Transform = &t
	}
	if m != nil {
		t := *m
		if own.Transform != nil {
			t = m.Mul(*own.Transform)
		}
		own.Transform = &t
	}
	own.Outer = r.Outer.Placed(by, m, outer)
	return &own
}
