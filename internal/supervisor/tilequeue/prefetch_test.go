package tilequeue

import (
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestPrefetch(t *testing.T) {
	grid := ipc.TileGrid{TileSize: 512, Rows: 16}
	for _, tc := range []struct{ height, normal, fast int }{{900, 2, 5}, {1024, 2, 5}, {1025, 3, 6}, {8192, 15, 15}} {
		policy := Prefetch(tc.height, grid)
		if policy.MaxInFlight != PixelSlots || policy.FlightBytes < PixelSlots*(4<<20) || policy.RetainedBytes < policy.FastBytes {
			t.Fatalf("inconsistent host limits: %+v", policy)
		}
		if policy.NormalRows != tc.normal || policy.FastRows != tc.fast || policy.FastBytes < policy.NormalBytes {
			t.Fatalf("height %d: %+v", tc.height, policy)
		}
	}
	grid.Rows = 1
	if Prefetch(900, grid) != nil {
		t.Fatal("no rows to warm")
	}
}
