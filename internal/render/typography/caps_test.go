package typography

import "testing"

// Small capitals are a whole number of CSS pixels, whatever the scale that
// they are drawn at.
func TestSmallCapitalsAreWholePixels(t *testing.T) {
	f := Faces{}
	for _, tc := range []struct{ size, optical, want float64 }{{16, 16, 11}, {15, 15, 11}, {14, 14, 10}, {30, 15, 22}} {
		_, got := f.Measure(Style{Size: tc.size, OpticalSize: tc.optical, Caps: "small-caps"}, "aaaa")
		if _, want := f.Measure(Style{Size: tc.want}, "AAAA"); got != want {
			t.Errorf("%vpx small capitals of a %vpx font are %v wide, want %v as at %vpx", tc.size, tc.optical, got, want, tc.want)
		}
	}
}
