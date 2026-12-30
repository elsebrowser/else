package raster_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func card(t *testing.T, css string) *paint.List {
	t.Helper()
	p, err := html.ParseAt([]byte(`<style>body{margin:0;background:white}main{padding:20px}div{box-sizing:border-box;width:60px;height:40px;`+css+`}</style><main><div></div></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&p, 100)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestRoundedBorder(t *testing.T) {
	list := card(t, "background:red;border:3px solid blue;border-radius:50% 0 12px 4px")
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[image.Point]color.RGBA{
		{20, 20}: {255, 255, 255, 255}, {79, 20}: {0, 0, 255, 255}, {79, 59}: {255, 255, 255, 255}, {50, 20}: {0, 0, 255, 255}, {50, 24}: {255, 0, 0, 255},
	} {
		if got := c.Image.RGBAAt(p.X, p.Y); got != want {
			t.Errorf("%v got %v want %v", p, got, want)
		}
	}
}

func TestDifferentBorderSides(t *testing.T) {
	list := card(t, "border-style:solid;border-width:2px 4px 6px 8px;border-color:red blue lime black;border-radius:10px;background:white")
	for _, scale := range []int{1, 2} {
		c, err := raster.Paint(list, list.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		for p, want := range map[image.Point]color.RGBA{
			{50, 21}: {255, 0, 0, 255}, {76, 40}: {0, 0, 255, 255}, {50, 54}: {0, 255, 0, 255}, {27, 40}: {0, 0, 0, 255},
			{28, 40}: {255, 255, 255, 255}, {20, 20}: {255, 255, 255, 255}, {50, 22}: {255, 255, 255, 255},
		} {
			if got := c.Image.RGBAAt(p.X*scale, p.Y*scale); got != want {
				t.Errorf("%dx %v got %v want %v", scale, p, got, want)
			}
		}
	}
}

func TestClippedTabDecorations(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>
 body{margin:0;background:white}
 nav{display:flex;height:50px}
 section{position:relative;overflow:hidden;width:80px;height:34px}
 section::after{content:"";display:flex;position:absolute;right:0;top:0;bottom:0;
   height:calc(100% - 4px);margin-top:4px;border-left:1px solid blue}
 a::after{content:"";display:block;position:absolute;left:0;right:0;bottom:0;
   height:5px;width:calc(100% - 7px);margin-left:6px;margin-bottom:-5px;background:red}
 .current::after{transform:translateY(-5px)}
 </style><nav><section><a class="current"></a></section><section><a></a></section></nav>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&p, 200)
	if err != nil {
		t.Fatal(err)
	}
	c, err := raster.Paint(list, image.Rect(0, 0, 200, 50), 1)
	if err != nil {
		t.Fatal(err)
	}
	white := color.RGBA{255, 255, 255, 255}
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	for pt, want := range map[image.Point]color.RGBA{
		{79, 3}: white, {79, 4}: blue, {79, 33}: blue, {159, 33}: blue,
		{5, 30}: white, {6, 29}: red, {78, 33}: red, {30, 28}: white,
		{110, 33}: white, {110, 35}: white,
	} {
		if got := c.Image.RGBAAt(pt.X, pt.Y); got != want {
			t.Errorf("pixel %v got %v want %v", pt, got, want)
		}
	}
}

// ink returns the runs of black and white pixels from a point, as lengths
// that start with a dash.
func ink(im *image.RGBA, at, step image.Point, n int) (runs []int) {
	dark := true
	runs = []int{0}
	for range n {
		if d := im.RGBAAt(at.X, at.Y).R < 128; d != dark {
			dark, runs = d, append(runs, 0)
		}
		runs[len(runs)-1]++
		at = at.Add(step)
	}
	return runs
}

// Every side starts and ends in a whole dash, with gaps to fit as in Chrome.
func TestCollapsedJunction(t *testing.T) {
	page, err := html.ParseAt([]byte(`<style>body{margin:0}table{border-collapse:collapse}td{padding:0;border:8px solid blue;width:10px;height:10px}td+td{border-color:red}</style><table><tr><td></td><td></td></tr></table>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&page, 100)
	if err != nil {
		t.Fatal(err)
	}
	canvas, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	for y := range 8 {
		for x := 18; x < 26; x++ {
			if got := canvas.Image.RGBAAt(x, y); got != (color.RGBA{B: 255, A: 255}) {
				t.Fatalf("junction at (%d,%d) = %v", x, y, got)
			}
		}
	}
}

func TestDoubleBorder(t *testing.T) {
	c, err := raster.Paint(card(t, "border:4px double black;border-left-style:solid"), image.Rect(0, 0, 100, 80), 1)
	if err != nil {
		t.Fatal(err)
	}
	if runs := ink(c.Image, image.Pt(40, 20), image.Pt(0, 1), 4); len(runs) != 3 || runs[0] != 1 || runs[1] != 2 || runs[2] != 1 {
		t.Errorf("top %v, want 1 2 1", runs)
	}
	if runs := ink(c.Image, image.Pt(20, 40), image.Pt(1, 0), 4); len(runs) != 1 || runs[0] != 4 {
		t.Errorf("left %v, want 4", runs)
	}
}

func TestDashedBorder(t *testing.T) {
	for _, tc := range []struct {
		css  string
		dash int
		n    int // dashes along the 60px side
	}{
		{"border:5px dashed black", 10, 4},
		{"border:3px dashed black", 6, 7},
		{"border:1px dashed black", 3, 12},
		{"border:2px dotted black", 2, 16},
	} {
		c, err := raster.Paint(card(t, tc.css), image.Rect(0, 0, 100, 80), 1)
		if err != nil {
			t.Fatal(err)
		}
		runs := ink(c.Image, image.Pt(20, 20), image.Pt(1, 0), 60)
		if len(runs) != 2*tc.n-1 {
			t.Errorf("%s: %v, want %d dashes", tc.css, runs, tc.n)
			continue
		}
		for i := 0; i < len(runs); i += 2 {
			if runs[i] != tc.dash {
				t.Errorf("%s: dash of %d in %v, want %d", tc.css, runs[i], runs, tc.dash)
			}
		}
		if down := ink(c.Image, image.Pt(20, 20), image.Pt(0, 1), 40); len(down) < 3 || down[0] != tc.dash || down[len(down)-1] != tc.dash {
			t.Errorf("%s: left side is %v", tc.css, down)
		}
	}
}

// Dots are round, and a solid side beside a dashed one stays solid.
func TestDottedAndMixedBorders(t *testing.T) {
	c, err := raster.Paint(card(t, "border:6px dotted black"), image.Rect(0, 0, 100, 80), 1)
	if err != nil {
		t.Fatal(err)
	}
	if corner, centre := c.Image.RGBAAt(20, 20).R, c.Image.RGBAAt(23, 23).R; corner < 200 || centre != 0 {
		t.Errorf("dot has %d at its corner and %d in its centre", corner, centre)
	}
	c, err = raster.Paint(card(t, "border:4px solid black;border-top:4px dashed black"), image.Rect(0, 0, 100, 80), 1)
	if err != nil {
		t.Fatal(err)
	}
	if runs := ink(c.Image, image.Pt(20, 58), image.Pt(1, 0), 60); len(runs) != 1 {
		t.Errorf("solid side is broken: %v", runs)
	}
	if runs := ink(c.Image, image.Pt(20, 21), image.Pt(1, 0), 60); len(runs) < 5 {
		t.Errorf("dashed side is solid: %v", runs)
	}
}

// The dashes of a tile meet those of the tiles beside it.
func TestDashedBorderTiles(t *testing.T) {
	for _, css := range []string{"border:3px dashed black", "border:3px dashed black;border-radius:12px", "border:5px dotted blue;border-left:2px dashed red;border-radius:50%"} {
		list := card(t, css)
		full, err := raster.Paint(list, list.Bounds, 2)
		if err != nil {
			t.Fatal(err)
		}
		r := image.Rect(33, 11, 81, 47)
		tile, err := raster.Paint(list, r, 2)
		if err != nil {
			t.Fatal(err)
		}
		gaps := 0
		raster.CheckTile(t, full, tile, r, 2, css)
		for _, n := range ink(full.Image, image.Pt(70, 42), image.Pt(1, 0), 60) {
			if n > 0 {
				gaps++
			}
		}
		if gaps < 3 {
			t.Errorf("%s: top side has no gaps", css)
		}
	}
}
