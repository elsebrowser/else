package box_test

import (
	"image/color"
	"reflect"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

func TestFirstLetter(t *testing.T) {
	type piece struct {
		text string
		size float64
		left int
	}
	red := color.RGBA{255, 0, 0, 255}
	for source, want := range map[string][]piece{
		"<p>Hello":                         {{"H", 40, 0}, {"ello", 16, -1}},
		"<p> “(H”) x":                      {{"“(H”)", 40, 0}, {"x", 16, -1}},
		"<p><b>A</b>":                      {{"A", 40, 0}},
		"<p style='display:flex'>ab":       {{"ab", 16, 0}},
		"<p class=float>Once":              {{"O", 40, 0}, {"nce", 16, -1}},
		"<div><section>ab</section></div>": {{"a", 40, 0}, {"b", 16, -1}},
	} {
		page, err := html.Parse([]byte(`<!doctype html><style>body,p{margin:0}p::first-letter,div::first-letter{font-size:40px;background:red}.float::first-letter{float:left}</style>` + source))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.EnsureViewport(400, 300)
		r := styled(&page, p.Styles, nil, 400, 300)
		list := r.Paint(nil)
		r.Close()
		var got []piece
		end, backgrounds := 0, 0
		for _, cmd := range list.Commands {
			if cmd.Colour == red {
				backgrounds++
			}
			if cmd.Text == "" || cmd.Text == " " {
				continue
			}
			// Floats paint first, so compare where each piece starts only
			// with the one before it.
			left := cmd.Bounds.Min.X
			if left > 0 && left >= end {
				left = -1
			}
			end = cmd.Bounds.Max.X
			got = append(got, piece{cmd.Text, cmd.Style.Size, left})
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", source, got, want)
		}
		if styled := want[0].size == 40; styled != (backgrounds == 1) {
			t.Errorf("%s: %d backgrounds", source, backgrounds)
		}
	}
}
