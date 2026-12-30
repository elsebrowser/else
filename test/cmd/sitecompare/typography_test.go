package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/test/pixeldiff"
)

func TestMatchRepeatedWords(t *testing.T) {
	a := []layout.TextSample{{Text: "link", X: 9}, {Text: "link", X: 10}, {Text: "link", X: 400}}
	b := []layout.TextSample{{Text: "link", X: 10}, {Text: "link", X: 12}, {Text: "other", X: 400}}
	pairs := matchWords(a, b)
	if len(pairs) != 2 || pairs[0].Left != 1 || pairs[0].Right != 0 || pairs[1].Right != 1 {
		t.Fatal(pairs)
	}
}

func TestShiftedWordPixels(t *testing.T) {
	bounds := image.Rect(0, 0, 32, 32)
	a, b := image.NewRGBA(bounds), image.NewRGBA(bounds)
	seen := image.NewAlpha(bounds)
	w := layout.TextSample{X: 4, Y: 4, Width: 5, Height: 5}
	a.Set(14, 11, color.White)
	b.Set(12, 12, color.White)
	b.Set(9, 9, color.RGBA{R: pixeldiff.Tolerance + 1, A: 255})
	b.Set(10, 10, color.RGBA{R: pixeldiff.Tolerance, A: 255})
	var p, q wordPair
	measurePair(&p, w, 2, a, b, seen)
	measurePair(&q, w, 2, a, b, seen)
	if p.Pixels != 100 || p.Changed != 3 || p.Remaining != 1 || p.DX != 2 || p.DY != -1 || q.Pixels != 0 {
		t.Fatal(p, q)
	}
}
