package box_test

import (
	"fmt"
	"testing"
)

const standards = `<!doctype html><body style="margin:0;font:16px Helvetica;line-height:20px">`

// Spaces just inside an inline box join the space, or the line's edge,
// outside it, whether or not the text can wrap.
func TestSpacesCollapseAcrossInlines(t *testing.T) {
	for _, wrap := range []string{"normal", "nowrap"} {
		r, g := lay(t, standards+`<div style="white-space:`+wrap+`"><a id=a> one </a> <a id=b> two </a></div><div style="white-space:`+wrap+`"><a id=c>one</a> <a id=d>two</a></div>`, 390)
		// The space after "one" is inside the first link.
		if a, c := g["a"].Bounds, g["c"].Bounds; a.Min.X != 0 || a.Dx() <= c.Dx() || a.Dx() > c.Dx()+6 {
			t.Errorf("%s: first link %v, want one space wider than %v\n%s", wrap, a, c, r.Dump())
		}
		if b, d := g["b"].Bounds, g["d"].Bounds; b.Min.X != d.Min.X || b.Dx() != d.Dx() {
			t.Errorf("%s: second link %v, want the same place as %v", wrap, b, d)
		}
	}
}

func TestPreservedBreaksAndSpaces(t *testing.T) {
	_, g := lay(t, standards+"<div id=lines style='white-space:pre'>a\u2028b\u2029c</div>"+
		"<span id=joined>a \ufeff b</span><br><span id=control>a&nbsp;&nbsp;b</span>", 400)
	if got := g["lines"].Bounds.Dy(); got != 60 {
		t.Errorf("line and paragraph separators gave height %d, want 60", got)
	}
	if a, b := g["joined"].Bounds.Dx(), g["control"].Bounds.Dx(); a != b {
		t.Errorf("spaces around a joiner: width %d, want %d", a, b)
	}
}

func TestSpaceRunContinuesIntoPre(t *testing.T) {
	_, g := lay(t, standards+`<div id=line style="width:32px">a <span style="white-space:pre">    long</span></div>`, 400)
	if got := g["line"].Bounds.Dy(); got != 20 {
		t.Errorf("space run split across lines: height %d, want 20", got)
	}
}

func TestVerticalAlign(t *testing.T) {
	const cell = `display:inline-block;width:10px;height:`
	r, g := lay(t, standards+`<div id=line>x<i id=tall style="`+cell+`60px"></i><i id=top style="`+cell+`10px;vertical-align:top"></i><i id=bottom style="`+cell+`10px;vertical-align:bottom"></i></div>
<div id=centred>x<i id=middle style="`+cell+`40px;vertical-align:middle"></i></div>
<div id=raised>x<span id=base>x</span><sup id=sup style="line-height:0">2</sup><sub id=sub style="line-height:0">2</sub></div>`, 390)
	line, top, bottom := g["line"].Bounds, g["top"].Bounds, g["bottom"].Bounds
	if top.Min.Y != line.Min.Y || bottom.Max.Y != line.Max.Y {
		t.Errorf("top %v and bottom %v, want the edges of %v\n%s", top, bottom, line, r.Dump())
	}
	// Centred on the text, the box covers the line's own leading.
	if d := g["centred"].Bounds.Dy(); d < 40 || d > 41 {
		t.Errorf("centred line %d tall, want about 40", d)
	}
	middle := func(id string) int { return (g[id].Bounds.Min.Y + g[id].Bounds.Max.Y) / 2 }
	if up, down := middle("base")-middle("sup"), middle("sub")-middle("base"); up < 4 || up > 9 || down < 2 || down > 7 {
		t.Errorf("sup is %d above and sub %d below the text", up, down)
	}
	if d := g["raised"].Bounds.Dy(); d != 20 {
		t.Errorf("line with raised text %d tall, want 20", d)
	}
}

// An inline box is as tall as its font, not its line.
func TestInlineBoxHeight(t *testing.T) {
	_, g := lay(t, `<!doctype html><body style="margin:0;font:16px Helvetica;line-height:60px"><div id=line>a <a id=a style="padding:5px 0">link</a></div>`, 390)
	line, a := g["line"].Bounds, g["a"].Bounds
	if line.Dy() != 60 || a.Dy() < 24 || a.Dy() > 32 {
		t.Errorf("link %v in line %v, want the text's height and 10px of padding", a, line)
	}
	if off := (a.Min.Y + a.Max.Y) - (line.Min.Y + line.Max.Y); off < -4 || off > 4 {
		t.Errorf("link %v is not centred in %v", a, line)
	}
}

// Non-breaking spaces keep their width beside other spaces.
func TestNonBreakingSpaceDoesNotCollapse(t *testing.T) {
	_, g := lay(t, standards+`<span id=a>a &nbsp;b</span><br><span id=b>a b</span>`, 390)
	if a, b := g["a"].Bounds.Dx(), g["b"].Bounds.Dx(); a < b+3 {
		t.Errorf("with a non-breaking space %d wide, without %d", a, b)
	}
}

// An inline box's margins move what is around it and are not part of it.
func TestInlinePercentageEdges(t *testing.T) {
	_, g := lay(t, standards+`<div style="width:200px"><span id=a style="margin-left:25%;padding-left:10%"><span id=b>x</span></span></div>`, 390)
	if a, c := g["a"].Bounds, g["b"].Bounds; a.Min.X != 50 || c.Min.X != 70 {
		t.Errorf("inline %v and content %v, want starts at 50px and 70px", a, c)
	}
}

func TestInlineMargins(t *testing.T) {
	_, g := lay(t, standards+`<span id=a style="margin:0 7px 0 5px;padding:0 2px">text</span><span id=b>b</span><br><span id=c>text</span>`, 390)
	a, b, c := g["a"].Bounds, g["b"].Bounds, g["c"].Bounds
	if a.Min.X != 5 || a.Dx() != c.Dx()+4 || b.Min.X != a.Max.X+7 {
		t.Errorf("box %v then %v, want it 4px wider than %v with 5px and 7px around it", a, b, c)
	}
}

// An inline box that wraps has one rectangle per line, which is what its
// border and background are painted from.
func TestInlineBoxHasARectanglePerLine(t *testing.T) {
	r, g := lay(t, `<body style="margin:0;font:16px Helvetica"><p style="width:120px;margin:0">one <code id=code style="border:1px solid;padding:0 4px">two three four five</code> six</p>`, 390)
	if n := len(g["code"].Rects); n < 2 {
		t.Fatalf("%d rectangles, want one per line\n%s", n, r.Dump())
	}
	boxes := 0
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Box != nil {
			boxes++
		}
	}
	if boxes != len(g["code"].Rects) {
		t.Errorf("%d border commands for %d line rectangles", boxes, len(g["code"].Rects))
	}
}

const transitionalDoctype = `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">`

// A transitional doctype leaves a block's own line height out of its lines,
// and that of an inline box with no text of its own.
func TestOlderDoctypeLineHeight(t *testing.T) {
	body := `<body style="margin:0;font:16px/40px Helvetica"><div id=text><span style="line-height:20px">word</span></div>` +
		`<div id=bare>word</div><div id=nested><i><span style="line-height:20px">word</span></i></div><div id=padded><i style="padding:0 1px"><span style="line-height:20px">word</span></i></div><div id=blank><br></div>`
	for _, tc := range []struct {
		doctype string
		heights map[string]int
	}{
		{`<!DOCTYPE html>`, map[string]int{"text": 40, "bare": 40, "nested": 40, "padded": 40, "blank": 40}},
		{transitionalDoctype, map[string]int{"text": 20, "bare": 40, "nested": 20, "padded": 40, "blank": 40}},
	} {
		_, g := lay(t, tc.doctype+body, 200)
		for id, want := range tc.heights {
			if got := g[id].Bounds.Dy(); got != want {
				t.Errorf("%s: %s is %d high, want %d", tc.doctype, id, got, want)
			}
		}
	}
}

// Text can pass the end of its line by a 64th of a pixel, as in Chrome, but a
// float has to fit.
func TestLineSlack(t *testing.T) {
	for _, c := range []struct {
		style, markup string
		over, want    int // how far the content is wider than its box in 64ths, and the lines it takes
	}{
		{"", "<i></i><i></i>", 0, 1},
		{"", "<i></i><i></i>", 1, 1},
		{"", "<i></i><i></i>", 2, 2},
		{"display:flow-root", "<b></b><b></b>", 0, 1},
		{"display:flow-root", "<b></b><b></b>", 1, 2},
	} {
		_, boxes := lay(t, fmt.Sprintf(`<style>i{display:inline-block;width:10px;height:20px;vertical-align:top}b{float:left;width:10px;height:20px}</style>
			<div id=a style="font-size:10px;line-height:20px;width:%fpx;%s">%s</div>`, 20-float64(c.over)/64, c.style, c.markup), 390)
		if got := boxes["a"].Bounds.Dy(); got != 20*c.want {
			t.Errorf("%s %d/64 over: %dpx tall, want %d lines", c.markup, c.over, got, c.want)
		}
	}
}

func TestInlineBaselineSource(t *testing.T) {
	for _, mode := range []string{"horizontal-tb", "vertical-rl", "vertical-lr"} {
		for _, display := range []string{"inline-block", "inline-flex", "inline-grid"} {
			for _, source := range []string{"first", "last"} {
				_, g := lay(t, standards+`<style>body{line-height:0;writing-mode:`+mode+`}span{display:inline-block;width:20px;height:20px}section{display:`+display+`;flex-direction:column;overflow:hidden;baseline-source:`+source+`}</style><span id=mark></span><section><div><span id=first></span></div><div><span id=last></span></div></section>`, 400)
				a, b := g["mark"].Bounds.Min, g[source].Bounds.Min
				if mode == "horizontal-tb" && a.Y != b.Y || mode != "horizontal-tb" && a.X != b.X {
					t.Errorf("%s %s %s: marker %v, selected line %v", mode, display, source, a, b)
				}
			}
		}
	}
}

func TestInlineFlexFieldsetBaseline(t *testing.T) {
	for _, source := range []string{"first", "last"} {
		_, g := lay(t, standards+`<style>body{line-height:0;writing-mode:vertical-lr}span{display:inline-block;width:30px;height:30px}fieldset{display:inline-flex;flex-direction:column;border:5px solid;padding:10px;baseline-source:`+source+`}</style><span id=mark></span><fieldset><legend><span></span></legend><span id=first></span><span id=last></span></fieldset>`, 400)
		if g["mark"].Bounds.Min.X != g[source].Bounds.Min.X || g[source].Bounds.Dx() != 30 {
			t.Errorf("%s: marker %v, flex item %v", source, g["mark"].Bounds, g[source].Bounds)
		}
	}
}

func TestBaselineShiftOnLine(t *testing.T) {
	_, g := lay(t, standards+`<style>span{display:inline-block;width:10px;height:20px}</style>
 <span id=top style="height:80px;baseline-shift:top"></span><span id=center style="baseline-shift:center"></span><span id=bottom style="baseline-shift:bottom"></span>`, 400)
	for id, y := range map[string]int{"top": 0, "center": 30, "bottom": 60} {
		if got := g[id].Bounds.Min.Y; got != y {
			t.Errorf("%s at %d, want %d", id, got, y)
		}
	}
}

func TestInterCharacterJustification(t *testing.T) {
	for _, method := range []string{"none", "inter-character"} {
		var edge int
		for _, cmd := range drawn(t, standards+`<div style="width:200px;text-align-last:justify;text-justify:`+method+`">abc</div>`, 320) {
			edge = max(edge, cmd.Bounds.Max.X)
		}
		if edge == 0 || (edge == 200) != (method == "inter-character") {
			t.Errorf("%s: last character ends at %d", method, edge)
		}
	}
}

func TestInitialLetterExclusion(t *testing.T) {
	for _, direction := range []string{"ltr", "rtl"} {
		_, g := lay(t, standards+`<style>div{font:20px/24px serif;direction:`+direction+`;text-indent:10px}
 div::first-letter{initial-letter:3 drop}</style><div>A<span id=a>x</span><br><span id=b>x</span><br>c<br>d<br>e<br><span id=f>x</span></div>`, 400)
		a, b, f := g["a"].Bounds, g["b"].Bounds, g["f"].Bounds
		if a.Min.X != b.Min.X || b.Min.X == f.Min.X || f.Min.Y-a.Min.Y != 120 {
			t.Errorf("%s: first %v, second %v, after %v", direction, a, b, f)
		}
	}
}

func TestDominantBaseline(t *testing.T) {
	_, g := lay(t, standards+`<div style="dominant-baseline:text-top">X<span><i id=a style="display:inline-block;height:6px;dominant-baseline:auto">X</i><i id=b style="display:inline-block;height:6px;alignment-baseline:text-top">X</i><i id=c style="display:inline-block;height:6px;alignment-baseline:text-bottom">X</i></span></div>`, 300)
	a, b, c := g["a"].Bounds.Min.Y, g["b"].Bounds.Min.Y, g["c"].Bounds.Min.Y
	if a != b || c <= a {
		t.Errorf("inherited top %d, explicit top %d, explicit bottom %d", a, b, c)
	}
}

func TestDoctypeBreakHeight(t *testing.T) {
	for _, tc := range []struct {
		doctype string
		want    int
	}{{"", 20}, {"<!doctype html>", 20}, {transitionalDoctype, 5}} {
		_, g := lay(t, tc.doctype+`<div id=a style="font:20px/1 serif"><br style="line-height:5px"></div>`, 200)
		if got := g["a"].Bounds.Dy(); got != tc.want {
			t.Errorf("doctype %q: line height %d want %d", tc.doctype, got, tc.want)
		}
	}
}

func TestRepeatedWordWrapAcrossStyles(t *testing.T) {
	const word = "abcdefghijklmno"
	r, g := lay(t, standards+`<div style="width:62px;overflow-wrap:anywhere;letter-spacing:0.375px">
<div id=a>`+word+`</div>
<div id=b style="font-size:32px">`+word+`</div>
<div id=c>`+word+`</div></div>`, 390)
	a, b, c := g["a"].Bounds.Dy(), g["b"].Bounds.Dy(), g["c"].Bounds.Dy()
	if a <= 20 || b <= a || c != a {
		t.Fatalf("wrapped heights %d, %d, %d, want extra lines only for the larger font\n%s", a, b, c, r.Dump())
	}
}
