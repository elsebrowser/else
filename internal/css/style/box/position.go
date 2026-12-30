// Package box holds CSS box dimensions, borders and flex alignment.
package box

import (
	"math"
	"strings"

	"github.com/elsebrowser/else/internal/css/value"
)

type Offset struct {
	value.Length
	Negative bool
}

// Used is the offset in pixels for a containing block of a size. It is false
// for auto.
func (d Offset) Used(base float64) (float64, bool) {
	return d.Resolve(base), d.Set && !d.Auto
}

func (d Offset) Resolve(base float64) float64 {
	value := d.Evaluate(base)
	if math.IsNaN(value) {
		return 0
	}
	// Insets can move a box far offscreen without increasing its size.
	// Leave room for arithmetic in layout's 26.6 coordinates.
	const limit = 1 << 20
	x := max(-limit, min(limit, value))
	if d.Negative {
		return -x
	}
	return x
}

// ClipRect is the rect() of the clip property: the top, right, bottom and left
// edges, measured from the top left of the border box.
type ClipRect [4]ClipEdge

// ClipEdge is one edge of a ClipRect. An auto edge is that of the border box.
type ClipEdge struct {
	At   float64
	Auto bool
}

func (d Offset) CSS() string {
	text := d.Length.CSS()
	if d.Negative && text != "" {
		if text[0] == 'c' {
			return "calc(-1 * " + text[4:]
		}
		return "-" + text
	}
	return text
}
func ParseOffset(v string, em, root float64, viewport int) (Offset, bool) {
	if v == "auto" {
		return Offset{}, true
	}
	raw, negative := strings.CutPrefix(v, "-")
	d, ok := value.ParseLength(raw, em, root, viewport)
	return Offset{d, negative}, ok
}
