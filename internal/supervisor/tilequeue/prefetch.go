package tilequeue

import "github.com/elsebrowser/else/internal/lib/ipc"

// PixelSlots reserves up to 16 MiB per tab through the last UI write.
const PixelSlots = 4

// Prefetch publishes the scroll policy once per layout. The host samples
// movement and clips the requested rows to the pixels it can actually keep.
func Prefetch(viewport int, grid ipc.TileGrid) *ipc.Prefetch {
	if viewport <= 0 || grid.TileSize <= 0 || grid.Rows <= 1 {
		return nil
	}
	rows := func(height int) int { return min(grid.Rows-1, (height+grid.TileSize-1)/grid.TileSize) }
	return &ipc.Prefetch{
		MaxInFlight: PixelSlots, RetainedBytes: 160 << 20, FlightBytes: 32 << 20,
		HorizonMS: 160, NormalRows: rows(viewport), FastRows: rows((5*viewport + 1) / 2),
		NormalBytes: 96 << 20, FastBytes: 128 << 20,
	}
}
