// Package raster paints into an in-memory, premultiplied RGBA pixel buffer.
package raster

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
)

// Canvas uses pixel coordinates measured from the top left.
type Canvas struct {
	Image *image.RGBA
}

// New returns a transparent canvas.
func New(width, height int) *Canvas {
	return &Canvas{Image: image.NewRGBA(image.Rect(0, 0, width, height))}
}

// Fill composites a solid colour over the rectangle, clipped to the canvas.
func (c *Canvas) Fill(rect image.Rectangle, colour color.Color) {
	draw.Draw(c.Image, rect, image.NewUniform(colour), image.Point{}, draw.Over)
}

func (c *Canvas) PNG(w io.Writer) error {
	return png.Encode(w, c.Image)
}
