package box_test

import "testing"

// A positioned inline box is painted after the rest of its lines, or before them
// if its z-index is negative.
func TestInlineOrder(t *testing.T) {
	for z, want := range map[string]string{"-1": "BAC", "0": "ACB", "auto": "ACB", "1": "ACB"} {
		r, _ := lay(t, `<p>A<b style="position:relative;z-index:`+z+`">B</b>C</p>`, 800)
		got := ""
		for _, c := range r.Paint(nil).Commands {
			got += c.Text
		}
		if got != want {
			t.Errorf("z-index %s paints %s, want %s", z, got, want)
		}
	}
	r, _ := lay(t, `<p><u style="background:white"><b style="position:relative;z-index:-1">B</b></u></p>`, 800)
	seen := false
	for _, c := range r.Paint(nil).Commands[1:] {
		if seen = seen || c.Text == "B"; c.Text == "" && c.Colour.R == 255 && !seen {
			t.Error("the background around a box behind it is painted first")
		}
	}
}

// Rows that are a share of a height that comes from the content don't change it.
func TestShareOfContentHeight(t *testing.T) {
	for _, display := range []string{"grid", "grid-lanes"} {
		for _, share := range []string{"60%", "140%"} {
			_, g := lay(t, `<div id=x style="display:`+display+`;grid-template-rows:`+share+`"><p style="margin:0;height:50px"></p></div>`, 800)
			if got := g["x"].Bounds.Dy(); got != 50 {
				t.Errorf("%s with a row of %s is %d tall, want 50", display, share, got)
			}
		}
	}
}
