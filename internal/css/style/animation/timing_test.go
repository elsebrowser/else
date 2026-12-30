package animation

import "testing"

func TestReverseTiming(t *testing.T) {
	first := Timing{Duration: 8, Easing: "linear"}
	first.Start(0, nil)
	for _, tc := range []struct{ delay, begin float64 }{{-4, 1}, {4, 6}} {
		next := Timing{Duration: 8, Delay: tc.delay, Easing: "linear"}
		next.Start(2, &first)
		if next.Begin != tc.begin || next.Duration != 2 || next.Progress(tc.begin+1) != .5 || !next.Ended(tc.begin+2) {
			t.Fatal(next)
		}
	}
}
