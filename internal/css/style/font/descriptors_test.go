package font

import "testing"

func TestFaceSlopes(t *testing.T) {
	for value, want := range map[string][2]float64{"normal": {}, "oblique": {14, 14}, "oblique 10deg -5deg": {-5, 10}, "oblique 20deg": {20, 20}} {
		if got, ok := FaceSlopes(value); !ok || got != want {
			t.Errorf("%s: %v %v", value, got, ok)
		}
	}
	for _, value := range []string{"", "italic", "auto", "oblique 1deg 2deg 3deg", "oblique x"} {
		if _, ok := FaceSlopes(value); ok {
			t.Errorf("%q has slopes", value)
		}
	}
}
