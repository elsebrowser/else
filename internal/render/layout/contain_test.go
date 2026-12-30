package layout_test

import "testing"

func TestContainment(t *testing.T) {
	const start = `<!doctype html><style>body{margin:0;font:16px/20px sans-serif}</style>`
	const gap = 1 // from the top of a line to its text
	for _, c := range []struct {
		name, markup string
		y            int
	}{
		{"size", `<div style="contain:size">Inside<br>Inside</div><p style="margin:0">After`, 0},
		{"intrinsic size", `<div style="contain:size;contain-intrinsic-size:10px 70px">Inside</div><p style="margin:0">After`, 70},
		{"hidden contents", `<div style="content-visibility:hidden;contain-intrinsic-height:auto 30px">Inside</div><p style="margin:0">After`, 30},
		{"not on a line", `<span style="contain:size">Inside</span><p style="margin:0">After`, 20},
		{"inline size", `<div style="contain:inline-size">Inside</div><p style="margin:0">After`, 20},
		{"margins", `<div style="contain:layout"><p style="margin:15px 0">Inside</div><p style="margin:0">After`, 50},
	} {
		if y := place(t, start+c.markup, 300).text("After").Bounds.Min.Y - gap; y != c.y {
			t.Errorf("%s: %d, not %d", c.name, y, c.y)
		}
	}
	// What is positioned inside goes no further out than the contained box.
	l := place(t, start+`<div style="height:40px"></div><div style="contain:paint;height:90px"><b style="position:fixed;top:5px;left:0">Fixed</b></div>`, 300)
	if y := l.text("Fixed").Bounds.Min.Y - gap; y != 45 {
		t.Error("fixed", y)
	}
}
