package main

import (
	"bytes"
	"context"
	"image"
	"image/gif"

	"github.com/elsebrowser/else/internal/lib/content"
)

// gifImages decodes the first frame of a GIF, which macOS does in the app.
type gifImages struct{}

func (gifImages) Formats() []string { return []string{"image/gif"} }

func (gifImages) Decode(_ context.Context, doc *content.Document, pixels, _ int) image.Image {
	size, err := gif.DecodeConfig(bytes.NewReader(doc.Body))
	if err != nil || !content.Fits(image.Pt(size.Width, size.Height), pixels) {
		return nil
	}
	img, err := gif.Decode(bytes.NewReader(doc.Body))
	if err != nil {
		return nil
	}
	return img
}
