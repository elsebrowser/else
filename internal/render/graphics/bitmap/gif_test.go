package bitmap

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
)

func TestDecodeGIF(t *testing.T) {
	palette := color.Palette{color.Transparent, color.RGBA{255, 0, 0, 255}}
	first := image.NewPaletted(image.Rect(1, 1, 3, 2), palette)
	first.SetColorIndex(1, 1, 1)
	next := image.NewPaletted(image.Rect(0, 0, 4, 2), palette)
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, &gif.GIF{
		Image: []*image.Paletted{first, next}, Delay: []int{1, 1},
		Config: image.Config{ColorModel: palette, Width: 4, Height: 2},
	}); err != nil {
		t.Fatal(err)
	}
	body := data.Bytes()
	img := DecodeGIF(body, 8, 400)
	if img == nil || img.Bounds() != next.Bounds() {
		t.Fatal("lost logical screen")
	}
	for x := range 4 {
		r, _, _, a := img.At(x, 1).RGBA()
		if x == 1 && (r != 65535 || a != 65535) || x != 1 && a != 0 {
			t.Fatalf("first frame pixel %d: %v", x, img.At(x, 1))
		}
	}
	if DecodeGIF(body, 7, 400) != content.NewBlank(image.Pt(4, 2)) {
		t.Fatal("GIF exceeded the page budget")
	}
	if DecodeGIF(body[:13], 8, 400) != nil || DecodeGIF(nil, 8, 400) != nil {
		t.Fatal("decoded a truncated GIF")
	}
	large := bytes.Clone(body)
	copy(large[6:10], []byte{255, 255, 255, 255})
	if DecodeGIF(large, content.MaxImagePixels, 400) != content.NewBlank(image.Pt(65535, 65535)) {
		t.Fatal("oversized GIF did not retain its dimensions")
	}
}
