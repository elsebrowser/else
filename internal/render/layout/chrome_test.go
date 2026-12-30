package layout_test

import (
	"image"
	"strings"
	"testing"
)

// Where Chrome puts the element with the id a.
func TestMatchesChrome(t *testing.T) {
	const reset = `<!doctype html><style>body{margin:0}.b{position:absolute;width:20px;height:20px}i{display:inline-block;width:20px}</style>`
	for name, test := range map[string]struct {
		width  int
		markup string
		want   image.Rectangle
	}{
		"margin of a body that scrolls": {400, `<!doctype html><body style="overflow:auto"><p id=a style="height:30px">x</p>`, image.Rect(8, 16, 392, 46)},
		"table over its max-width":      {400, reset + `<div id=a style="float:left"><div style="display:table;max-width:30px"><div style="width:60px;height:9px"></div></div></div>`, image.Rect(0, 0, 60, 9)},
		"row-reverse":                   {300, reset + `<div style="display:flex;flex-direction:row-reverse"><div class=b id=a></div></div>`, image.Rect(280, 0, 300, 20)},
		"column-reverse":                {300, reset + `<div style="display:flex;flex-direction:column-reverse;height:100px"><div class=b id=a></div></div>`, image.Rect(0, 80, 20, 100)},
		"icon in a button":              {390, reset + `<button style="display:block;height:32px;padding:0;border:none"><svg id=a style="display:block;width:24px;height:24px"></svg></button>`, image.Rect(0, 4, 24, 28)},
		"centred near an edge":          {300, reset + `<div style="position:relative"><div style="display:flex;justify-content:center;width:40px"><div class=b id=a style="width:auto"><i></i> <i></i> <i></i></div></div></div>`, image.Rect(0, 0, 40, 20)},
		"indented first line":           {300, reset + `<div style="text-indent:50px;font-size:10px"><i id=a style="height:5px;vertical-align:top"></i><br>B</div>`, image.Rect(50, 0, 70, 5)},
		"indent is inherited":           {300, reset + `<div style="text-indent:10%"><p style="margin:0"><i id=a style="height:18px"></i></p></div>`, image.Rect(30, 0, 50, 18)},
		"indent only on the first line": {300, reset + `<div style="text-indent:50px;font-size:10px;line-height:10px">A<br><i id=a style="height:5px;vertical-align:top"></i></div>`, image.Rect(0, 10, 20, 15)},
		"inline percentage height":      {300, reset + `<div style="height:60px"><i id=a style="height:50%"></i></div>`, image.Rect(0, 0, 20, 30)},
		"percentage beside a block":     {300, reset + `<div style="height:60px"><i id=a style="height:50%"></i><p>x</p></div>`, image.Rect(0, 0, 20, 30)},
		"mixed width of a column":       {300, reset + `<table cellspacing=0 cellpadding=0 width=200><col style="width:calc(20% + 80px)"><tr><td><i></i><td id=a style="height:30px"><i></i></table>`, image.Rect(100, 0, 200, 30)},
		"width of a grouped column":     {300, reset + `<table cellspacing=0 cellpadding=0><colgroup><col width=90><col></colgroup><tr><td>A<td id=a style="height:30px"><i></i></table>`, image.Rect(90, 0, 110, 30)},
		"fractional lines":              {300, reset + `<div id=a style="line-height:20.4px">` + strings.Repeat("A<br>", 10) + `</div>`, image.Rect(0, 0, 300, 204)},
	} {
		t.Run(name, func(t *testing.T) {
			g, ok := measure(t, test.markup, test.width)["a"]
			if !ok {
				t.Fatal("missing geometry for #a")
			}
			if got := g.Bounds; got != test.want {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
