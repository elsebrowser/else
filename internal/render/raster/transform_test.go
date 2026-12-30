package raster_test

import (
	"bytes"
	"github.com/elsebrowser/else/internal/lib/affine"
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestTransformedPseudoElement(t *testing.T) {
	page, err := html.ParseAt([]byte(`<style>body{margin:0;background:white}main{padding:20px;height:60px}
 main::after{content:'';display:inline-block;box-sizing:border-box;width:20px;height:20px;
 border-right:3px solid black;border-bottom:3px solid black;transform:translateY(-4px) rotate(45deg)}</style><main></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&page, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, scale := range []int{1, 2} {
		c, err := raster.Paint(list, list.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		// The two arms meet below the centre, with both tips outside the
		// untransformed box. The top and centre must remain transparent.
		for pt, ink := range map[image.Point]bool{{18, 26}: true, {41, 26}: true, {30, 38}: true, {30, 26}: false, {30, 13}: false, {38, 35}: false} {
			got := c.Image.RGBAAt(pt.X*scale, pt.Y*scale)
			if (got.R < 128) != ink {
				t.Errorf("%dx %v got %v, want ink %t", scale, pt, got, ink)
			}
		}
		region := image.Rect(31, 22, 48, 43)
		tile, err := raster.Paint(list, region, scale)
		if err != nil {
			t.Fatal(err)
		}
		raster.CheckTile(t, c, tile, region, scale, "transform")
	}
}

func TestNestedTransformsAndHitTarget(t *testing.T) {
	page, err := html.ParseAt([]byte(`<style>body{margin:0}
 main{width:100px;height:100px;transform:translate(20px, 10px) rotate(90deg)}
 a{display:block;width:40px;height:20px;line-height:20px;background:red;transform:translateX(50%)}
 </style><main><a href="https://example.org/">X</a></main>After`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&page, 200)
	if err != nil {
		t.Fatal(err)
	}
	// The link first moves 20px right. The parent turns it clockwise
	// around (50,50), then moves it 20px right and 10px down.
	if len(list.Links) != 1 || list.Links[0].Bounds.Min != image.Pt(100, 30) || list.HitTest(image.Pt(110, 35)) == nil {
		t.Fatal(list.Links)
	}
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ink := c.Image.RGBAAt(110, 60); ink.R != 255 || ink.G != 0 {
		t.Fatal(ink)
	}
	for _, cmd := range list.Commands {
		if cmd.Text == "After" && cmd.Bounds.Min.Y != 100 {
			t.Fatal(cmd.Bounds)
		}
	}
}

func TestRotatedBoxCrossesTileBoundary(t *testing.T) {
	page, err := html.ParseAt([]byte(`<style>body{margin:0}main{padding:490px 0 0 0;height:120px}
 div{width:80px;height:10px;background:red;transform:rotate(90deg)}</style><main><div></div></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&page, 100)
	if err != nil {
		t.Fatal(err)
	}
	// Force the retained painter's row index. The original box lies above
	// y=512, but the rotated bottom edge belongs in the next band.
	for len(list.Commands) < 64 {
		list.Commands = append(list.Commands, paint.Command{})
	}
	var p raster.Painter
	defer p.Close()
	tile, err := p.Paint(list, image.Rect(0, 512, 100, 550), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := tile.Image.RGBAAt(40, 10); got.R != 255 || got.G != 0 {
		t.Fatal(got)
	}
}

func TestEnlargedBackgroundDetail(t *testing.T) {
	src := image.NewRGBA(image.Rect(2, 2, 10, 10))
	for y := 2; y < 10; y++ {
		for x := 2; x < 10; x += 2 {
			src.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	m := affine.Matrix{2, 0, 0, 0, 2, 0}
	list := &paint.List{Bounds: image.Rect(0, 0, 12, 12), Commands: []paint.Command{{Image: src, ImageSize: image.Pt(4, 4), Bounds: image.Rect(2, 2, 6, 6), Transform: &m}}}
	c, err := raster.Paint(list, image.Rect(4, 4, 9, 9), 1)
	if err != nil {
		t.Fatal(err)
	}
	if c.Image.RGBAAt(0, 0).A <= c.Image.RGBAAt(1, 0).A+80 {
		t.Fatal("lost source detail on scaled background")
	}
}

// What a transform makes larger is drawn at that size, not stretched.
func TestEnlargedStaysSharp(t *testing.T) {
	page, err := html.ParseAt([]byte(`<style>body{margin:0;background:white}main{width:4px;height:2px;transform:scale(20);transform-origin:0 0}
 p{margin:0;height:1px;background:black}</style><main><p></p></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := layout.Page(&page, 100)
	if err != nil {
		t.Fatal(err)
	}
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	for y := range min(30, c.Image.Bounds().Dy()) {
		want := uint8(255)
		if y < 20 {
			want = 0
		}
		if got := c.Image.RGBAAt(40, y).R; got != want {
			t.Errorf("row %d is %d, want %d", y, got, want)
		}
	}
}

// A picture larger than it is shown keeps its detail when it is turned.
func TestTurnedPictureIsSharp(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 160, 160))
	for y := range 160 {
		for x := range 160 {
			v := uint8(255)
			if x/2%2 == 0 {
				v = 0
			}
			img.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	turn := affine.Matrix{0.9994, -0.0349, 0, 0.0349, 0.9994, 0}
	list := &paint.List{Bounds: image.Rect(0, 0, 100, 100), Commands: []paint.Command{{
		Bounds: image.Rect(10, 10, 90, 90), Image: img, Transform: &turn,
	}}}
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	contrast := 0
	for x := 30; x < 69; x++ {
		a, b := int(c.Image.RGBAAt(x, 50).R), int(c.Image.RGBAAt(x+1, 50).R)
		contrast += max(a-b, b-a)
	}
	if contrast /= 39; contrast < 80 {
		t.Errorf("neighbouring pixels differ by %d on average, want 80 or more", contrast)
	}
}

func TestVerticalGlyphSnapping(t *testing.T) {
	for _, mode := range []string{"vertical-lr", "sideways-lr"} {
		draw := func(left string) []byte {
			t.Helper()
			page, err := html.ParseAt([]byte(`<style>body{margin:0;height:100px}main{position:absolute;top:10px;left:`+left+`;writing-mode:`+mode+`;font:16px/20px sans-serif}</style><main>ABC</main>`), nil)
			if err != nil {
				t.Fatal(err)
			}
			list, err := layout.Page(&page, 100)
			if err != nil {
				t.Fatal(err)
			}
			c, err := raster.Paint(list, image.Rect(0, 0, 100, 100), 1)
			if err != nil {
				t.Fatal(err)
			}
			return c.Image.Pix
		}
		if !bytes.Equal(draw("20px"), draw("20.25px")) {
			t.Errorf("%s: fractional block offset blurred the rotated glyphs", mode)
		}
	}
}
