package raster_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
)

// Overflow with round corners cuts everything inside the box, whatever paints
// it. Each point is red if the contents show there, and white if they don't.
func TestRoundOverflow(t *testing.T) {
	corners := map[image.Point]bool{{2, 2}: false, {97, 2}: false, {2, 57}: false, {97, 57}: false, {50, 1}: true, {1, 30}: true, {50, 30}: true, {10, 10}: true}
	for name, test := range map[string]struct {
		box, inside string
		want        map[image.Point]bool
	}{
		"colour":                     {"", `<div class=f></div>`, corners},
		"border":                     {"", `<div class=f style="background:none;border:30px solid red;height:0"></div>`, corners},
		"gradient":                   {"", `<div class=f style="background:linear-gradient(red,red)"></div>`, corners},
		"faded":                      {"", `<div class=f style="opacity:.999"></div>`, corners},
		"moved":                      {"", `<div style="transform:translate(-.5px);width:110px;height:60px;background:red"></div>`, corners},
		"filtered":                   {"", `<div class=f style="filter:drop-shadow(0 0 1px red)"></div>`, corners},
		"in a box that is turned":    {"transform:rotate(180deg)", `<div class=f></div>`, corners},
		"in a box that is stretched": {"width:50px;transform:scaleX(2);transform-origin:0 0;border-radius:10px/20px", `<div class=f></div>`, corners},
		"in another":                 {"border-radius:20px 0 0 0", `<div style="border-radius:0 0 20px 0;overflow:hidden"><div class=f></div></div>`, map[image.Point]bool{{2, 2}: false, {97, 57}: false, {97, 2}: true, {2, 57}: true}},
		"positioned in it":           {"position:relative", `<div class=f style="position:absolute;inset:0"></div>`, corners},
		"positioned outside it":      {"", `<div class=f style="position:absolute;width:100px"></div>`, map[image.Point]bool{{2, 2}: true, {97, 57}: true}},
		"clipped across":             {"overflow:visible;overflow-x:hidden", `<div class=f></div>`, corners},
		"clipped down":               {"overflow:visible;overflow-y:hidden", `<div class=f></div>`, corners},
		"overflow that is visible":   {"overflow:visible", `<div class=f></div>`, map[image.Point]bool{{2, 2}: true, {97, 57}: true}},
	} {
		p, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0;background:white}#o{width:100px;height:60px;border-radius:20px;overflow:hidden}.f{background:red;height:60px}</style><div id=o style="`+test.box+`">`+test.inside+`</div>`), nil)
		if err != nil {
			t.Fatal(err)
		}
		prep := layout.Prepared{Page: &p}
		list, err := prep.Layout(180)
		if err != nil {
			t.Fatal(err)
		}
		for _, scale := range []int{1, 2} {
			whole, err := raster.Paint(list, image.Rect(0, 0, 100, 60), scale)
			if err != nil {
				t.Fatal(err)
			}
			for at, red := range test.want {
				want := color.RGBA{255, 255, 255, 255}
				if red {
					want = color.RGBA{255, 0, 0, 255}
				}
				got := whole.Image.RGBAAt(at.X*scale, at.Y*scale)
				if d := int(got.G) - int(want.G); d < -2 || d > 2 || got.R < 253 {
					t.Errorf("%s at %dx: %v is %v, want %v", name, scale, at, got, want)
				}
			}
			// A tile is the same as that part of the page.
			part := image.Rect(7, 5, 100, 60)
			tile, err := raster.Paint(list, part, scale)
			if err != nil {
				t.Fatal(err)
			}
			for y := range part.Dy() * scale {
				for x := range part.Dx() * scale {
					if a, b := tile.Image.RGBAAt(x, y), whole.Image.RGBAAt(x+part.Min.X*scale, y+part.Min.Y*scale); a != b {
						t.Fatalf("%s at %dx: tile has %v at %d,%d, not %v", name, scale, a, x, y, b)
					}
				}
			}
		}
	}
}

// A list that moves takes its round clips along.
func TestRoundClipMoves(t *testing.T) {
	var clips int
	p, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0}main{height:3000px}nav{position:sticky;top:0;margin-top:50px}div{width:40px;height:40px;border-radius:50%;overflow:hidden}p{margin:0;height:40px;background:red}</style><main><nav><div><p></p></div></nav></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p}
	list, err := prep.Layout(180)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range list.Commands {
		if r := cmd.Rounds; r != nil {
			clips++
			if r.Bounds != cmd.Bounds {
				t.Errorf("clip %v, box %v", r.Bounds, cmd.Bounds)
			}
			if m := r.Moved(image.Pt(3, 4)); m.Bounds != r.Bounds.Add(image.Pt(3, 4)) || r.Bounds != cmd.Bounds {
				t.Error("moved", m.Bounds)
			}
		}
	}
	if clips == 0 {
		t.Error("no clips")
	}
}
