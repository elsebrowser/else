package layout_test

import "testing"

// The label a control draws belongs to it, so that it moves with a pinned bar.
func TestControlLabelNamesItsControl(t *testing.T) {
	l := build(t, `<div style="position:sticky;top:0"><select><option>One</select><input type=submit value=Two></div>`, 390)
	seen := 0
	for _, r := range runs(l) {
		if r.Node == nil || r.Node.Data != "select" && r.Node.Data != "input" {
			t.Errorf("%q belongs to %v", r.Text, r.Node)
		}
		seen++
	}
	if seen != 2 {
		t.Errorf("%d labels", seen)
	}
}
