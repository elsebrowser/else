package decoration

import (
	"image"
	"image/color"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"

	"golang.org/x/net/html"
)

// Borders and inset shadows paint over background images, and the colour and
// outer shadows below them.
func TestBordersPaintOverBackgroundImages(t *testing.T) {
	const gradient = "background:linear-gradient(red,blue) blue;"
	for _, test := range []struct{ style, want string }{
		{gradient, "colour image"},
		{gradient + "border:2px solid", "box:colour image box:border"},
		{gradient + "box-shadow:1px 1px red", "box:colour,outer image"},
		{gradient + "box-shadow:1px 1px red,inset 1px 1px red", "box:colour,outer image box:inset"},
		{"background:blue;border:2px solid;box-shadow:1px 1px red,inset 1px 1px red", "box:colour,border,outer,inset"},
	} {
		root, err := html.Parse(strings.NewReader(`<p style="` + test.style + `">x`))
		if err != nil {
			t.Fatal(err)
		}
		styled := styles.Compute(root)
		for n := range root.Descendants() {
			if n.Data != "p" {
				continue
			}
			c := styled[n]
			var got []string
			for _, cmd := range Commands(n, &c, Box{Bounds: image.Rect(0, 0, 50, 20), Border: c.Borders.Widths()}, nil) {
				if cmd.Gradient != nil {
					got = append(got, "image")
					continue
				}
				var parts []string
				if cmd.Colour != (color.RGBA{}) {
					parts = append(parts, "colour")
				}
				if cmd.Box == nil {
					got = append(got, strings.Join(parts, ","))
					continue
				}
				if cmd.Box.Border != [4]int{} {
					parts = append(parts, "border")
				}
				for _, shadow := range cmd.Box.Shadows {
					if shadow.Inset {
						parts = append(parts, "inset")
					} else {
						parts = append(parts, "outer")
					}
				}
				got = append(got, "box:"+strings.Join(parts, ","))
			}
			if s := strings.Join(got, " "); s != test.want {
				t.Errorf("%s: %s, want %s", test.style, s, test.want)
			}
		}
	}
}

// A colour covers the box that background-clip names, under a whole border.
func TestColourClip(t *testing.T) {
	for clip, want := range map[string]image.Rectangle{
		"border-box": image.Rect(0, 0, 50, 40), "padding-box": image.Rect(2, 2, 48, 38), "content-box": image.Rect(7, 7, 43, 33),
		"content-box,padding-box": image.Rect(7, 7, 43, 33),
	} {
		root, err := html.Parse(strings.NewReader(`<p style="background:blue;border:2px solid;padding:5px;border-radius:9px;background-clip:` + clip + `">x`))
		if err != nil {
			t.Fatal(err)
		}
		styled := styles.Compute(root)
		for n := range root.Descendants() {
			if n.Data != "p" {
				continue
			}
			c := styled[n]
			var colour, border image.Rectangle
			for _, cmd := range Commands(n, &c, Box{Bounds: image.Rect(0, 0, 50, 40), Border: c.Borders.Widths(), Padding: [4]int{5, 5, 5, 5}}, nil) {
				if cmd.Colour != (color.RGBA{}) {
					colour = cmd.Bounds
				}
				if cmd.Box != nil && cmd.Box.Border != [4]int{} {
					border = cmd.Bounds
				}
			}
			if colour != want || border != image.Rect(0, 0, 50, 40) {
				t.Errorf("%s: colour covers %v, border %v, want %v", clip, colour, border, want)
			}
		}
	}
}

func TestBorderAreaMask(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<p style="background:blue;border:6px double transparent;background-clip:border-area">x`))
	if err != nil {
		t.Fatal(err)
	}
	styled := styles.Compute(root)
	for n := range root.Descendants() {
		if n.Data != "p" {
			continue
		}
		c := styled[n]
		commands := Commands(n, &c, Box{Bounds: image.Rect(0, 0, 80, 40), Border: c.Borders.Widths()}, nil)
		for _, cmd := range commands {
			if cmd.Colour.A == 0 {
				continue
			}
			if cmd.Letters == nil || len(cmd.Letters.Commands) != 1 {
				t.Fatal("missing border mask")
			}
			mask := cmd.Letters.Commands[0].Box
			if mask == nil || mask.BorderColour[0].A != 255 || mask.BorderStyle != c.Borders.Styles() || mask.Border != c.Borders.Widths() {
				t.Fatalf("mask = %+v", mask)
			}
			return
		}
	}
	t.Fatal("missing clipped background")
}

func TestInsetRadiusFitsOuterBox(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<p style="border-radius:200% 0 0 0">x`))
	if err != nil {
		t.Fatal(err)
	}
	styled := styles.Compute(root)
	for n := range root.Descendants() {
		if n.Data == "p" {
			c := styled[n]
			corners := InnerCorners(&c, Box{Bounds: image.Rect(0, 0, 200, 200), Border: [4]int{50, 50, 50, 50}})
			if corners[0] != image.Pt(150, 150) {
				t.Fatal(corners)
			}
			return
		}
	}
	t.Fatal("missing p")
}

func TestBackgroundCrossFade(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<p style="background-image:cross-fade(url(red) 25%,url(blue))">x`))
	if err != nil {
		t.Fatal(err)
	}
	styled := styles.Compute(root)
	for n := range root.Descendants() {
		if n.Data != "p" {
			continue
		}
		c := styled[n]
		if len(c.Backgrounds.Images) != 1 || c.Backgrounds.Images[0].Mix == nil {
			t.Fatal("missing cross-fade")
		}
		layer := c.Backgrounds.Images[0]
		sources := layer.Mix.Sources
		images := Images{}
		for i, ink := range []color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}} {
			img := image.NewRGBA(image.Rect(0, 0, 1, 1))
			img.SetRGBA(0, 0, ink)
			images[sources[i]] = img
		}
		if got := images.picture(layer).At(0, 0); got != (color.RGBA{R: 64, B: 191, A: 255}) {
			t.Fatal(got)
		}
		return
	}
	t.Fatal("missing p")
}

func TestGradientCrossFade(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<p style="background-image:cross-fade(linear-gradient(red,blue) 25%,blue)">x`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range styles.Compute(root) {
		if n.Data != "p" {
			continue
		}
		if len(c.Backgrounds.Images) != 1 || c.Backgrounds.Images[0].Gradient == nil {
			t.Fatal("missing gradient")
		}
		stops := c.Backgrounds.Images[0].Gradient.Stops
		if len(stops) != 2 || stops[0].Colour != (color.RGBA{R: 64, B: 191, A: 255}) || stops[1].Colour != (color.RGBA{B: 255, A: 255}) {
			t.Fatalf("unexpected stops %v", stops)
		}
		return
	}
	t.Fatal("missing p")
}
