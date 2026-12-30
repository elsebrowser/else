package box_test

import "testing"

// The keywords that size a table cell. Its content needs from 50 to 100 pixels.
func TestCellKeywords(t *testing.T) {
	for _, tc := range []struct {
		style string
		want  int
	}{
		{"width:0;min-width:fit-content(80px)", 80},
		{"width:0;min-width:fit-content(80px);max-width:min-content", 80},
		{"width:0;min-width:fit-content(20px)", 50},
		{"width:0;min-width:max-content", 100},
		{"width:stretch(70px);padding-right:10px", 70},
		{"width:200px;max-width:stretch(90px)", 90},
	} {
		_, g := lay(t, `<style>*{margin:0;padding:0} table{border-spacing:0} p{float:left;width:50px;height:5px}</style><body><table><tr><td id=x style="`+tc.style+`"><p></p><p></p></td></tr></table>`, 800)
		if got := g["x"].Bounds.Dx(); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.style, got, tc.want)
		}
	}
}
