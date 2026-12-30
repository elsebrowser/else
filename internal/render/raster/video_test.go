package raster_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestEmptyVideoArtwork(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		want         color.RGBA
	}{
		{"background", `<video style="background:red"></video>`, color.RGBA{255, 0, 0, 255}},
		{"overlay", `<div style="position:relative;background:blue;width:80px;height:40px"><video style="position:absolute;inset:0"></video></div>`, color.RGBA{0, 0, 255, 255}},
		{"plain", `<video></video>`, color.RGBA{51, 51, 51, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := html.Parse([]byte(`<style>body{margin:0}video{display:block;width:80px;height:40px}</style>` + tc.markup))
			if err != nil {
				t.Fatal(err)
			}
			prep := layout.Prepared{Page: &p}
			list, err := prep.Layout(160)
			if err != nil {
				t.Fatal(err)
			}
			canvas, err := raster.Paint(list, image.Rect(0, 0, 80, 40), 1)
			if err != nil {
				t.Fatal(err)
			}
			if got := canvas.Image.RGBAAt(40, 20); got != tc.want {
				t.Fatalf("center pixel %v, want %v", got, tc.want)
			}
		})
	}
}
