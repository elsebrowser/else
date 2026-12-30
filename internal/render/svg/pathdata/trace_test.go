package pathdata

import "testing"

// A tilted ellipse through the ends of the line reaches as far as it would
// upright, once turned.
func TestTiltedArc(t *testing.T) {
	line := Trace("M0 0A10 20 90 0 1 40 0")[0]
	top := 0.
	for _, p := range line {
		top = min(top, p[1])
	}
	if top > -9.9 || top < -10.1 {
		t.Error("reaches", top)
	}
}

func TestMotionClosesOnlyExplicitEdges(t *testing.T) {
	for _, tc := range []struct {
		path   string
		points int
	}{{"M0 0L2 2", 2}, {"M0 0L2 2Z", 3}} {
		lines := Motion(tc.path)
		if len(lines) != 1 || len(lines[0]) != tc.points {
			t.Errorf("%s: %v", tc.path, lines)
		}
	}
}
