package box_test

import (
	"image"
	"strings"
	"testing"
)

// A legend is in the middle of the top border of its fieldset.

func TestLegend(t *testing.T) {
	const css = `<style>*{margin:0;padding:0;font-size:10px;line-height:20px} fieldset{border:4px solid;min-width:0} legend{width:50px} p{height:30px}</style>`
	for _, tc := range []struct {
		name, body, tag string
		x, y, w, h      int
	}{
		{"in the middle of the border", `<fieldset><legend>a</legend><p></p></fieldset>`, "legend", 4, 0, 50, 20},
		{"what follows is under it", `<fieldset><legend>a</legend><p></p></fieldset>`, "p", 4, 20, 792, 30},
		{"the fieldset holds it", `<fieldset><legend>a</legend><p></p></fieldset>`, "fieldset", 0, 0, 800, 54},
		{"a thick border holds it", `<fieldset style="border-width:40px"><legend>a</legend><p></p></fieldset>`, "legend", 40, 10, 50, 20},
		{"a set height includes what it adds", `<fieldset style="height:60px"><legend>a</legend></fieldset>`, "fieldset", 0, 0, 800, 68},
		{"not the first child", `<fieldset><p></p><legend>a</legend></fieldset>`, "p", 4, 20, 792, 30},
		{"in a box that is not there", `<fieldset><div style="display:contents"><legend>a</legend></div><p></p></fieldset>`, "legend", 4, 0, 50, 20},
		{"centred by its margins", `<fieldset><legend style="margin:0 auto">a</legend></fieldset>`, "legend", 375, 0, 50, 20},
		{"a float is not in the border", `<fieldset><legend style="float:left">a</legend><p></p></fieldset>`, "legend", 4, 4, 50, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, g := lay(t, css+"<body>"+strings.Replace(tc.body, "<"+tc.tag, "<"+tc.tag+" id=x", 1), 800)
			if got, want := g["x"].Bounds, image.Rect(tc.x, tc.y, tc.x+tc.w, tc.y+tc.h); got != want {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

// The border is not painted behind a legend.
func TestLegendGap(t *testing.T) {
	const page = `<style>*{margin:0;padding:0;font-size:10px;line-height:20px} fieldset{border:4px solid red} legend{width:50px;margin-left:10px}</style><body><fieldset><legend>a</legend></fieldset>`
	for _, cmd := range drawn(t, page, 300) {
		if cmd.Box == nil || cmd.Box.Border == [4]int{} {
			continue
		}
		if cmd.Clip == nil {
			t.Fatal("the border is painted whole")
		}
		if gap := image.Rect(14, 8, 64, 12); cmd.Clip.Overlaps(gap) {
			t.Errorf("%v is painted, over %v", *cmd.Clip, gap)
		}
	}
}
