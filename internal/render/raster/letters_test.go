package raster_test

import (
	"image/color"
	"testing"
)

// count returns how many pixels have a colour.
func count(t *testing.T, body string, want color.RGBA) (n int) {
	_, c := filtered(t, `<style>body{margin:0}div{font:bold 60px sans-serif;width:200px;height:80px;background:none}</style>`+body, 200)
	b := c.Image.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if c.Image.RGBAAt(x, y) == want {
				n++
			}
		}
	}
	return n
}

func TestBackgroundInText(t *testing.T) {
	red, blue, black := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 0, 0, 255}
	plain := count(t, `<div style="color:red">HI</div>`, red)
	if plain == 0 {
		t.Fatal("no text")
	}
	for _, s := range []string{
		"color:transparent;background:red;background-clip:text",
		"color:transparent;background:linear-gradient(red,red) text",
		"color:transparent;-webkit-background-clip:text;background-image:linear-gradient(red,red)",
		"-webkit-text-fill-color:transparent;background:linear-gradient(red,red);-webkit-background-clip:text",
		"color:blue;-webkit-text-fill-color:red",
	} {
		// The text may be in an element of its own, which can move.
		for _, inner := range []string{"HI", "<span>HI</span>", "<b style='display:inline-block;transform:translate(0,0)'>HI</b>"} {
			if n := count(t, `<div style="`+s+`">`+inner+`</div>`, red); n < plain*9/10 || n > plain*11/10 {
				t.Errorf("%s %s: %d red pixels, want about %d", s, inner, n, plain)
			}
		}
	}
	if n := count(t, `<div style="background:red;background-clip:text"></div>`, red); n != 0 {
		t.Errorf("%d pixels without text", n)
	}
	if n := count(t, `<div style="color:transparent;background:red;background-clip:text;border-top:5px solid blue">HI</div>`, blue); n != 1000 {
		t.Errorf("%d pixels of the border", n)
	}
	if n := count(t, `<div style="color:red;-webkit-text-fill-color:currentcolor"><span style="color:black">HI</span></div>`, black); n == 0 {
		t.Error("currentcolor is not that of the text itself")
	}
}
