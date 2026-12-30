package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/grid"
)

type Lanes = grid.Lanes
type Track = grid.Track
type GridLine = grid.Line
type GridRange = grid.Range
type GridArea = grid.Area
type Subgrid = grid.Subgrid

const MaxTracks = grid.MaxTracks

func lineText(_ *Computed, v string) string { return grid.LineText(v) }

// computedLanes writes the two ways to reverse in their usual order.
func computedLanes(_ *Computed, value string) string {
	return strings.Replace(value, "track-reverse fill-reverse", "fill-reverse track-reverse", 1)
}
