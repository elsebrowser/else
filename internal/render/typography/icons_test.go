package typography

import "testing"

// The font is not loaded here, so only the menu arrow has a stand-in.
func TestIcon(t *testing.T) {
	var f Faces
	for _, tc := range []struct{ families, text, want string }{
		{"Arial", "arrow_drop_down", ""},
		{"'material icons'", "arrow_drop_down", "▾"},
		{"Material Icons", " arrow_drop_down ", "▾"},
		{"Material Icons", "arrow_forward", ""},
		{"Material Icons", "other", ""},
	} {
		if got := f.Icon(Style{}, tc.families, tc.text); got != tc.want {
			t.Errorf("%s in %s: got %q, want %q", tc.text, tc.families, got, tc.want)
		}
	}
}
