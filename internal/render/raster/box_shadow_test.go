package raster_test

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestShadowPaint(t *testing.T) {
	list := card(t, "border-radius:8px;box-shadow:rgba(0,0,255,.5) 5px 0 0 2px, -4px 0 red")
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if left, center, right := c.Image.RGBAAt(17, 40), c.Image.RGBAAt(78, 40), c.Image.RGBAAt(86, 40); left.G != 0 || center.G != 255 || right.R < 126 || right.R > 129 || right.B != 255 {
		t.Fatal(left, center, right)
	}
}

func TestShadowTiles(t *testing.T) {
	list := card(t, "background:rgba(248,248,248,.9);border-radius:6px;box-shadow:0 2px 5px rgb(0 0 0 / .4)")
	for _, scale := range []int{1, 2} {
		full, err := raster.Paint(list, list.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		if v := full.Image.RGBAAt(50*scale, 61*scale).R; v >= 255 || v <= 153 {
			t.Errorf("missing blur at %dx: %d", scale, v)
		}
		for _, r := range []image.Rectangle{image.Rect(24, 60, 63, 74), image.Rect(15, 13, 57, 45), image.Rect(70, 48, 91, 71)} {
			tile, err := raster.Paint(list, r, scale)
			if err != nil {
				t.Fatal(err)
			}
			raster.CheckTile(t, full, tile, r, scale, "shadow")
		}
	}
}

func TestInsetShadow(t *testing.T) {
	list := card(t, "background:white;border:2px solid blue;box-shadow:inset 4px 0 red")
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if c.Image.RGBAAt(21, 40).B != 255 || c.Image.RGBAAt(23, 40) != (color.RGBA{R: 255, A: 255}) || c.Image.RGBAAt(26, 40).G != 255 {
		t.Fatal("inset shadow outside padding edge")
	}
}

func TestShadowEdgeProfile(t *testing.T) {
	for _, radius := range []float64{1, 1.5, 5, 10} {
		list := card(t, fmt.Sprintf("box-shadow:0 0 %gpx black", radius))
		for _, scale := range []int{1, 2} {
			c, err := raster.Paint(list, list.Bounds, scale)
			if err != nil {
				t.Fatal(err)
			}
			for y := range 12 * scale {
				got := float64(255 - c.Image.RGBAAt(50*scale, 60*scale+y).R)
				sigma := radius * float64(scale) / 2
				want := 127.5 * math.Erfc((float64(y)+.5)/(math.Sqrt2*sigma))
				if math.Abs(got-want) > 3 {
					t.Fatalf("blur %gpx at %dx, offset %d: got %.0f want %.1f", radius, scale, y, got, want)
				}
			}
		}
	}
}

func TestTextShadow(t *testing.T) {
	for css, want := range map[string]color.RGBA{
		"none":                    {255, 255, 255, 255},
		"0 60px red":              {255, 0, 0, 255},
		"0 60px":                  {0, 0, 255, 255}, // the text's own colour
		"0 60px red, 0 60px lime": {255, 0, 0, 255}, // the first is on top
	} {
		p, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0}p{margin:0;height:120px;font-size:40px;line-height:60px;color:blue;text-shadow:`+css+`}</style><p>█`), nil)
		if err != nil {
			t.Fatal(err)
		}
		list, err := layout.Page(&p, 100)
		if err != nil {
			t.Fatal(err)
		}
		c, err := raster.Paint(list, list.Bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Image.RGBAAt(8, 90); got != want {
			t.Errorf("%s: %v, want %v", css, got, want)
		}
	}
}
