package layout

import (
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"
)

// anchorBackgrounds keeps still backgrounds in place as the page scrolls, on a
// layer of their own if they can have one.
func (p *Prepared) anchorBackgrounds(list *paint.List, height int) {
	still := 0
	for i := range list.Commands {
		for _, layer := range list.Commands[i].Layers {
			if layer.Fixed {
				still++
			}
		}
	}
	if height > 0 && still > 0 && !(p.BackdropLayers && splitBackdrop(list, height, still)) {
		list.ScrollDependent = true
		list.StickyOnly = nil
	}
}

// Only lift a fixed group directly above the canvas. Interleaved or scrolling
// backgrounds must still be composited in document paint order.
func splitBackdrop(list *paint.List, height, still int) bool {
	viewport := image.Rect(0, 0, list.Bounds.Dx(), height)
	if len(list.Commands) < 2 || viewport.Dy() > list.Bounds.Dy() {
		return false
	}
	canvas, group := list.Commands[0], list.Commands[1]
	if canvas.Node != nil || canvas.Colour.A != 255 || len(group.Layers) != still || group.Scroller != nil || group.Group != nil || group.Rounds != nil {
		return false
	}
	for _, layer := range group.Layers {
		if !layer.Fixed {
			return false
		}
	}
	area := group.Bounds.Intersect(list.Bounds)
	if group.Clip != nil {
		area = area.Intersect(*group.Clip)
	}
	if area.Empty() {
		return false
	}
	canvas.Bounds = viewport
	group.Bounds = viewport
	group.Clip = nil
	list.Backdrop = &paint.List{Zoom: list.Zoom, Bounds: viewport, Commands: []paint.Command{canvas, group}}

	// Preserve margins and clipping with opaque strips around a transparent
	// opening in the scrolling canvas. The first command supplies the tile hint.
	bounds := list.Bounds
	commands := make([]paint.Command, 1, 5)
	commands[0].Bounds = bounds
	for _, r := range []image.Rectangle{
		image.Rect(0, 0, bounds.Max.X, area.Min.Y),
		image.Rect(0, area.Max.Y, bounds.Max.X, bounds.Max.Y),
		image.Rect(0, area.Min.Y, area.Min.X, area.Max.Y),
		image.Rect(area.Max.X, area.Min.Y, bounds.Max.X, area.Max.Y),
	} {
		if !r.Empty() {
			commands = append(commands, paint.Command{Bounds: r, Colour: canvas.Colour})
		}
	}
	list.Commands = slices.Replace(list.Commands, 0, 2, commands...)
	return true
}
