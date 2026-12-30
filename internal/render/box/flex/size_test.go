package flex

import (
	"slices"
	"testing"
)

func TestSizes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		items []Item
		space unit
		want  []unit
	}{
		{"freeze maximum", []Item{{Base: 10, Max: 12, Grow: 1}, {Base: 10, Max: 100, Grow: 1}}, 40, []unit{12, 28}},
		{"freeze minimum", []Item{{Base: 20, Min: 18, Max: 100, Shrink: 1}, {Base: 20, Max: 100, Shrink: 1}}, 30, []unit{18, 12}},
		{"exclude padding", []Item{{Base: 20, Max: 100, Pad: 10, Shrink: 1}, {Base: 20, Max: 100, Shrink: 1}}, 31, []unit{17, 14}},
		{"partial growth", []Item{{Base: 10, Max: 100, Grow: 0.5}}, 20, []unit{15}},
	} {
		got := Sizes(len(tc.items), tc.space, func(i int) *Item { return &tc.items[i] })
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestLineBalance(t *testing.T) {
	ends, width := Lines([]float64{4, 4, 4, 4}, 12, 0, true, 0)
	if !slices.Equal(ends, []int{2, 4}) || width != 8 {
		t.Errorf("ends %v, width %v", ends, width)
	}
}
