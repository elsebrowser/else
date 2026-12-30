package animation

import (
	"math"
	"testing"
)

func TestRotationAxes(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		add      bool
		degrees  float64
		axis     [3]float64
	}{
		{"x 0deg", "y 450deg", false, 225, [3]float64{0, 1, 0}},
		{"1 0 0 270deg", "2 0 0 90deg", true, 360, [3]float64{1, 0, 0}},
		{"x 90deg", "y 90deg", false, 70.5288, [3]float64{math.Sqrt(.5), math.Sqrt(.5), 0}},
		{"x 90deg", "y 90deg", true, 120, [3]float64{1 / math.Sqrt(3), 1 / math.Sqrt(3), 1 / math.Sqrt(3)}},
	} {
		text, ok := Rotate(tc.from, tc.to, .5, tc.add)
		r, valid := readRotation(text)
		if !ok || !valid || math.Abs(r.radians*180/math.Pi-tc.degrees) > 1e-4 {
			t.Errorf("%s and %s: got %s, want %g degrees", tc.from, tc.to, text, tc.degrees)
		}
		for i := range r.axis {
			if math.Abs(r.axis[i]-tc.axis[i]) > 1e-6 {
				t.Errorf("axis %v, want %v", r.axis, tc.axis)
				break
			}
		}
	}
}
