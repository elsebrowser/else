package graphics

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/typography/webfont"
)

func FuzzImage(f *testing.F) {
	var p, j bytes.Buffer
	small := image.NewGray(image.Rect(0, 0, 3, 2))
	if err := png.Encode(&p, small); err != nil {
		f.Fatal(err)
	}
	if err := jpeg.Encode(&j, small, nil); err != nil {
		f.Fatal(err)
	}
	f.Add(tinyWebP(f), false)
	f.Add(p.Bytes(), false)
	f.Add(j.Bytes(), true)
	f.Add([]byte("truncated"), true)
	f.Fuzz(func(t *testing.T, data []byte, jpeg bool) {
		if len(data) > 64<<10 {
			return
		}
		media := "image/png"
		if bytes.HasPrefix(data, []byte("RIFF")) {
			media = "image/webp"
		} else if jpeg {
			media = "image/jpeg"
		}
		const budget = 64 * 1024
		left := budget
		img := decode(t.Context(), &content.Document{MediaType: media, Body: data}, &left, 800)
		if left < 0 || left > budget {
			t.Fatal("invalid pixel budget")
		}
		if img != nil {
			size := img.Bounds().Size()
			if size.X*size.Y != budget-left {
				t.Fatal("incorrect decoded size")
			}
		}
	})
}

func FuzzWebFont(f *testing.F) {
	seed, err := os.ReadFile("testdata/raleway-latin.woff2")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed, true)
	f.Add(seed[:48], true)
	f.Add([]byte("OTTO"), false)
	f.Fuzz(func(t *testing.T, data []byte, woff bool) {
		if len(data) > 128<<10 {
			return
		}
		media := "font/ttf"
		if woff {
			media = "font/woff2"
		}
		const budget = 512 << 10
		left := budget
		face := webfont.Parse(&content.Document{MediaType: media, Body: data}, &left)
		if left < 0 || left > budget || face != nil && left == budget {
			t.Fatal("invalid font budget")
		}
	})
}
