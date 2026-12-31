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
	// Send the speed thresholds with the layout so a scroll never waits
	// for another round trip. Grow the budget after one screen of projected
	// travel and add a row at each tile boundary up to 2.5 screens.
	const horizonMS = 160
	normal, fast := rows(viewport), rows((5*viewport+1)/2)
	plan := &ipc.Prefetch{
		MaxInFlight: PixelSlots, RetainedBytes: 160 << 20, FlightBytes: 32 << 20,
		IdleMS: horizonMS, SampleHz: 120,
		Bands: []ipc.ScrollBand{{Rows: normal, Bytes: 96 << 20}},
	}
	add := func(distance, count int) {
		plan.Bands = append(plan.Bands, ipc.ScrollBand{Above: float64(distance) * 1000 / horizonMS, Rows: count, Bytes: 128 << 20})
	}
	if normal == fast || viewport < normal*grid.TileSize {
		add(viewport, normal)
	}
	for n := normal; n < fast; n++ {
		add(n*grid.TileSize, n+1)
	}
	return plan
}
