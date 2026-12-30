package fontface

import "testing"

func TestWeights(t *testing.T) {
	for value, want := range map[string][2]int{
		"auto": {1, 1000}, "normal": {400, 400}, "200 900": {200, 900}, "calc(100 * 5)": {500, 500},
		"calc(2000) calc(0)": {400, 400}, "calc(0 / 0)": {400, 400},
	} {
		if low, high := Weights(value); [2]int{low, high} != want {
			t.Errorf("%s = %d to %d", value, low, high)
		}
	}
}
