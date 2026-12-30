package box_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
)

// Heights and places are those of Chrome 156.
func TestDetailsMarginsAndArrow(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>body{margin:0;font:16px/20px Arial}details{margin:16px 0}summary{margin:8px 0}p{margin:12px 0}</style>
<details id=28><summary>x</summary>t</details><p>y</p>
<details id=20 open><summary>x</summary></details><p>y</p>
<details id=52 open><summary>x</summary><p>t</p></details><p>y</p>
<details id=28><summary>x</summary></details><p>y</p>
<details id=66 style="display:flex;gap:30px;flex-direction:column"><summary>x</summary>t</details><p>y</p>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureViewport(400, 900)
	geometry, err := p.Measure(400, 900)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for n, g := range geometry {
		want, ok := state.Attr(n, "id")
		if !ok {
			continue
		}
		seen++
		if got := map[int]string{28: "28", 20: "20", 52: "52", 66: "66"}[g.Bounds.Dy()]; got != want {
			t.Errorf("height %d, want %s", g.Bounds.Dy(), want)
		}
	}
	if seen != 5 {
		t.Errorf("measured %d", seen)
	}
	r := styled(&page, p.Styles, nil, 400, 900)
	defer r.Close()
	texts, arrows := 0, 0
	for _, cmd := range r.Paint(nil).Commands[1:] {
		if cmd.Text == "x" {
			if texts++; cmd.Bounds.Min.X != 17 && cmd.Bounds.Min.X != 16 {
				t.Errorf("text at %v", cmd.Bounds)
			}
		} else if cmd.Text == "" && cmd.Colour.A > 0 && cmd.Bounds.Size().In(image.Rect(10, 10, 12, 12)) {
			arrows++
		}
	}
	if texts != 5 || arrows != 5 {
		t.Errorf("%d summaries, %d arrows", texts, arrows)
	}
}
