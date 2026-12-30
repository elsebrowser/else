package box_test

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Controls take the shared natural sizes where CSS leaves them automatic.
func TestControlSizes(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		want         image.Point
	}{
		{"text", `<input id=a>`, image.Pt(154, 22)},
		{"text columns", `<input id=a size=8 type=search>`, image.Pt(70, 22)},
		{"text line height", `<input id=a style="line-height:40px">`, image.Pt(154, 46)},
		{"text own padding", `<input id=a style="padding:5px 8px 0 6px;width:496px;height:25px">`, image.Pt(514, 34)},
		{"text padding", `<input id=a style="padding:10px;border:2px solid">`, image.Pt(170, 40)},
		{"text border box", `<input id=a style="padding:10px;box-sizing:border-box;width:200px;height:44px">`, image.Pt(200, 44)},
		{"text percentage", `<input id=a style="width:50%">`, image.Pt(308, 22)},
		{"textarea", `<textarea id=a></textarea>`, image.Pt(182, 38)},
		{"textarea rows", `<textarea id=a rows=6 cols=40>some words</textarea>`, image.Pt(342, 102)},
		{"textarea fixed", `<textarea id=a style="width:200px;height:90px">some words</textarea>`, image.Pt(206, 96)},
		{"select", `<select id=a><option>One<option selected>Another choice<option>Three</select>`, image.Pt(108, 20)},
		{"select plain", `<select id=a style="appearance:none;padding:4px"><option>One</select>`, image.Pt(36, 26)},
		{"select plain, longest option", `<select id=a style="appearance:none;padding:4px"><option>One<option>Another choice</select>`, image.Pt(100, 26)},
		{"select fixed", `<select id=a style="width:200px;height:40px"><option>One</select>`, image.Pt(200, 40)},
		{"checkbox", `<input id=a type=checkbox>`, image.Pt(13, 13)},
		{"radio fixed", `<input id=a type=radio style="width:20px;height:20px">`, image.Pt(20, 20)},
		{"range", `<input id=a type=range>`, image.Pt(129, 16)},
		{"submit", `<input id=a type=submit value="Send it">`, image.Pt(58, 22)},
		{"reset", `<input id=a type=reset>`, image.Pt(51, 22)},
		{"flex item", `<div style="display:flex"><input id=a style="flex:1"><button>Go</button></div>`, image.Pt(566, 22)},
	} {
		_, g := lay(t, `<body style="margin:0;font:16px Helvetica">`+tc.markup, 600)
		if got := g["a"].Bounds.Size(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A closed menu takes neither its font nor its line height from the page, and
// is as tall as its own font. Chrome gives a plain one 47 by 19 pixels in Arial,
// which is a little smaller than the font of these tests.
func TestMenuSizes(t *testing.T) {
	for style, want := range map[string]image.Point{
		"":                                         {48, 20},
		"line-height:30px":                         {48, 20},
		"font:11px Arial":                          {43, 16},
		"font:16px Helvetica":                      {54, 22},
		"font:24px Arial":                          {71, 32},
		"font:16px Helvetica;border:0":             {52, 20},
		"font:16px Helvetica;zoom:2":               {107, 45},
		"font:16px Helvetica;height:40px":          {54, 40},
		"font:16px Helvetica;padding:4px 8px":      {70, 30},
		"font:16px Helvetica;border:2px solid red": {56, 24},
		"font:16px Helvetica;appearance:none":      {38, 20},
		"font:16px Helvetica;appearance:none;line-height:30px": {38, 32},
	} {
		_, g := lay(t, `<body style="margin:0;font:20px/30px Georgia"><select id=a style="`+style+`"><option>Auto<option>Light<option>Dark</select>`, 600)
		if got := g["a"].Bounds.Size(); got != want {
			t.Errorf("%q: %v, want %v", style, got, want)
		}
	}
}

// Text controls take no font or colour from the page around them either.
func TestFieldsHaveTheirOwnFont(t *testing.T) {
	for _, markup := range []string{`<input id=a>`, `<input id=a type=search>`, `<textarea id=a></textarea>`} {
		_, plain := lay(t, `<!doctype html><body style="margin:0">`+markup, 600)
		_, styled := lay(t, `<!doctype html><body style="margin:0;font:italic 700 24px/40px monospace;letter-spacing:3px;color:red">`+markup, 600)
		if a, b := plain["a"].Bounds.Size(), styled["a"].Bounds.Size(); a != b {
			t.Errorf("%s: %v, but %v in a styled page", markup, a, b)
		}
	}
}

// A list of several choices has room for four unless it says how many. It sits
// on the bottom of the text beside it, so it starts at the top of its line.
func TestMultipleSelect(t *testing.T) {
	for size, want := range map[string]int{"": 74, "size=2": 38} {
		_, g := lay(t, `<body style="margin:0;font:16px Helvetica"><p id=p style="margin:0">Name <select id=a multiple `+size+`><option>One</select></p>`, 600)
		if p, a := g["p"].Bounds, g["a"].Bounds; a.Dy() != want || a.Min.Y != p.Min.Y || a.Max.Y != p.Max.Y {
			t.Errorf("%q: list at %v in %v, want it %d high", size, a, p, want)
		}
	}
}

func TestListBoxLineHeight(t *testing.T) {
	_, g := lay(t, `<select multiple size=3 id=list style="line-height:24px"><option id=row>One</select>`, 600)
	list, row := g["list"].Bounds.Dy()-2, g["row"].Bounds.Dy()
	if row != 26 || list != 3*row {
		t.Errorf("list content height %d, option height %d, want three 26px rows", list, row)
	}
}

// A block field keeps its natural width, and one in a row shrinks only as far
// as it must.
func TestFieldWidths(t *testing.T) {
	for markup, want := range map[string]image.Point{
		`<input id=a style="display:block">`:                 {154, 22},
		`<input id=a style="max-width:60px">`:                {68, 22},
		`<input id=a type=submit style="padding:10px 20px">`: {86, 40},
		`<div style="display:flex;width:300px;align-items:start"><input id=a style="min-width:0"><div style="flex:none;width:200px">side</div></div>`: {100, 22},
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px Helvetica">`+markup, 600)
		if got := g["a"].Bounds.Size(); got != want {
			t.Errorf("%s: %v, want %v", markup, got, want)
		}
	}
}

// A button is as wide as its label even as a block, unless it is stretched.
func TestBlockButtons(t *testing.T) {
	for markup, stretched := range map[string]bool{
		`<button id=a style="display:block">Go</button>`:                                  false,
		`<button id=a style="display:flex">Go</button>`:                                   false,
		`<div style="display:flex;flex-direction:column"><button id=a>Go</button></div>`:  true,
		`<div style="display:grid"><button id=a>Go</button></div>`:                        true,
		`<button id=a style="display:block;width:100%;box-sizing:border-box">Go</button>`: true,
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px Helvetica">`+markup, 600)
		if got := g["a"].Bounds.Dx(); got == 600 != stretched {
			t.Errorf("%s: %d wide", markup, got)
		}
	}
}

// Text beside a field, a menu or a button is level with the text in it.
func TestControlsSitOnTheBaseline(t *testing.T) {
	for control, want := range map[string][3]int{ // the height of the line, and the top and bottom of the control
		`<input id=a>`: {22, 0, 22},
		`<input id=a style="padding:10px;margin:5px 0">`: {50, 5, 45},
		`<select id=a><option>One</select>`:              {20, 0, 20},
		`<textarea id=a></textarea>`:                     {41, 0, 38},
		`<input id=a type=checkbox>`:                     {18, 2, 15},
	} {
		_, g := lay(t, `<body style="margin:0;font:16px Helvetica"><p id=p style="margin:0">Name `+control+`</p>`, 600)
		if a := g["a"].Bounds; [3]int{g["p"].Bounds.Dy(), a.Min.Y, a.Max.Y} != want {
			t.Errorf("%s: %v in %v, want %v", control, a, g["p"].Bounds, want)
		}
	}
}

// A field is as tall as its line, unless that is no taller than the font size.
func TestFieldLineHeight(t *testing.T) {
	for line, want := range map[string]int{"50.6px": 91, "41px": 81, "2": 120} {
		_, g := lay(t, `<!doctype html><body style="margin:0"><input id=a style="display:block;font:40px Helvetica;border:0;padding:20px;line-height:`+line+`">`, 900)
		if got := g["a"].Bounds.Dy(); got != want {
			t.Errorf("%s: %d tall, want %d", line, got, want)
		}
	}
	_, g := lay(t, `<!doctype html><body style="margin:0;font:40px Helvetica"><input id=a style="display:block;font:inherit;line-height:1"><input id=b style="display:block;font:inherit;line-height:normal">`, 900)
	if a, b := g["a"].Bounds.Dy(), g["b"].Bounds.Dy(); a != b {
		t.Errorf("a short line makes a field %d tall, want %d", a, b)
	}
}

// The label of a button too short for it starts at the top of its padding, and
// the button still lines up with the text beside it.
func TestShortButton(t *testing.T) {
	for _, markup := range []string{`<input type=submit value=Go id=a style="%s">`, `<button id=a style="%s">Go</button>`} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:16px Helvetica"><p id=p style="margin:0">x`+fmt.Sprintf(markup, "font:inherit;border:0;width:0;height:0;padding:8px 16px")+`</p>`, 600)
		if a, p := g["a"].Bounds, g["p"].Bounds; a.Min.Y != 0 || a.Dy() != 16 || p.Dy() <= 16 {
			t.Errorf("%s: %v in %v", markup, a, p)
		}
	}
}

// A button has a grey face and a thin, rounded edge, in black text, until the
// page gives it a background or a border. It takes no font from the page.
func TestButtonBezel(t *testing.T) {
	face, white := color.RGBA{239, 239, 239, 255}, color.RGBA{255, 255, 255, 255}
	for _, tc := range []struct {
		css     string
		border  int
		rounded bool
		face    color.RGBA
	}{
		{"", 1, true, face},
		{"padding:10px", 1, true, face},
		{"background:#fff", 2, false, white},
		{"border:0", 0, false, face},
		{"appearance:none", 2, false, face},
		// The browser's own values end it too, once the page sets them.
		{"background-color:#efefef", 2, false, face},
		{"background-image:none", 2, false, face},
		{"border:2px outset #767676", 2, false, face},
		{"border-left-width:2px", 2, false, face},
		{"border-start-start-radius:0", 2, false, face},
		{"background-color:var(--x,#efefef)", 2, false, face},
		// These leave it as it is.
		{"background:revert;border:revert;border-radius:revert", 1, true, face},
		{"border-block-start-color:red;border-top-color:revert", 1, true, face},
		{"background-repeat:no-repeat", 1, true, face},
		{"border-top-style:nonsense;background-color:12px", 1, true, face},
	} {
		for _, markup := range []string{`<input id=a type=submit value=Go style="%s">`, `<button id=a style="%s">Go</button>`} {
			root, err := html.Parse(strings.NewReader(`<!doctype html><body style="color:red;font:italic bold 20px Georgia;letter-spacing:3px">` + fmt.Sprintf(markup, tc.css)))
			if err != nil {
				t.Fatal(err)
			}
			for n, c := range styles.Compute(root) {
				if id, _ := state.Attr(n, "id"); id != "a" {
					continue
				}
				if c.Families != "Arial" || c.Bold || c.Italic || c.LetterSpacing != 0 {
					t.Errorf("%s: inherits the page's font: %q %+v", markup, c.Families, c.Style)
				}
				rounded := c.Bezel()
				if c.Borders.Widths()[0] != tc.border || rounded != tc.rounded || c.Background != tc.face || c.Colour != (color.RGBA{A: 255}) {
					t.Errorf("%s %q: border %v, rounded %t, face %v, text %v", markup, tc.css, c.Borders.Widths(), rounded, c.Background, c.Colour)
				}
			}
		}
	}
}

// A text area has a thin, rounded edge until the page gives it a background or
// a border, even the ones it has.
func TestTextareaBezel(t *testing.T) {
	for css, rounded := range map[string]bool{
		"": true, "padding:9px": true, "background:revert": true,
		"background:#fff": false, "border:1px solid #767676": false, "border-radius:0": false, "all:unset;appearance:auto": false,
	} {
		root, err := html.Parse(strings.NewReader(`<!doctype html><textarea style="` + css + `"></textarea>`))
		if err != nil {
			t.Fatal(err)
		}
		for n, c := range styles.Compute(root) {
			if n.Data != "textarea" {
				continue
			}
			if c.Bezel() != rounded {
				t.Errorf("%q: rounded %t, want %t", css, !rounded, rounded)
			}
		}
	}
}

// So does a text field, though its own border takes up 2px.
func TestFieldBezel(t *testing.T) {
	for css, want := range map[string][4]int{"": {1, 1, 1, 1}, "padding:9px": {1, 1, 1, 1}, "background:#fff": {2, 2, 2, 2}, "border:3px solid": {3, 3, 3, 3}, "appearance:none": {2, 2, 2, 2}} {
		drew := false
		for _, cmd := range drawn(t, `<input style="`+css+`">`, 300) {
			drew = drew || cmd.Box != nil && cmd.Box.Border == want
		}
		if !drew {
			t.Errorf("%q: no border of %v", css, want)
		}
	}
}

// Only the button has the edge, and not the boxes inside it.
func TestButtonHasOneEdge(t *testing.T) {
	r, _ := lay(t, `<style>b::before{content:"x"}button::before{content:"y"}</style><button>Go <b>on</b><div>now</div></button>`, 600)
	edges := 0
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Box != nil && cmd.Box.Border == [4]int{1, 1, 1, 1} {
			edges++
		}
	}
	if edges != 1 {
		t.Errorf("%d edges, want 1", edges)
	}
}

// The thin edge is only painted. What is in a button is placed inside the
// two pixel border that it has in CSS.
func TestButtonEdgeIsOnlyPainted(t *testing.T) {
	r, g := lay(t, `<body style="margin:0"><button id=b style="position:relative;width:50px;height:50px"><span id=a style="position:absolute;left:10px;top:5px">Q</span></button>`, 600)
	if got := g["a"].Bounds.Min.Sub(g["b"].Bounds.Min); got != image.Pt(12, 7) {
		t.Errorf("positioned child is at %v, want 12,7", got)
	}
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Box != nil && cmd.Box.Border == [4]int{1, 1, 1, 1} {
			return
		}
	}
	t.Error("no thin edge")
}

// A text area has rounded corners until the page gives it a border.
func TestTextareaCorners(t *testing.T) {
	for css, want := range map[string]bool{"": true, "border:1px solid red": false} {
		rounded := false
		for _, c := range drawn(t, `<textarea style="`+css+`"></textarea>`, 300) {
			rounded = rounded || c.Box != nil && c.Box.Corners != [4]image.Point{}
		}
		if rounded != want {
			t.Errorf("%q: rounded %t", css, rounded)
		}
	}
}

// A line height that is a length is rounded to a 64th of a pixel, and one that is
// a multiple of the font size is cut down to it.
func TestLineHeightsAddUp(t *testing.T) {
	for style, want := range map[string]int{
		"font-size:11pt;line-height:14pt":       1195, // 64 lines of 18 43/64
		"font-size:14px;line-height:1.33333333": 1194, // 64 lines of 18 42/64
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0"><div id=a style="`+style+`">`+strings.Repeat("x<br>", 64)+`</div>`, 300)
		if got := g["a"].Bounds.Dy(); got != want {
			t.Errorf("%s: 64 lines are %dpx tall, want %d", style, got, want)
		}
	}
}

// A field fills its grid column, unlike an image.
func TestFieldFillsItsGridColumn(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;grid-template-columns:300px 100px"><input id=a><div style="height:50px"></div></div>`, 600)
	if got := g["a"].Bounds.Size(); got != image.Pt(300, 50) {
		t.Errorf("field is %v, want 300 by 50", got)
	}
}

// A hidden input has no box, and a menu shows its chosen option only.
func TestHiddenInputAndMenuLabel(t *testing.T) {
	r, g := lay(t, `<body style="margin:0"><input id=hidden type=hidden value=x><select id=a><option>One<option selected>Two</select>`, 600)
	if !g["hidden"].Bounds.Empty() {
		t.Errorf("hidden input has a box: %v", g["hidden"].Bounds)
	}
	var shown []paint.Command
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Text != "" {
			shown = append(shown, cmd)
		}
	}
	if len(shown) != 1 || shown[0].Text != "Two" {
		t.Fatalf("menu paints %v", shown)
	}
	if y := shown[0].Dot.Y.Round(); y < 14 || y > 24 {
		t.Errorf("label baseline %d is not in the middle of %v", y, g["a"].Bounds)
	}
}

// A video is 300 by 150 until its attributes or CSS say otherwise, and its
// contents are never shown.
func TestVideoSizes(t *testing.T) {
	for markup, want := range map[string]image.Point{
		`<video id=a>No video</video>`:                                              {300, 150},
		`<video id=a style="display:block"></video>`:                                {300, 150},
		`<video id=a width=640 height=360></video>`:                                 {640, 360},
		`<video id=a width=640 height=360 style="width:320px;height:auto"></video>`: {320, 180},
		`<video id=a style="width:400px"></video>`:                                  {400, 150},
		`<video id=a style="display:block;width:100%;aspect-ratio:16/9"></video>`:   {600, 338},
		`<video id=a style="width:100px;height:80px"></video>`:                      {100, 80},
		`<video id=a style="max-height:75px"></video>`:                              {300, 75},
	} {
		_, g := lay(t, `<body style="margin:0">`+markup, 600)
		if got := g["a"].Bounds.Size(); got != want {
			t.Errorf("%s: %v, want %v", markup, got, want)
		}
	}
}

// Height limits scale an image's width with them.
func TestImageHeightLimits(t *testing.T) {
	g := layPictures(t, `<body style="margin:0"><img id=most style="display:block;max-height:50px"><img id=least style="display:block;width:40px;height:10px;min-height:30px">`, 600)
	if got := g["most"].Bounds.Size(); got != image.Pt(100, 50) {
		t.Errorf("max-height gives %v", got)
	}
	if got := g["least"].Bounds.Size(); got != image.Pt(40, 30) {
		t.Errorf("min-height gives %v", got)
	}
}

// A list box shows none of its options that aren't displayed. A closed menu still
// has the text of the one it has selected.
func TestHiddenOptions(t *testing.T) {
	for markup, shown := range map[string]bool{
		`<select size=4><option>one</select>`:                                 true,
		`<select size=4><option style="display:none">one</select>`:            false,
		`<select size=4><optgroup style="display:none"><option>one</select>`:  false,
		`<select size=4><option style="display:none">one<option>two</select>`: true,
		`<select><option style="display:none">one</select>`:                   true,
	} {
		found := false
		for _, cmd := range drawn(t, `<body>`+markup, 300) {
			found = found || cmd.Text != ""
		}
		if found != shown {
			t.Errorf("%s: text %v", markup, found)
		}
	}
}

func TestButtonOwnLineHeight(t *testing.T) {
	_, g := lay(t, `<!DOCTYPE html><body style="margin:0;font:16px/40px Helvetica"><input id=plain type=submit value=Go style="border:0;padding:0"><input id=tall type=submit value=Go style="border:0;padding:0;line-height:30px">`, 400)
	if plain, tall := g["plain"].Bounds.Dy(), g["tall"].Bounds.Dy(); plain >= 30 || tall != 30 {
		t.Errorf("buttons are %d and %d high, want one under 30 and one of 30", plain, tall)
	}
}

// A menu drawn as a CSS box is as tall as its line, to a part of a pixel.
func TestStyledSelectKeepsLineHeight(t *testing.T) {
	_, g := lay(t, `<!DOCTYPE html><body style="margin:0;font:14.4px Helvetica">`+strings.Repeat(`<select style="display:block;font-size:14.4px;appearance:none;line-height:2.2;padding:0;border:0"><option>All</select>`, 16)+`<div id=end>x</div>`, 400)
	if got := g["end"].Bounds.Min.Y; got != 507 {
		t.Errorf("sixteen menus end at %d, want 507", got)
	}
}

// A list shows its options, and not the text that is loose in it.
func TestListWithLooseText(t *testing.T) {
	cmds := drawn(t, `<select size=4>loose<option>One</select>`, 600)
	if got := said(cmds); len(got) != 1 || got[0] != "One" {
		t.Errorf("list paints %q", got)
	}
}

// Text too tall for the padding of its field stays half way down it.
func TestFieldTextInTallPadding(t *testing.T) {
	top := func(padding string) int {
		for _, c := range drawn(t, `<input value=foo style="height:30px;box-sizing:border-box;border:1px solid;font-size:18px;line-height:1;padding:`+padding+`">`, 300) {
			if c.Text == "foo" {
				return c.Bounds.Min.Y
			}
		}
		t.Fatal("no text")
		return 0
	}
	if got, want := top("10px"), top("0 10px"); got != want {
		t.Errorf("text is at %d with padding above it, want %d", got, want)
	}
}

// A button that is displayed as a part of a table is in a line of text instead.
func TestButtonAsTablePart(t *testing.T) {
	for _, display := range []string{"table-cell", "table-row", "table-caption"} {
		_, g := lay(t, `<style>button{display:`+display+`;vertical-align:bottom;width:100px}</style><button id=a style="height:100px">a</button><button id=b>b</button>`, 400)
		a, b := g["a"].Bounds, g["b"].Bounds
		if b.Min.X < a.Max.X || b.Max.Y != a.Max.Y || b.Dy() >= a.Dy() {
			t.Errorf("%s: %v then %v", display, a, b)
		}
	}
}
