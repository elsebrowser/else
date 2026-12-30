package raster

import (
	"context"
	"image"

	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/image/draw"
)

// lettered paints a background where the text in its element is.
func (p *Painter) lettered(ctx context.Context, target *Canvas, cmd *paint.Command, region image.Rectangle, origin image.Point, factor float64) {
	pixels := func(r image.Rectangle) image.Rectangle {
		return image.Rectangle{Min: scaledPoint(r.Min, factor), Max: scaledPoint(r.Max, factor)}.Sub(origin)
	}
	commands := cmd.Letters.Commands
	if cmd.Letters.Text != nil {
		commands = append(commands[:len(commands):len(commands)], cmd.Letters.Text.Commands...)
	}
	var text image.Rectangle
	for i := range commands {
		text = text.Union(pageBounds(&commands[i]))
	}
	area := pixels(pageBounds(cmd).Intersect(text)).Intersect(target.Image.Bounds())
	if area.Empty() {
		return
	}
	letters := &Canvas{Image: p.letters.surface(area)}
	for i := range commands {
		l := &commands[i]
		if pixels(pageBounds(l)).Overlaps(area) {
			p.place(ctx, letters, l, region, origin, factor)
		}
	}
	filled := &Canvas{Image: p.filled.surface(area)}
	own := *cmd
	own.Letters = nil
	p.place(ctx, filled, &own, region, origin, factor)
	draw.DrawMask(target.Image, area, filled.Image, area.Min, letters.Image, area.Min, draw.Over)
}
