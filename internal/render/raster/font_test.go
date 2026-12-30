package raster

import (
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func TestText(t *testing.T) {
	for name, data := range map[string][]byte{"regular": goregular.TTF, "bold": gobold.TTF, "italic": goitalic.TTF, "mono": gomono.TTF} {
		t.Run(name, func(t *testing.T) {
			face, err := typography.NewFace(data, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer face.Close()
			c := New(128, 48)
			c.Text(8, 32, "Café g", face, color.Black)
			above, below := false, false
			for y := 0; y < 48; y++ {
				for x := 0; x < 128; x++ {
					if c.Image.RGBAAt(x, y).A == 0 {
						continue
					}
					above = above || y < 32
					below = below || y > 32
				}
			}
			if !above || !below {
				t.Fatal("expected ink above and below baseline")
			}
		})
	}
	if _, err := typography.NewFace([]byte("invalid font"), 16); err == nil {
		t.Fatal("accepted invalid font")
	}
}
