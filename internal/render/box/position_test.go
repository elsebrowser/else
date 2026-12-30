package box_test

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/layout"

	xhtml "golang.org/x/net/html"
)

func expect(t *testing.T, g map[string]box.Geometry, want map[string]image.Rectangle) {
	t.Helper()
	for id, rect := range want {
		if g[id].Bounds != rect {
			t.Errorf("%s: %v, want %v", id, g[id].Bounds, rect)
		}
	}
}

// Offsets resolve against the padding box of the nearest positioned
// ancestor, however deep the box is written.
func TestAbsoluteUsesThePaddingBox(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=cb style="position:relative;width:300px;height:200px;padding:10px;border:5px solid"><div><div><div id=corner style="position:absolute;top:0;right:0;width:50px;height:20px"></div><div id=low style="position:absolute;bottom:10px;left:10%;width:50%;height:25%"></div></div></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"cb":     image.Rect(0, 0, 330, 230),
		"corner": image.Rect(275, 5, 325, 25),
		"low":    image.Rect(37, 160, 197, 215),
	})
}

// A containing block with an automatic height is sized by its flow content
// first. A box pinned to its top and bottom then takes that height, and a
// percentage height inside the pinned box resolves against it.
func TestAbsoluteWaitsForTheFinalSize(t *testing.T) {
	r, g := lay(t, `<body style="margin:0"><div id=cb style="position:relative;width:300px"><div id=cover style="position:absolute;top:0;bottom:0;left:0;right:0"><div id=fill style="height:100%"></div></div><div style="height:77px"></div><p style="margin:10px 0">text</p></div>`, 390)
	h := g["cb"].Bounds.Dy()
	if h <= 77 {
		t.Fatalf("containing block is %d tall\n%s", h, r.Dump())
	}
	expect(t, g, map[string]image.Rectangle{"cover": image.Rect(0, 0, 300, h), "fill": image.Rect(0, 0, 300, h)})
}

// With no width and one offset, the box shrinks to its content.
func TestAbsoluteShrinksToFit(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px Helvetica"><div style="position:relative;width:300px;height:50px"><div id=tip style="position:absolute;right:10px;top:5px;padding:2px"><span id=text>Label</span></div></div>`, 390)
	if got, want := g["tip"].Bounds.Dx(), g["text"].Bounds.Dx()+4; got != want {
		t.Errorf("tip is %d wide, want %d", got, want)
	}
	if g["tip"].Bounds.Max.X != 290 {
		t.Errorf("tip %v, want its right edge at 290", g["tip"].Bounds)
	}
}

// A fixed box passes through positioned ancestors to the viewport, and an
// absolute box with no positioned ancestor uses the viewport too.
func TestFixedAndRootAbsoluteUseTheViewport(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div style="position:relative;margin:40px;width:100px;height:2000px"><div id=bar style="position:fixed;bottom:0;left:0;right:0;height:30px"></div><div><div id=badge style="position:absolute;right:0;top:10px;width:20px;height:20px"></div></div></div><div id=free style="position:absolute;right:5px;bottom:5px;width:10px;height:10px"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureStyles(400)
	boxes := styled(&page, p.Styles, nil, 400, 600).Geometry()
	want := map[string]image.Rectangle{"bar": image.Rect(0, 570, 400, 600), "badge": image.Rect(120, 50, 140, 70), "free": image.Rect(385, 585, 395, 595)}
	for n := range page.DOM.Descendants() {
		if id, ok := state.Attr(n, "id"); ok && boxes[n].Bounds != want[id] {
			t.Errorf("%s: %v, want %v", id, boxes[n].Bounds, want[id])
		}
	}
}

// A fixed box inside another positioned box is placed in the viewport too, or
// in a transformed box around them.
func TestFixedInsidePositionedBoxes(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}.f{position:fixed;width:10px;height:10px}.a{position:absolute;top:50px;left:40px;width:100px;height:100px}</style>
<div class=a><div id=placed class=f style="right:0;top:7px"></div><div style="height:30px"></div><div id=static class=f></div></div>
<div class=f style="top:20px;left:20px"><div class=a><div id=deep class=f style="top:5px;left:6px"></div></div></div>
<div class=a style="transform:translateX(0)"><div class=a><div id=held class=f style="top:1px;left:2px"></div></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"placed": image.Rect(380, 7, 390, 17),
		"static": image.Rect(40, 80, 50, 90),
		"deep":   image.Rect(6, 5, 16, 15),
		"held":   image.Rect(42, 51, 52, 61),
	})
}

// A positioned box inside an inline box does not split the line, and a
// relative offset moves a box without moving what follows it.
func TestPositionedBoxLeavesTheFlowAlone(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/1.5 Helvetica"><div style="position:relative;width:300px"><span id=s>one <b style="position:absolute;left:200px;top:0" id=out>out</b> two</span></div><div id=moved style="position:relative;top:7px;left:3px;height:10px"></div><div id=next style="height:10px"></div>`, 390)
	if n := len(g["s"].Rects); n != 1 {
		t.Errorf("span is on %d lines: %v", n, g["s"].Rects)
	}
	if g["out"].Bounds.Min != image.Pt(200, 0) {
		t.Errorf("out at %v", g["out"].Bounds.Min)
	}
	expect(t, g, map[string]image.Rectangle{"moved": image.Rect(3, 31, 393, 41), "next": image.Rect(0, 34, 390, 44)})
}

// A box with no offsets stays where it was written, plus its margins, and
// takes no room there.
func TestPositionedBoxStaysWhereItWasWritten(t *testing.T) {
	const out = `<div id=out style="position:absolute;width:20px;height:10px;margin:3px 0 0 4px"></div>`
	const word = `<span style="display:inline-block;vertical-align:top;width:50px;height:20px"></span>`
	at := func(x, y int) image.Rectangle { return image.Rect(x+4, y+3, x+24, y+13) }
	inline := strings.Replace(out, "position", "display:inline-block;position", 1)
	next := `<div id=next style="height:10px"></div>`
	for _, tc := range []struct {
		name, body string
		out        image.Rectangle
		next       int
	}{
		{"after a margin", `<div style="height:30px;margin-bottom:16px"></div>` + out + next, at(0, 46), 46},
		{"between collapsing margins", `<div style="height:30px;margin-bottom:16px"></div> ` + out + ` <div id=next style="height:10px;margin-top:20px"></div>`, at(0, 46), 50},
		{"first", out + next, at(0, 0), 0},
		{"in padding", `<div style="padding:7px">` + out + `</div>` + next, at(7, 7), 14},
		{"block after text", `<div>` + word + out + `</div>` + next, at(0, 20), 20},
		{"inline after text", `<div>` + word + inline + word + `</div>` + next, at(50, 0), 20},
		{"inside an inline box", `<div>` + word + `<b>` + inline + word + `</b></div>` + next, at(50, 0), 20},
		{"wrapped", `<div style="width:80px">` + word + ` ` + inline + word + `</div>` + next, at(0, 20), 40},
		{"after a line break", `<div>` + word + `<br>` + inline + word + `</div>` + next, at(0, 20), 40},
		{"centred", `<div style="text-align:center">` + inline + `</div>` + next, at(100, 0), 0},
		{"in a split inline box", `<span>` + word + `<div style="height:30px"></div>` + out + `</span>` + next, at(0, 50), 50},
		{"in a table cell", `<table cellspacing=0 cellpadding=0><tr><td>` + word + `<td>` + out + `</table>` + next, at(50, 10), 20},
		{"in a flex row", `<div style="display:flex;height:60px;justify-content:center;align-items:flex-end">` + out + `</div>` + next, at(88, 47), 60},
		{"in a flex column", `<div style="display:flex;flex-direction:column;height:60px;justify-content:center;align-items:flex-end">` + out + `</div>` + next, at(176, 24), 60},
		{"in a grid", `<div style="display:grid;height:60px;align-items:center">` + out + `</div>` + next, at(0, 24), 60},
		{"in a flex item", `<div style="display:flex"><span style="width:40px"></span><span>` + out + `</span></div>` + next, at(40, 0), 0},
	} {
		for _, position := range []string{"absolute", "fixed"} {
			body := strings.ReplaceAll(tc.body, "position:absolute", "position:"+position)
			r, g := lay(t, `<!DOCTYPE html><body style="margin:0;width:200px;font:16px/20px Helvetica">`+body, 200)
			if g["out"].Bounds != tc.out || g["next"].Bounds.Min.Y != tc.next {
				t.Errorf("%s, %s: at %v with the next box at %d, want %v and %d\n%s", tc.name, position, g["out"].Bounds, g["next"].Bounds.Min.Y, tc.out, tc.next, r.Dump())
			}
		}
	}
}

func TestAutomaticMarginsBetweenOffsets(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}main{position:relative;width:200px;height:100px}main>*{position:absolute;inset:0;width:60px;height:40px}</style><main>
<div id=both style="margin:auto"></div><div id=start style="margin:auto 10px 10px auto"></div><div id=end style="margin:10px auto auto 10px"></div>
<div id=wide style="margin:auto;width:300px;height:120px"></div><input id=field type=checkbox style="width:auto;height:auto;margin:auto"></main>`, 400)
	for id, want := range map[string]image.Rectangle{
		"both":  image.Rect(70, 30, 130, 70),
		"start": image.Rect(130, 50, 190, 90),
		"end":   image.Rect(10, 10, 70, 50),
		"wide":  image.Rect(0, -10, 300, 110),
		"field": image.Rect(94, 44, 107, 57),
	} {
		if got := g[id].Bounds; got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
}

// A relative offset moves an inline box and what is in it, not what is around it.
func TestRelativeInline(t *testing.T) {
	page := func(css string) string {
		return `<body style="margin:0;font:16px Helvetica"><div id=block>before <a id=link style="` + css + `">link <i id=inner>inner</i> <b id=atom style="display:inline-block;width:20px;height:10px"></b></a> <span id=after>after</span></div>`
	}
	_, still := lay(t, page(""), 390)
	_, moved := lay(t, page("position:relative;top:38px;left:-5px"), 390)
	by := image.Pt(-5, 38)
	expect(t, moved, map[string]image.Rectangle{
		"link":  still["link"].Bounds.Add(by),
		"inner": still["inner"].Bounds.Add(by),
		"atom":  still["atom"].Bounds.Add(by),
		"after": still["after"].Bounds,
		"block": still["block"].Bounds,
	})
}

// ::placeholder rules, under either name, style the hint and not typed text.
func TestPlaceholderColour(t *testing.T) {
	for css, want := range map[string]color.RGBA{
		"": {117, 117, 117, 255}, "input::placeholder{color:#bbb}": {187, 187, 187, 255}, "::-webkit-input-placeholder{color:#bbb}": {187, 187, 187, 255},
	} {
		page, err := html.Parse([]byte("<style>input{color:red}" + css + "</style><input placeholder=hint><input value=typed>"))
		if err != nil {
			t.Fatal(err)
		}
		list, err := layout.Page(&page, 390)
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range list.Commands {
			if cmd.Text == "hint" && cmd.Colour != want || cmd.Text == "typed" && cmd.Colour != (color.RGBA{255, 0, 0, 255}) {
				t.Errorf("%q: %s is %v", css, cmd.Text, cmd.Colour)
			}
		}
	}
}

// Layout and paint containment hold positioned boxes, but not on table rows.
func TestContainmentHolds(t *testing.T) {
	for style, want := range map[string]int{"contain:paint": 30, "contain:layout": 30, "contain:size": 0, "display:table-row;contain:layout": 0} {
		_, g := lay(t, `<body style="margin:0"><div style="height:30px"></div><div style="`+style+`"><div id=in style="position:absolute;top:0;width:9px;height:9px"></div></div>`, 100)
		if got := g["in"].Bounds.Min.Y; got != want {
			t.Errorf("%s: at %d, want %d", style, got, want)
		}
	}
}

// An open modal dialog is placed in the window and painted last, whatever it is
// inside and whatever comes after it.
func TestFullscreenCoversViewport(t *testing.T) {
	page, err := html.Parse([]byte(`<style>#f{margin:20px;width:10px;height:20px;max-width:15px}#f::backdrop{background:green}</style><div id=f></div>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "div" {
			n.Attr = append(n.Attr, xhtml.Attribute{Key: state.StateMark, Val: "fullscreen"})
		}
	}
	p := layout.Prepared{Page: &page}
	p.EnsureStyles(390)
	r := styled(&page, p.Styles, nil, 390, 300)
	defer r.Close()
	if got := named(&page, r)["f"].Bounds; got != image.Rect(0, 0, 390, 300) {
		t.Errorf("fullscreen bounds %v", got)
	}
}

func TestModalDialogIsInTheTopLayer(t *testing.T) {
	page, err := html.Parse([]byte(`<style>body{margin:0}</style><div style="contain:layout;position:absolute;top:50px;left:40px;width:100px;height:100px;opacity:.5"><dialog id=d open style="margin:0;top:0;left:0;padding:0;border:0;width:30px;height:20px;background:#00f"><p style="margin:0;height:5px;background:#0f0;position:relative;z-index:1"></p></dialog></div>
<div style="position:absolute;top:0;left:0;width:90px;height:90px;z-index:9;background:#f00"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "dialog" {
			n.Attr = append(n.Attr, xhtml.Attribute{Key: state.StateMark, Val: "modal"})
		}
	}
	p := layout.Prepared{Page: &page}
	p.EnsureStyles(390)
	r := styled(&page, p.Styles, nil, 390, 300)
	defer r.Close()
	if got := named(&page, r)["d"].Bounds; got != image.Rect(0, 0, 30, 20) {
		t.Errorf("dialog at %v", got)
	}
	list := r.Paint(nil)
	commands := list.Commands
	if list.Fixed != nil {
		commands = append(commands, list.Fixed.Commands...)
	}
	var painted []string
	for _, c := range commands {
		if c.Node != nil && (c.Node.Data == "dialog" || c.Node.Data == "p" || c.Node.Data == "div") && c.Colour.A != 0 {
			painted = append(painted, c.Node.Data)
		}
	}
	if got := strings.Join(painted, " "); got != "div dialog p" {
		t.Errorf("painted %s", got)
	}
}

// A table between a left and a right offset is as wide as its cells need,
// where a block would fill the space.
func TestPositionedTableHugsItsCells(t *testing.T) {
	_, g := lay(t, `<div style="position:relative;width:400px;height:100px"><table id=t cellspacing=0 cellpadding=0 style="position:absolute;left:10px;right:10px"><tr><td style="width:50px">a</td></tr></table><div id=d style="position:absolute;left:10px;right:10px">a</div></div>`, 600)
	if w := g["t"].Bounds.Dx(); w != 50 {
		t.Errorf("table is %dpx wide, want 50", w)
	}
	if w := g["d"].Bounds.Dx(); w != 380 {
		t.Errorf("block is %dpx wide, want 380", w)
	}
}

// A block inside an inline box with a relative position moves with the box.
func TestBlockInRelativeInlineMoves(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/20px serif"><span style="position:relative;left:30px;top:5px">a<div id=d style="height:10px">b</div>c</span>`, 800)
	if at := g["d"].Bounds.Min; at.X != 30 || at.Y != 25 {
		t.Errorf("the block is at %v, want (30,25)", at)
	}
}

func TestControlFillsBetweenOffsets(t *testing.T) {
	_, g := lay(t, `<!DOCTYPE html><style>body{margin:0}main{position:relative;width:200px;height:100px}input{position:absolute;inset:10px;margin:0;border:0;padding:0}</style>
<main><input id=go type=submit value=Go></main>`, 400)
	if got, want := g["go"].Bounds, image.Rect(10, 10, 190, 90); got != want {
		t.Errorf("button: %v, want %v", got, want)
	}
}

// Offsets leave a placed box less room to fit its content in, but its least
// and greatest widths and its padding are parts of the whole box it is in.
func TestPlacedPercentagesIgnoreOffsets(t *testing.T) {
	long := strings.Repeat("word ", 60)
	for _, tc := range []struct {
		style, inside string
		want          image.Rectangle
	}{
		{"left:50%;min-width:100%", "x", image.Rect(500, 0, 1500, 18)},
		{"right:50%;min-width:100%", "x", image.Rect(-500, 0, 500, 18)},
		{"left:50%;max-width:20%", "", image.Rect(500, 0, 500, 0)},
		{"left:50%;padding-left:10%", "", image.Rect(500, 0, 600, 0)},
	} {
		_, g := lay(t, `<!DOCTYPE html><body style="margin:0;font:16px Helvetica"><section style="position:relative;width:1000px;height:300px"><div id=d style="position:absolute;top:0;`+tc.style+`">`+tc.inside+`</div></section>`, 1200)
		if got := g["d"].Bounds; got != tc.want {
			t.Errorf("%s: box is at %v, want %v", tc.style, got, tc.want)
		}
	}
	_, g := lay(t, `<!DOCTYPE html><body style="margin:0;font:16px Helvetica"><section style="position:relative;width:1000px;height:300px"><div id=cap style="position:absolute;top:0;left:50%;max-width:20%">`+long+`</div><div id=fit style="position:absolute;top:0;left:50%;max-width:80%">`+long+`</div></section>`, 1200)
	if capped, fitted := g["cap"].Bounds.Dx(), g["fit"].Bounds.Dx(); capped != 200 || fitted != 500 {
		t.Errorf("boxes are %d and %d wide, want 200 and 500", capped, fitted)
	}
}

func TestRelativeInsetHeightBasis(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div><div id=a style="position:relative;top:calc(10px + 10%);bottom:3px;height:20px"></div></div>
	<table style="border-spacing:0"><tbody style="height:10px"><tr style="position:relative;top:100%"><td style="padding:0"><div id=b style="width:40px;height:80px"></div></td></tr></tbody></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, -3, 390, 17),
		"b": image.Rect(0, 30, 40, 110),
	})
}

func TestPositionedInlinePaddingBox(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="padding:10px"><span id=cb style="position:relative;border:3px solid;padding:4px">A<br>Longer<span id=cover style="position:absolute;inset:0"></span></span></div>`, 390)
	expect(t, g, map[string]image.Rectangle{"cover": g["cb"].Bounds.Inset(3)})
}

func TestAbsoluteCrossedInsetsAndContentHeight(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="position:relative;width:20px;height:20px">
	<div id=a style="position:absolute;inset:18px;min-width:12px;min-height:12px;margin:auto"></div>
	<div id=b style="position:absolute;inset:0;max-height:fit-content"><div style="height:8px"></div></div>
	<div id=c style="display:table;position:absolute;inset:0;margin:auto;width:10px"><div style="height:6px"></div></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(18, 12, 30, 24),
		"b": image.Rect(0, 0, 20, 8),
		"c": image.Rect(5, 7, 15, 13),
	})
}

func TestVerticalSelfAlignment(t *testing.T) {
	_, g := lay(t, `<body style="margin:0">
	<div style="position:relative;writing-mode:vertical-rl;direction:rtl;width:80px;height:60px">
	  <div id=block style="width:10px;height:20px;justify-self:center"></div>
	  <div id=abs style="position:absolute;inset:0;width:20px;height:10px;writing-mode:horizontal-tb;direction:ltr;align-self:self-start;justify-self:start"></div>
	</div>
	<div style="position:relative;width:100px;height:20px">
	  <div id=overflow style="position:absolute;left:-20px;right:-10px;width:160px;height:10px;justify-self:center"></div>
	</div>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"block": image.Rect(70, 20, 80, 40), "abs": image.Rect(0, 50, 20, 60),
		"overflow": image.Rect(-20, 60, 140, 70),
	})
}

func TestAbsoluteFlexSafeOuterBlock(t *testing.T) {
	_, g := lay(t, `<style>
	body{margin:0}section{position:relative;width:200px;height:100px}
	section>div{display:flex;flex-direction:column;margin-left:120px;width:60px;height:100px}
	i{position:absolute;align-self:safe center;height:10px;width:120px}
	</style><section><div><i id=fit style="width:80px"></i><i id=overflow></i>
	<i id=unsafe style="align-self:unsafe center"></i></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"fit": image.Rect(110, 0, 190, 10), "overflow": image.Rect(100, 0, 220, 10), "unsafe": image.Rect(90, 0, 210, 10),
	})
}

// Positioned boxes that pass the bottom of the page can be scrolled to, even
// where all of the page is in one. Fixed boxes stay in the window.
func TestPositionedBoxesLengthenThePage(t *testing.T) {
	for markup, want := range map[string]int{
		`<body style="position:absolute;margin:10px"><div style="height:1500px">`:                                       1510,
		`<body style="margin:0"><div style="position:absolute;top:1000px;width:9px;height:50px">`:                       1050,
		`<body style="margin:0"><div style="height:40px"><div style="position:fixed;top:1000px;width:9px;height:50px">`: 40,
	} {
		r, _ := lay(t, markup, 390)
		if got := r.Paint(nil).Bounds.Dy(); got != want {
			t.Errorf("%s: page height %d, want %d", markup, got, want)
		}
	}
}
