package layout_test

import (
	"image"
	"testing"
)

// A rule is only its borders, so a page can take them away.
func TestHorizontalRule(t *testing.T) {
	const reset = `<style>body{margin:0}</style>`
	for markup, want := range map[string]image.Rectangle{
		`<hr>`:                             image.Rect(0, 8, 300, 10),
		`<hr style="width:98px">`:          image.Rect(100, 8, 200, 10),
		`<hr style="border:0;height:2px">`: {},
	} {
		var got image.Rectangle
		for _, c := range build(t, reset+markup, 300).Commands[1:] {
			got = got.Union(c.Bounds)
		}
		if got != want {
			t.Errorf("%s: painted %v, want %v", markup, got, want)
		}
	}
}
