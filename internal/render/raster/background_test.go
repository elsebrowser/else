package raster_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
)

// Every layer of a background stops at the round corners.
func TestRoundedBackgrounds(t *testing.T) {
	for _, css := range []string{
		"background:linear-gradient(red,red);border:1px solid red",
		"background:linear-gradient(red,red) 0 0/10px 10px",
		"background:linear-gradient(red,red);background-clip:padding-box;border:1px solid transparent",
	} {
		list := card(t, css+";border-radius:12px")
		c, err := raster.Paint(list, list.Bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		for p, want := range map[image.Point]color.RGBA{{21, 21}: {255, 255, 255, 255}, {78, 58}: {255, 255, 255, 255}, {50, 40}: {255, 0, 0, 255}} {
			if got := c.Image.RGBAAt(p.X, p.Y); got != want {
				t.Errorf("%s: %v got %v want %v", css, p, got, want)
			}
		}
	}
}

func TestRepeatedGradientLayers(t *testing.T) {
	list := card(t, `background-image:linear-gradient(to right, transparent 50%,red 50%),linear-gradient(lime,lime),linear-gradient(blue,blue);background-position:left bottom,top,center;background-size:10px 10px,100% 10px,100% 100%;background-repeat:repeat-x,no-repeat,no-repeat`)
	for _, scale := range []int{1, 2} {
		full, err := raster.Paint(list, list.Bounds, scale)
		if err != nil {
			t.Fatal(err)
		}
		if scale == 1 {
			for p, want := range map[image.Point]color.RGBA{{23, 25}: {0, 255, 0, 255}, {27, 42}: {0, 0, 255, 255}, {31, 51}: {0, 0, 255, 255}, {36, 51}: {255, 0, 0, 255}, {76, 51}: {255, 0, 0, 255}} {
				if got := full.Image.RGBAAt(p.X, p.Y); got != want {
					t.Fatal(p, got, want)
				}
			}
		}
		area := image.Rect(27, 48, 74, 59)
		part, err := raster.Paint(list, area, scale)
		if err != nil {
			t.Fatal(err)
		}
		raster.CheckTile(t, full, part, area, scale, "background")
	}
}

func TestBackgroundBlendIsolation(t *testing.T) {
	for css, want := range map[string]color.RGBA{
		"background:linear-gradient(red,red) blue;background-blend-mode:multiply":                                {0, 0, 0, 255},
		"background-blend-mode:screen;background:linear-gradient(red,red) blue":                                  {255, 0, 255, 255},
		"background:linear-gradient(red,red),linear-gradient(blue,blue);background-blend-mode:difference,normal": {255, 0, 255, 255},
		"background:linear-gradient(red,red);background-blend-mode:multiply":                                     {255, 0, 0, 255},
		"background:linear-gradient(rgba(255,0,0,.5),rgba(255,0,0,.5)) blue;background-blend-mode:multiply":      {0, 0, 127, 255},
	} {
		l := card(t, css)
		c, err := raster.Paint(l, image.Rect(30, 30, 48, 47), 2)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Image.RGBAAt(5, 5); got != want {
			t.Errorf("%s: got %v want %v", css, got, want)
		}
	}
}

func TestViewportAnchoredLayer(t *testing.T) {
	for _, css := range []string{"background:linear-gradient(red,blue) fixed", "background-image:linear-gradient(red,blue);background-attachment:fixed"} {
		p, err := html.ParseAt([]byte(`<style>body{margin:0}div{height:500px;`+css+`}</style><div></div>`), nil)
		if err != nil {
			t.Fatal(err)
		}
		prepared := layout.Prepared{Page: &p}
		l, err := prepared.LayoutViewport(100, 100, 1)
		if err != nil || !l.ScrollDependent {
			t.Fatal(css, err)
		}
		moved := layout.AtScroll(l, 120)
		if l.ScrollTop != 0 || moved.ScrollTop != 120 || layout.AtScroll(moved, 120) != moved {
			t.Fatal("mutated or invalidated snapshot")
		}
		for _, top := range []int{0, 120} {
			c, err := raster.Paint(layout.AtScroll(l, top), image.Rect(0, top, 100, top+100), 1)
			if err != nil || c.Image.RGBAAt(50, 0).R < 250 || c.Image.RGBAAt(50, 99).B < 250 {
				t.Fatal(css, top, err, c.Image.RGBAAt(50, 0))
			}
		}
	}
}
