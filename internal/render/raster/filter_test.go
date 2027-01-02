package raster_test

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func filtered(t *testing.T, body string, width int) (*paint.List, *raster.Canvas) {
	t.Helper()
	page, err := html.ParseAt([]byte("<!DOCTYPE html><style>body{margin:0;background:#fff}div{width:50px;height:60px;background:#36c}</style>"+body), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&page, width)
	if err != nil {
		t.Fatal(err)
	}
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	return list, c
}

func TestForeignObjectBackdrop(t *testing.T) {
	_, c := filtered(t, `<div style="position:absolute">
		<svg style="position:absolute;left:25px" width="60" height="60">
			<foreignObject width="50" height="50" style="backdrop-filter:invert(1)"></foreignObject>
		</svg>
	</div>`, 110)
	if got := c.Image.RGBAAt(35, 25); got != (color.RGBA{204, 153, 51, 255}) {
		t.Errorf("filtered overlap = %v, want inverted #36c", got)
	}
}

func TestBackdropRoot(t *testing.T) {
	for _, root := range []string{"will-change:opacity", "clip-path:inset(-100%)", "backdrop-filter:invert(0)"} {
		_, c := filtered(t, `<div style="`+root+`"><div style="position:relative;left:50px;background:none;backdrop-filter:invert(1)"></div></div>`, 110)
		if got := c.Image.RGBAAt(75, 25); got != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%s sampled outside the backdrop root: %v", root, got)
		}
	}
}

// The colours are Chrome's.
func TestFilters(t *testing.T) {
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 5 }
	for style, want := range map[string]map[image.Point]color.RGBA{
		"filter:sepia(1)":                    {{50, 50}: {137, 122, 95, 255}},
		"filter:hue-rotate(90deg)":           {{50, 50}: {204, 62, 146, 255}},
		"filter:grayscale(1)":                {{50, 50}: {99, 99, 99, 255}},
		"filter:blur(6px)":                   {{70, 50}: {62, 110, 207, 255}, {78, 50}: {131, 163, 224, 255}, {86, 50}: {226, 233, 248, 255}, {110, 50}: {255, 255, 255, 255}},
		"filter:drop-shadow(0 0 10px red)":   {{78, 50}: {51, 102, 204, 255}, {82, 50}: {255, 157, 157, 255}, {90, 50}: {255, 220, 220, 255}, {102, 50}: {255, 252, 252, 255}},
		"filter:drop-shadow(8px 0 0 red)":    {{78, 50}: {51, 102, 204, 255}, {84, 50}: {255, 0, 0, 255}, {90, 50}: {255, 255, 255, 255}},
		"filter:brightness(2);opacity:.5":    {{50, 50}: {178, 229, 255, 255}},
		"filter:invert(1);visibility:hidden": {{50, 50}: {255, 255, 255, 255}},
		"filter:blur(3px) nonsense(2)":       {{78, 50}: {51, 102, 204, 255}, {81, 50}: {255, 255, 255, 255}},
	} {
		_, c := filtered(t, `<div style="margin:20px 30px;`+style+`"></div>`, 130)
		for p, colour := range want {
			if got := c.Image.RGBAAt(p.X, p.Y); !near(got.R, colour.R) || !near(got.G, colour.G) || !near(got.B, colour.B) {
				t.Error(style, p, "got", got, "want", colour)
			}
		}
	}
}

// What surrounds a blurred element clips the result, and not what is blurred.
func TestFilterClip(t *testing.T) {
	_, c := filtered(t, `<section style="overflow:hidden;width:60px;margin-left:20px"><div style="filter:blur(5px);margin-left:-20px"></div></section>`, 130)
	if got := c.Image.RGBAAt(19, 30); got != (color.RGBA{255, 255, 255, 255}) {
		t.Error("outside", got)
	}
	if got := c.Image.RGBAAt(20, 30); got.R > 55 {
		t.Error("the hidden part is missing from the edge", got)
	}
}

func TestFilterTiles(t *testing.T) {
	for _, sigma := range []string{"6", "20"} {
		list, whole := filtered(t, `<div style="margin:30px;filter:blur(`+sigma+`px) drop-shadow(20px 10px 4px red)"><p style="filter:blur(2px);background:gold;margin:0 -40px">a</p></div>`, 160)
		var p raster.Painter
		for y := 0; y < list.Bounds.Max.Y; y += 17 {
			tile := image.Rect(0, y, 160, min(y+17, list.Bounds.Max.Y))
			c, err := p.Paint(list, tile, 1)
			if err != nil {
				t.Fatal(err)
			}
			raster.CheckTile(t, whole, c, tile, 1, "filter")
		}
	}
}

// A fixed box in an element with a filter stays in it.
func TestFilterHoldsFixed(t *testing.T) {
	_, c := filtered(t, `<div style="margin:20px 30px;background:none;filter:blur(0)"><div style="position:fixed;left:0;top:0;width:9px;height:9px;background:#f00"></div></div>`, 130)
	if got := c.Image.RGBAAt(34, 24); got.R != 255 || got.G != 0 {
		t.Error(got)
	}
}

func BenchmarkBlur(b *testing.B) {
	page, err := html.ParseAt([]byte(`<!DOCTYPE html><style>body{margin:0;height:900px}</style><div style="width:1200px;height:700px;background:#36c;filter:blur(64px)"></div>`), nil)
	if err != nil {
		b.Fatal(err)
	}
	list, err := layout.Page(&page, 1280)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := raster.Paint(list, list.Bounds, 1); err != nil {
			b.Fatal(err)
		}
	}
}

func TestBackdropComposition(t *testing.T) {
	page, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:8px;background:linear-gradient(red,blue) fixed,linear-gradient(white,green) fixed;background-blend-mode:multiply}main{height:390px;border-top:10px solid black}</style><main></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	flat, err := p.LayoutViewport(105, 100, 1)
	if err != nil || !flat.ScrollDependent {
		t.Fatal(err)
	}
	p.BackdropLayers = true
	split, err := p.LayoutViewport(105, 100, 1)
	if err != nil || split.ScrollDependent || split.Backdrop == nil {
		t.Fatal("missing stationary background", err)
	}
	for _, scale := range []int{1, 2} {
		bg, err := raster.Paint(split.Backdrop, split.Backdrop.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		for _, top := range []int{0, 103, split.Bounds.Dy() - 100} {
			r := image.Rect(0, top, 105, top+100)
			want, err := raster.Paint(layout.AtScroll(flat, top), r, scale)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := raster.Paint(split, r, scale)
			if err != nil {
				t.Fatal(err)
			}
			out := image.NewRGBA(bg.Image.Bounds())
			draw.Draw(out, out.Bounds(), bg.Image, image.Point{}, draw.Src)
			draw.Draw(out, out.Bounds(), doc.Image, image.Point{}, draw.Over)
			if !bytes.Equal(out.Pix, want.Image.Pix) {
				t.Fatalf("different pixels at %d scale %d", top, scale)
			}
		}
	}
}

func TestBackdropFallback(t *testing.T) {
	for _, body := range []string{
		`<div style="height:500px;background:linear-gradient(red,blue) fixed,linear-gradient(white,green)"></div>`,
		`<p style="background:white">Earlier content</p><div style="height:500px;background:linear-gradient(red,blue) fixed"></div>`,
	} {
		page, err := html.ParseAt([]byte(body), nil)
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page, BackdropLayers: true}
		list, err := p.LayoutViewport(100, 100, 1)
		if err != nil || list.Backdrop != nil || !list.ScrollDependent {
			t.Fatal(body, err)
		}
	}
}

func TestBackdropMeanAndClip(t *testing.T) {
	area := image.Rect(0, 0, 100, 30)
	clip := image.Rect(50, 0, 100, 30)
	list := &paint.List{Bounds: area, Commands: []paint.Command{
		{Bounds: area, Colour: color.RGBA{255, 0, 0, 255}},
		{Bounds: clip, Colour: color.RGBA{0, 255, 0, 255}},
		{Bounds: area, Clip: &clip, Backdrop: &paint.Backdrop{Filters: []paint.Filter{{Blur: 10000}}}},
	}}
	c, err := raster.Paint(list, area, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Image.RGBAAt(60, 10); got != (color.RGBA{128, 128, 0, 255}) {
		t.Fatal(got)
	}
	if got := c.Image.RGBAAt(40, 10); got != (color.RGBA{255, 0, 0, 255}) {
		t.Fatal(got)
	}
}
