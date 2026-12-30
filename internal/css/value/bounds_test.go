package value

import (
	"math"
	"strconv"
	"testing"
)

func TestWholeIntLimits(t *testing.T) {
	r := Range{Low: -math.MaxFloat64, High: math.MaxFloat64}
	for text, want := range map[string]int{
		strconv.Itoa(math.MaxInt): math.MaxInt,
		"9223372036854775808":     math.MaxInt,
		"-9223372036854775809":    math.MinInt,
	} {
		if got, err := r.Whole(text); err != nil || got != want {
			t.Errorf("%q: got %d, %v, want %d", text, got, err, want)
		}
	}
}

func TestRange(t *testing.T) {
	r := Range{Low: 1, High: 64}
	for text, want := range map[string]float64{"2.5": 2.5, "0": 1, "-3": 1, "1e9": 64, "1e999": 64, "-1e999": 1, "+7": 7, ".5": 1} {
		if x, err := r.Number(text); err != nil || x != want {
			t.Errorf("%q: %v, %v", text, x, err)
		}
	}
	for _, text := range []string{"", "inf", "-Inf", "nan", "NaN", "infinity", "0x10", "1_0", "1px", " 1"} {
		if x, err := r.Number(text); err == nil {
			t.Errorf("%q read as %v", text, x)
		}
	}
	for text, want := range map[string]int{"12": 12, "99999999999999999999": 64, "-99999999999999999999": 1} {
		if n, err := r.Whole(text); err != nil || n != want {
			t.Errorf("%q: %v, %v", text, n, err)
		}
	}
	if _, err := r.Whole("1.5"); err == nil {
		t.Error("fraction read as whole")
	}
	if nan := 0.0; r.Clamp(nan/nan) != 1 {
		t.Error("NaN not clamped")
	}
}

func TestLiteralDimension(t *testing.T) {
	for _, tc := range []struct {
		text string
		want float64
		unit string
	}{
		{"12", 12, ""}, {"-1.5e2px", -150, "px"}, {".25%", .25, "%"}, {"2EM", 2, "em"}, {"3ms", 3, "ms"}, {"1e-2s", .01, "s"},
	} {
		if x, u, ok := Dimension(tc.text); !ok || x != tc.want || u != tc.unit {
			t.Errorf("%q: got %g %q, valid %t", tc.text, x, u, ok)
		}
	}
	for _, s := range []string{" 1", "1 ", "1 px", "2%px", "1%%", "px", "1e+", "1.2.3", "calc(2px)", "NaN"} {
		if _, _, ok := Dimension(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{" 1", "1 ", "1px", "1%", "1ms"} {
		if _, err := Number(s); err == nil {
			t.Errorf("accepted %q as a bare number", s)
		}
	}
}
