package gridtrack

import (
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/css/style/grid"
	"github.com/elsebrowser/else/internal/css/value"
)

func TestDensePlacement(t *testing.T) {
	for _, dense := range []bool{true, false} {
		first := Cell{X: -1, Y: -1, Cols: 2, Rows: 1}
		second := first
		last := Cell{X: -1, Y: -1, Cols: 1, Rows: 1}
		Place(slices.Values([]*Cell{&first, &second, &last}), 3, dense)
		want := 1
		if dense {
			want = 0
		}
		if last.X != 2 || last.Y != want {
			t.Errorf("dense=%t: last cell at (%d,%d)", dense, last.X, last.Y)
		}
	}
}

func TestLaneDirection(t *testing.T) {
	for _, reverse := range []bool{true, false} {
		p := NewPacker(2, nil, 1, 0, 0, false, reverse)
		a, b := Lane{Span: 1}, Lane{Span: 1}
		p.Choose(&a)
		p.Put(&a, 8)
		p.Choose(&b)
		p.Put(&b, 4)
		if (a.At == 1) != reverse || b.At == a.At || b.Start != 0 || p.Length() != 8 {
			t.Errorf("reverse=%t: %v %v", reverse, a, b)
		}
	}
}

func TestAutomaticRepeat(t *testing.T) {
	pattern := []grid.Track{{AutoFit: true, Fixed: value.Length{Set: true, Value: 10}}}
	tracks := Repeat(pattern, 32*64, 0, 0, 64)
	if len(tracks) != 3 {
		t.Fatalf("got %d tracks", len(tracks))
	}
	kept, lines := Collapse(tracks, []bool{true, false, true})
	if len(kept) != 2 || !slices.Equal(lines, []int{0, 1, 1, 2}) {
		t.Fatalf("got %d tracks, lines %v", len(kept), lines)
	}
}
