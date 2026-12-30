package box_test

import "testing"

// A drawing with a ratio and no size takes the space there is, and asks for none.
func TestFluidDrawing(t *testing.T) {
	for _, tc := range []struct {
		name, svg string
		want      int
	}{
		{"asks for nothing", "", 0},
		{"asks for its least height", "min-height:30px", 60},
		{"asks for its share of a picture", "width:10%", 300},
		{"as a block", "display:block;min-height:30px", 60},
		{"leaves room for its margins", "margin:0 5px;min-height:30px", 70},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, g := lay(t, `<style>*{margin:0}</style><body><div id=x style="width:max-content"><svg viewBox="0 0 2 1" style="`+tc.svg+`"></svg></div>`, 800)
			if got := g["x"].Bounds.Dx(); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}
