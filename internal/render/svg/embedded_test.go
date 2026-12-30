package svg

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
)

// A picture is drawn from the address that holds it, in the place given, and
// one that would have to be loaded is left out.
func TestEmbeddedPicture(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	draw.Draw(src, src.Rect, image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(20, 0, 40, 20), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, src); err != nil {
		t.Fatal(err)
	}
	href := `data:image/png;base64,` + base64.StdEncoding.EncodeToString(data.Bytes())
	red, blue, clear := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}, color.RGBA{}
	for a, want := range map[string][3]color.RGBA{ // at 2,1 7,6 and 18,1
		`width="20" height="10" href="` + href + `"`:                                      {red, red, blue},
		`width="20" xlink:href="` + href + `"`:                                            {red, red, blue},
		`width="10" height="10" href="` + href + `"`:                                      {clear, blue, clear},
		`width="10" height="10" preserveAspectRatio="xMinYMin slice" href="` + href + `"`: {red, red, clear},
		`width="20" height="10" href="https://example.com/a.png"`:                         {clear, clear, clear},
	} {
		budget := 1 << 20
		img := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="20" height="10"><image `+a+`/></svg>`), &budget, 1<<20)
		if img == nil {
			t.Errorf("%.60s is not drawn", a)
			continue
		}
		for i, at := range []image.Point{{2, 1}, {7, 6}, {18, 1}} {
			if got := img.At(at.X, at.Y); got != want[i] {
				t.Errorf("%.60s at %v is %v, want %v", a, at, got, want[i])
			}
		}
	}
}
