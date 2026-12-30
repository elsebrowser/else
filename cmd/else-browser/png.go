package main

import (
	"context"
	"os"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/raster"
)

func exportPNG(c *client.Client, opts options, page *document.Page) error {
	display := graphics.Display{Width: opts.width, Density: float64(opts.scale) * opts.zoom}
	prepared, _, _, err := graphics.PrepareStaged(context.Background(), c, page, display, false)
	if err != nil {
		return err
	}
	list, err := prepared.LayoutZoom(opts.width, opts.zoom)
	if err != nil {
		return err
	}
	canvas, err := raster.Paint(list, list.Bounds, opts.scale)
	if err != nil {
		return err
	}
	f, err := os.Create(opts.png)
	if err != nil {
		return err
	}
	if err := canvas.PNG(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
