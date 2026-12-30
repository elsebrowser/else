package box_test

import "testing"

// A run-in goes on the first line of the block after it, and is a block itself
// if there is none.
func TestRunIn(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		x, y         int // of the text after the run-in
	}{
		{"block", `<div class=r>ab</div> <div><b id=x>c</b></div>`, 20, 0},
		{"float between", `<div class=r>ab</div><p style="float:right">f</p><div><b id=x>c</b></div>`, 20, 0},
		{"text", `<div class=r>ab</div><b id=x>c</b>`, 0, 20},
		{"new formatting context", `<div class=r>ab</div><div style="display:flow-root"><b id=x>c</b></div>`, 0, 20},
		{"with a block in it", `<div class=r><p>ab</p></div><div><b id=x>c</b></div>`, 0, 20},
		{"second", `<div class=r>ab</div><div class=r>ab</div><div><b id=x>c</b></div>`, 20, 20},
	} {
		_, g := lay(t, `<style>*{margin:0;font:10px/20px monospace}.r{display:run-in}</style><body>`+tc.markup, 300)
		if at := g["x"].Bounds.Min; at.Y/20 != tc.y/20 || (at.X > 0) != (tc.x > 0) {
			t.Errorf("%s: at %v, want x %d y %d", tc.name, at, tc.x, tc.y)
		}
	}
}
