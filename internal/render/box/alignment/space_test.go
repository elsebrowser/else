package alignment

import (
	"slices"
	"testing"
)

func TestDistribution(t *testing.T) {
	if got := Starts([]unit{2, 2, 2, 2}, 15, 0, "space-between"); !slices.Equal(got, []unit{0, 4, 8, 13}) {
		t.Fatal(got)
	}
	if got := Portions(10, []float64{1, 1, 1}); !slices.Equal(got, []unit{3, 4, 3}) {
		t.Fatal(got)
	}
}

func TestOverflow(t *testing.T) {
	if Offset("center", -10) != 0 || Offset("unsafe center", -10) != -5 {
		t.Fatal("unexpected default overflow alignment")
	}
	if CrossOffset("center", -10, false, false) != -5 || CrossOffset("safe center", -10, false, false) != 0 {
		t.Fatal("unexpected cross-axis overflow alignment")
	}
}
