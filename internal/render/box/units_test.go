package box_test

import (
	"image"
	"strings"
	"testing"
)

// Fractions add up over a page and are rounded where a box ends up, so
// neither the rows nor the margins between them drift. The numbers are
// Chrome's.
func TestFractionsAddUp(t *testing.T) {
	const rows = `<div style="height:43.64px"></div><div style="height:43.64px"></div><div style="height:43.64px"></div>`
	for _, tc := range []struct {
		name, markup string
		want         image.Rectangle
	}{
		{"rows", rows + `<div id=a style="height:10px"></div>`, image.Rect(0, 131, 300, 141)},
		{"edges", `<div style="height:.5px"></div><div id=a style="height:.4px"></div>`, image.Rect(0, 1, 300, 1)},
		{"margins", `<div style="height:10px;margin-bottom:19.5px"></div><div style="height:10px;margin-bottom:19.5px"></div><div id=a style="height:10px"></div>`, image.Rect(0, 59, 300, 69)},
		{"grid", `<div style="display:grid;grid-template-columns:repeat(7,1fr)"><i></i><i></i><i></i><div id=a style="height:10px"></div></div>`, image.Rect(129, 0, 171, 10)},
		{"flex", `<div style="display:flex"><i style="flex:1"></i><i style="flex:1"></i><div id=a style="flex:1;height:10px"></div></div>`, image.Rect(200, 0, 300, 10)},
		{"floats", `<i style="float:left;width:33.33%;height:10px"></i><i style="float:left;width:33.33%;height:10px"></i><i id=a style="float:left;width:33.33%;height:10px"></i>`, image.Rect(200, 0, 300, 10)},
		{"offset", `<div id=a style="position:absolute;left:10.3px;top:10.3px;width:10.3px;height:10.3px"></div>`, image.Rect(10, 10, 21, 21)},
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px/20px Helvetica">`+tc.markup, 300)
		if got := g["a"].Bounds; got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Chrome rounds a font size to a 64th before multiplying it by the line
// height, so 14.4px text has lines of 23.40625px and not 23.390625.
func TestLineHeightOfRoundedFontSize(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=a style="font-size:14.4px;line-height:1.625">`+strings.Repeat("a<br>", 64)+`</div>`, 390)
	if h := g["a"].Bounds.Dy(); h != 1498 {
		t.Errorf("64 lines are %dpx tall, want 1498", h)
	}
}
