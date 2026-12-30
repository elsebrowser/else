package columns

import (
	"testing"
)

func TestWidth(t *testing.T) {
	// Allow a rounding unit per column for fractional lengths only.
	for _, c := range []struct {
		available, width unit
		count            int
	}{
		{128, 65, 2}, {127, 64, 1}, {125, 65, 1}, {256, 0, 2},
	} {
		each, n, step := Width(c.available, 0, c.width, 2)
		if n != c.count || each != c.available/unit(c.count) || step != each {
			t.Errorf("%+v: got %v, %d, %v", c, each, n, step)
		}
	}
}

func TestBalance(t *testing.T) {
	got := Balance(1, 100, func(h unit) (bool, unit) {
		if h < 64 {
			return false, 64 - h
		}
		return true, 64
	})
	if got != 64 {
		t.Fatalf("height = %v", got)
	}
}
