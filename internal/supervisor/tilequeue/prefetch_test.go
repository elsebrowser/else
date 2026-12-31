package tilequeue

import (
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestPrefetch(t *testing.T) {
	grid := ipc.TileGrid{TileSize: 512, Rows: 16}
	for _, tc := range []struct{ height, normal, fast int }{{900, 2, 5}, {1024, 2, 5}, {1025, 3, 6}, {8192, 15, 15}} {
		policy := Prefetch(tc.height, grid)
		first, last := policy.Bands[0], policy.Bands[len(policy.Bands)-1]
		if policy.MaxInFlight != PixelSlots || policy.FlightBytes < PixelSlots*(4<<20) || policy.RetainedBytes < last.Bytes {
			t.Fatalf("inconsistent host limits: %+v", policy)
		}
		if first.Rows != tc.normal || last.Rows != tc.fast || last.Bytes < first.Bytes {
			t.Fatalf("height %d: %+v", tc.height, policy)
		}
	}
	for _, tc := range []struct {
		speed     float64
		rows, mib int
	}{
		{0, 2, 96}, {5625, 2, 96}, {5625.1, 2, 128}, {6400, 2, 128}, {6401, 3, 128}, {9601, 4, 128}, {20000, 5, 128},
	} {
		plan := Prefetch(900, grid)
		selected := plan.Bands[0]
		for _, band := range plan.Bands[1:] {
			if tc.speed <= band.Above {
				break
			}
			selected = band
		}
		if selected.Rows != tc.rows || selected.Bytes != tc.mib<<20 {
			t.Fatalf("speed %g: %+v", tc.speed, selected)
		}
	}
	grid.Rows = 1
	if Prefetch(900, grid) != nil {
		t.Fatal("no rows to warm")
	}
}
