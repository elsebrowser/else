package style

import (
	"math"
	"testing"
)

func TestMotionGeometry(t *testing.T) {
	for _, tc := range []struct {
		path, distance string
		x, y           float64
	}{
		{"ray(90deg sides at center)", "50%", 150, 50},
		{"ellipse(50px 25px at center)", "25%", 100, 75},
		{"polygon(0 0,100px 0,100px 100px,0 100px)", "-25%", 0, 100},
		{"path('M10 10 H90')", "200%", 90, 10},
	} {
		var c Computed
		c.offsetProperty("offset-path", tc.path, 16)
		c.offsetProperty("offset-distance", tc.distance, 16)
		m := c.Route.Matrix(0, 0, 200, 100, 10, 10, 0, 0, 1)
		if math.Abs(m[2]-tc.x) > 0.05 || math.Abs(m[5]-tc.y) > 0.05 {
			t.Errorf("%s at %s got %v, want %v %v", tc.path, tc.distance, m, tc.x, tc.y)
		}
	}
}
