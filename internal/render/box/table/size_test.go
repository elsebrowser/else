package table

import (
	"slices"
	"testing"
)

func TestColumnPercentages(t *testing.T) {
	cols := []Column{{Percent: 75, Max: 30}, {Percent: 40, Max: 20}, {Percent: 10}}
	LimitPercentages(cols)
	if cols[1].Percent != 25 || cols[2].Percent != 0 {
		t.Fatal(cols)
	}
	if _, w := Bounds(cols, true); w != 80 {
		t.Fatal(w)
	}
	if _, w := Bounds(cols, false); w != 50 {
		t.Fatal(w)
	}
	if got := Share(cols, 100); !slices.Equal(got, []unit{75, 25, 0}) {
		t.Fatal(got)
	}
}

func TestSpanningCell(t *testing.T) {
	cols := []Column{{Fixed: true, Min: 10, Max: 10}, {}, {}}
	Spread(cols, 31, 51)
	if cols[0].Max != 10 || cols[1].Min+cols[2].Min != 21 || cols[1].Max+cols[2].Max != 41 {
		t.Fatal(cols)
	}
}
