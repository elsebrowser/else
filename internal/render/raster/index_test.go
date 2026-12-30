package raster

import (
	"image"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"
)

func TestRowCandidates(t *testing.T) {
	list := &paint.List{Bounds: image.Rect(0, 0, 1024, 512*12), Commands: make([]paint.Command, 100)}
	for i := range list.Commands {
		list.Commands[i].Bounds = image.Rect(0, 3000, 40, 3010)
	}
	list.Commands[0].Bounds = list.Bounds
	list.Commands[7] = paint.Command{Bounds: image.Rect(0, 489, 40, 505), Style: &typography.Style{Size: 16}}
	list.Commands[9] = paint.Command{Bounds: image.Rect(0, 410, 40, 460), Box: &paint.Box{Shadows: []paint.Shadow{{Offset: image.Pt(0, 60), Blur: 6.5}}}}
	clip := image.Rect(0, 2000, 100, 4000)
	list.Commands[10] = paint.Command{Bounds: list.Bounds, Clip: &clip}
	list.Commands[12].Bounds = image.Rect(0, 1024, 40, 1200)
	p := Painter{list: list}
	for _, tc := range []struct {
		y    int
		want []int
	}{{1024, []int{0, 7, 9}}, {1025, []int{0, 7, 9, 12}}} {
		got, indexed := p.candidates(image.Rect(0, 512, 512, tc.y))
		if !indexed || !slices.Equal(got, tc.want) {
			t.Fatal(got, indexed)
		}
	}
	for i := range list.Commands {
		list.Commands[i].Bounds = list.Bounds
	}
	if buildIndex(list) != nil {
		t.Fatal("expected bounded fallback for overlapping commands")
	}
}
