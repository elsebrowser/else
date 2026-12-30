package svg

import (
	"bytes"
	"image"
)

// Page paints a whole drawing that has HTML or text in it, on what is there
// already. The area of the drawing that view gives goes at a place, by its left,
// top, width and height. It is nil in a program that has no layout.
var Page func(dst *image.RGBA, data []byte, view []float64, at [4]float64, dark bool) bool

// written is whether a drawing has something in it that needs layout.
func written(data []byte) bool {
	return bytes.Contains(data, []byte("<text")) || bytes.Contains(data, []byte("<foreignObject"))
}
