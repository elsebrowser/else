package raster_test

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
	dom "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestImageRadius(t *testing.T) {
	for _, fit := range []string{"cover", "contain"} {
		p, err := html.ParseAt([]byte(`<body style="margin:10px;background:white"><img style="width:100px;height:100px;border-radius:100%;object-fit:`+fit+`">`), nil)
		if err != nil {
			t.Fatal(err)
		}
		prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
		src := image.NewRGBA(image.Rect(0, 0, 200, 100))
		draw.Draw(src, src.Bounds(), image.Black, image.Point{}, draw.Src)
		for n := range p.DOM.Descendants() {
			if n.DataAtom == atom.Img {
				prep.Images[n] = src
			}
		}
		list, err := prep.Layout(180)
		if err != nil {
			t.Fatal(err)
		}
		for _, scale := range []int{1, 2} {
			c, err := raster.Paint(list, image.Rect(10, 10, 95, 95), scale)
			if err != nil {
				t.Fatal(err)
			}
			for _, pt := range []image.Point{{1, 1}, {50, 50}, {50, 5}, {12, 26}, {1, 26}} {
				ink := pt.Sub(image.Pt(50, 50))
				black := ink.X*ink.X+ink.Y*ink.Y < 2500 && (fit == "cover" || pt.Y >= 25)
				want := color.RGBA{255, 255, 255, 255}
				if black {
					want = color.RGBA{0, 0, 0, 255}
				}
				if got := c.Image.RGBAAt(pt.X*scale, pt.Y*scale); got != want {
					t.Fatalf("%s %dx at %v got %v want %v", fit, scale, pt, got, want)
				}
			}
		}
	}
}
