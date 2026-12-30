package gridtrack

import (
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/css/style/grid"
)

func TestFitFlexibleTracks(t *testing.T) {
	flex := grid.Track{Flex: true, Fraction: 1}
	tracks := []grid.Track{flex, flex, flex}
	for _, tc := range []struct{ min, want []unit }{
		{[]unit{0, 0, 0}, []unit{3, 4, 3}},
		{[]unit{6, 0, 0}, []unit{6, 2, 2}},
	} {
		// Two gaps leave ten units. Rounding must preserve their sum.
		got := Fit(tracks, tc.min, nil, 12, 1, false)
		if !slices.Equal(got, tc.want) {
			t.Errorf("min %v got %v, want %v", tc.min, got, tc.want)
		}
	}
}
