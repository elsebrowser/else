package grid

import (
	"strconv"
	"testing"
)

func TestGridTrackLimit(t *testing.T) {
	for _, n := range []int{MaxTracks, MaxTracks + 1} {
		var c GridStyle
		c.tracks("grid-template-columns", "repeat("+strconv.Itoa(n)+", 1px)", 0, 16, 0)
		want := n
		if n > MaxTracks {
			want = 0
		}
		if len(c.Columns) != want {
			t.Errorf("repeat(%d, 1px) produced %d tracks, want %d", n, len(c.Columns), want)
		}
	}
}
