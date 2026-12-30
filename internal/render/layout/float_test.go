package layout_test

import (
	"image"
	"testing"
)

func TestFloatFlow(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0;font:16px sans-serif;line-height:20px}aside{float:left;width:80px;height:40px;margin-right:10px}b{float:right;width:60px;height:60px}</style>
	<aside>Left</aside><b>Right</b><a href="/x">Start</a><br>Second<br>Third<div style="clear:both">End</div>`, 320)
	if l.text("Right").Bounds.Min.X != 260 || l.text("Start").Bounds.Min.X != 90 || l.text("Second").Bounds.Min.X != 90 || l.text("Third").Bounds.Min.X != 0 || l.text("End").Bounds.Min.Y < 60 {
		t.Fatalf("unexpected float positions: %v", l)
	}
	if len(l.Links) != 1 || l.Links[0].Bounds.Min.X != 90 {
		t.Fatal(l.Links)
	}
}

func TestFloatClearAndContainment(t *testing.T) {
	l := place(t, `<style>body{margin:0} section{display:flow-root} div{float:left;width:100px;height:60px}</style>
	<section><div>A</div><div style="float:right;height:100px">B</div>
	<div style="clear:left">C</div></section>After`, 240)
	if l.line("C").Min.Y != 60 || l.line("After").Min.Y != 120 || l.line("After").Min.X != 0 {
		t.Fatalf("unexpected clearing: %v", l)
	}
}

func TestFloatShrinkAndClearfix(t *testing.T) {
	l := place(t, `<style>body{margin:0}aside{float:right}section::before{content:"";display:block;clear:both}</style>
	<aside><div>Side</div><div>More</div></aside>Main<section>Next</section>`, 400)
	if l.line("Side").Min.X < 300 || l.line("Main").Min.Y != 0 || l.line("Next").Min.Y < l.line("More").Max.Y {
		t.Fatalf("unexpected sidebar: %v", l)
	}
}

func TestFloatTableCaptionWrapsToContent(t *testing.T) {
	l := place(t, `<style>body{margin:0}aside{float:right;display:table}div{width:100px}span{display:table-caption}</style><aside><div>X</div><span>the caption should wrap to the width of the box</span></aside>`, 400)
	if l.text("X").Bounds.Min.X != 300 || l.text("the caption should wrap to the width of the box").Bounds.Min.X != 300 {
		t.Fatal(l)
	}
}

func TestIntrinsicNestedBlockEdges(t *testing.T) {
	l := place(t, `<style>body{margin:0}aside{float:right}div{margin-inline:10px;padding-inline:5px}</style><aside><div>word</div></aside>`, 400)
	if l.text("word").Bounds.Max.X != 385 {
		t.Fatal(l)
	}
}

func TestFractionalFloatColumns(t *testing.T) {
	for _, side := range []string{"left", "right"} {
		l := place(t, `<style>body{margin:0}div{float:`+side+`;width:50%;height:32px}</style><div>A</div><div>B</div><div>C</div><div>D</div>`, 315)
		if l.text("A").Bounds.Min.Y != l.text("B").Bounds.Min.Y || l.text("C").Bounds.Min.Y != l.text("D").Bounds.Min.Y || l.text("C").Bounds.Min.Y-l.text("A").Bounds.Min.Y != 32 {
			t.Fatal(side, l)
		}
	}
}

func TestFractionalFloatGutters(t *testing.T) {
	l := place(t, `<style>body{margin:0}div{float:left;width:23.40426%;margin-right:2.12766%}div:last-child{float:right;margin:0}</style><div>A</div><div>B</div><div>C</div><div>D</div>`, 1152)
	if l.text("A").Bounds.Min.Y != l.text("D").Bounds.Min.Y || l.text("D").Bounds.Min.X != 882 {
		t.Fatal(l)
	}
}

func TestFloatSharesIntrinsicLine(t *testing.T) {
	l := place(t, `<body style="margin:0"><aside style="float:right">Label<div style="float:right;width:100px">Menu</div></aside></body>`, 400)
	if l.text("Menu").Bounds.Min.Y != l.text("Label").Bounds.Min.Y || l.text("Label").Bounds.Max.X > 300 || l.text("Menu").Bounds.Min.X != 300 {
		t.Fatal(l)
	}
}

func TestSearchFieldLineHeight(t *testing.T) {
	l := place(t, `<body style="margin:0"><input type="search" style="display:inline-block;line-height:44px;padding:4px;margin-bottom:6px;border:none"><div>Next</div></body>`, 400)
	if l.text("Next").Bounds.Min.Y < 58 {
		t.Fatal(l)
	}
}

func TestFloatedMenu(t *testing.T) {
	const menu = `<style>body,ul{margin:0;padding:0}ul{list-style:none} li{float:left;width:100px} a{display:block;padding:1ex;font-size:16px}</style>
<ul><li><a href="/a">Home</a><li hidden>Skip<li><a href="/b">Docs</a><li style="float:right"><a href="/c">Search</a></ul><p>After</p>`
	for _, width := range []int{480, 240} {
		l := placeWithPaint(t, menu, width)
		if len(l.Links) != 3 {
			t.Fatalf("width %d: %d links", width, len(l.Links))
		}
		a, b, c, d := l.line("Home").Min, l.line("Docs").Min, l.line("Search").Min, l.line("After").Min
		if a.X != 8 || b.X != 108 || a.Y != b.Y || c.X != width-92 || (width == 480 && c.Y != a.Y) || (width == 240 && c.Y <= a.Y) || d != image.Pt(200, 16) {
			t.Errorf("width %d: %v %v %v %v", width, a, b, c, d)
		}
	}
}
