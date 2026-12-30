package raster_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/render/raster"
)

// The box is 50 by 60 at 30,20.
func TestClipPath(t *testing.T) {
	for style, want := range map[string]string{ // whether each of the points shows
		"clip-path:none":                       "1111111",
		"clip-path:circle()":                   "0100011",
		"clip-path:circle(100px)":              "1111111",
		"clip-path:ellipse(50% 50% at 0 0)":    "1000000",
		"clip-path:polygon(0 0,100% 0,0 100%)": "1010010",
		"clip-path:polygon(evenodd,0 0,100% 0,100% 100%,0 100%,0 0,10px 10px,40px 10px,40px 50px,10px 50px,10px 10px)": "1011100",
		"clip-path:inset(0 round 20px)":                          "0100011",
		"clip-path:inset(20px 10px)":                             "0100011",
		`clip-path:path("M0 0H25V60H0z")`:                        "1001010",
		"clip-path:inset(0 0 100% 0)":                            "0000000",
		`clip-path:path("nonsense")`:                             "0000000",
		"clip-path:circle(5px);background:none;overflow:visible": "0000000",
		"clip-path:border-box;border-radius:20px":                "0100011",
	} {
		_, c := filtered(t, `<div style='margin:20px 30px;`+style+`'></div>`, 130)
		got := ""
		for _, p := range []image.Point{{32, 22}, {56, 50}, {76, 22}, {32, 77}, {77, 77}, {48, 50}, {62, 50}} {
			if c.Image.RGBAAt(p.X, p.Y).R < 100 {
				got += "1"
			} else {
				got += "0"
			}
		}
		if got != want {
			t.Error(style, "got", got, "want", want)
		}
	}
}

// Cutting comes after a filter, and turns with its element.
func TestClipPathOrder(t *testing.T) {
	_, c := filtered(t, `<div style="margin:20px 30px;clip-path:inset(0 round 1px);filter:drop-shadow(9px 9px 0 red)"></div>`, 130)
	if got := c.Image.RGBAAt(84, 50); got.G != 255 {
		t.Error("the shadow shows", got)
	}
	_, c = filtered(t, `<div style="margin:20px 30px;clip-path:inset(10px 0);transform:rotate(90deg)"></div>`, 130)
	for p, want := range map[image.Point]bool{{55, 27}: true, {55, 73}: true, {37, 50}: true, {73, 50}: true, {28, 50}: false, {82, 50}: false} {
		if got := c.Image.RGBAAt(p.X, p.Y); (got.R < 100) != want {
			t.Error("turned", p, got)
		}
	}
}

func TestClipPathTiles(t *testing.T) {
	list, whole := filtered(t, `<div style="margin:20px 30px;clip-path:circle()">a<p style="clip-path:polygon(0 0,100% 0,50% 100%);background:gold">b</p></div>`, 130)
	var p raster.Painter
	for y := 0; y < list.Bounds.Max.Y; y += 13 {
		tile := image.Rect(0, y, 130, min(y+13, list.Bounds.Max.Y))
		c, err := p.Paint(list, tile, 1)
		if err != nil {
			t.Fatal(err)
		}
		raster.CheckTile(t, whole, c, tile, 1, "clip")
	}
	p.Close()
}

// Only what is inside every one of some nested clips shows.
func TestNestedClipPath(t *testing.T) {
	_, c := filtered(t, `<div style="margin:20px 30px;clip-path:url(#c)"></div><svg width=0 height=0><clipPath id=c clip-path="url(#d)"><rect width="20" height="60"/></clipPath><clipPath id=d><rect width="50" height="20"/></clipPath></svg>`, 130)
	for p, want := range map[image.Point]bool{{40, 30}: true, {60, 30}: false, {40, 60}: false} {
		if got := c.Image.RGBAAt(p.X, p.Y); (got.R < 100) != want {
			t.Error(p, got)
		}
	}
}
