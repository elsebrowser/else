package ipc

import (
	"image"
	"math"
)

// GridFor keeps a full RGBA tile at or below 4 MiB even at high zoom. Derive
// every edge in document space, just as raster.Painter does.
func GridFor(bounds image.Rectangle, factor float64) TileGrid {
	side := 512
	for side > 64 && float64(side)*factor > 1024 {
		side /= 2
	}
	count := func(n int) int {
		cells := 1 + (n-1)/side
		// A narrow remainder can snap to zero pixels when zoomed out.
		if cells > 1 && math.Round(float64((cells-1)*side)*factor) == math.Round(float64(n)*factor) {
			cells--
		}
		return cells
	}
	return TileGrid{TileSize: side, Columns: count(bounds.Dx()), Rows: count(bounds.Dy())}
}

// TileBounds computes the expected rectangles from a validated layout,
// independently of coordinates reported by the renderer.
func TileBounds(bounds image.Rectangle, factor float64, r Request) (css, pixels image.Rectangle, ok bool) {
	grid := GridFor(bounds, factor)
	// Reject client-supplied sizes and indices before coordinate arithmetic.
	if r.TileSize != grid.TileSize || r.Column < 0 || r.Column >= grid.Columns || r.Row < 0 || r.Row >= grid.Rows {
		return image.Rectangle{}, image.Rectangle{}, false
	}
	side := grid.TileSize
	start := image.Pt(r.Column*side, r.Row*side)
	end := start.Add(image.Pt(side, side))
	if r.Column == grid.Columns-1 {
		end.X = bounds.Max.X
	}
	if r.Row == grid.Rows-1 {
		end.Y = bounds.Max.Y
	}
	css = image.Rectangle{Min: start, Max: end}
	snap := func(p image.Point) image.Point {
		return image.Pt(int(math.Round(float64(p.X)*factor)), int(math.Round(float64(p.Y)*factor)))
	}
	pixels = image.Rectangle{Min: snap(start), Max: snap(end)}
	if pixels.Empty() || pixels.Dx() > 1024 || pixels.Dy() > 1024 {
		return image.Rectangle{}, image.Rectangle{}, false
	}
	return css, pixels, true
}
