package value

import "testing"

func TestRoundDownTrackWidth(t *testing.T) {
	l, ok := ParseLength("round(down, calc((100% - (4 * 16px)) / (4 + .2)), 1px)", 16, 16, 1280)
	if !ok || l.Evaluate(1216) != 274 {
		t.Fatalf("got %s", l.CSS())
	}
}

// Chrome makes a third of 960px written this way 319.984375px.
func TestPercentageIsSinglePrecision(t *testing.T) {
	third := Length{Set: true, Percent: true, Value: 33.333333333333336}
	if got := third.Laid(960); got >= 320 || got < 319.9999 {
		t.Errorf("a third of 960 is %v", got)
	}
	half := Length{Set: true, Percent: true, Value: 50}
	if got := half.Laid(960); got != 480 {
		t.Errorf("half of 960 is %v", got)
	}
}

func TestNonfiniteLengthsAfterPercentageResolution(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  float64
	}{
		{"min(-15px, calc(NaN * 1px + 0%))", 0},
		{"min(1px, -infinity * 1%)", -maxNumber},
		{"calc(infinity * 1px - infinity * 1%)", 0},
	} {
		length, ok := ParseLength(tc.input, 16, 16, 800)
		if got := length.Evaluate(200); !ok || got != tc.want {
			t.Errorf("%s: got %g (valid %t), want %g", tc.input, got, ok, tc.want)
		}
	}
}
