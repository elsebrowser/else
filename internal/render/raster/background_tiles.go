package raster

import (
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"
)

// tileBackground keeps the pixels below the first moving object. A tile can
// start there on subsequent frames, even if the moving object is transparent.
// Each painter owns its copies. Never keep the caller's output buffer.
type tileBackground struct {
	end, bytes int
	tiles      map[image.Rectangle][]byte
}

// Only reuse an unbroken sequence of unchanged, ungrouped commands. Stop at
// text and effects so replay never has to resume partway through a layer.
func (b *tileBackground) update(old, next *paint.List) {
	end := 0
	if old != nil && old.Zoom == next.Zoom && old.Bounds == next.Bounds &&
		old.ScrollTop == next.ScrollTop && old.ScrollLeft == next.ScrollLeft {
		var c comparison
		// Bound the comparison work even for a large static document.
		for i := range min(64, len(old.Commands), len(next.Commands)) {
			cmd := &next.Commands[i]
			if cmd.Group != nil || cmd.Transform != nil || cmd.Text != "" || cmd.Backdrop != nil ||
				cmd.Layers != nil || cmd.Letters != nil || !c.equal(&old.Commands[i], cmd) {
				break
			}
			if cmd.Image != nil || cmd.Gradient != nil {
				end = i + 1
			}
		}
	}
	// A changed command before the saved boundary shortens the prefix.
	if end != b.end {
		*b = tileBackground{end: end}
	}
}

func (b *tileBackground) save(r image.Rectangle, pix []byte) {
	if len(b.tiles) >= 32 || len(pix)+b.bytes > 20<<20 {
		return
	}
	if b.tiles == nil {
		b.tiles = make(map[image.Rectangle][]byte)
	}
	b.tiles[r] = slices.Clone(pix)
	b.bytes += len(pix)
}
