package box_test

import (
	"image"
	"strings"
	"testing"
)

// Columns inside a column go on in the next one, with their own columns as tall
// as the room they have in each.
func TestNestedColumnsAreCut(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="column-count:1;width:200px;height:300px">
		<div id=i style="column-count:1;height:500px"><div id=b style="height:600px"></div></div></div>`, 800)
	// 300 of it in the first, then 200, and the last 100 in a second column of its own.
	if i, b := g["i"].Bounds, g["b"].Bounds; i != image.Rect(0, 0, 416, 300) || b != image.Rect(0, 0, 632, 300) {
		t.Errorf("the columns are at %v and what is in them at %v", i, b)
	}
	// What is too tall for the room left goes to the next column, where it fits.
	_, g = lay(t, `<body style="margin:0"><div style="columns:2;column-gap:0;width:600px;column-fill:auto;height:100px">
		<div style="height:70px"></div>
		<div style="width:40px;column-width:20px;column-gap:0;column-fill:auto">
			<div id=a style="height:20px"></div><div id=b style="height:50px;contain:size"></div></div></div>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; a != image.Rect(0, 70, 20, 90) || b != image.Rect(300, 0, 320, 50) {
		t.Errorf("the blocks are at %v and %v", a, b)
	}
	// Columns with no room for their first line start in the next column.
	_, g = lay(t, `<body style="margin:0"><div style="columns:2;column-gap:0;width:64px;height:40px;column-fill:auto;font:16px/32px monospace">
		<div>W</div><div style="columns:2;column-gap:0"><div id=a>I</div><div id=b style="break-before:column">N</div></div></div>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; a.Min != image.Pt(32, 0) || b.Min != image.Pt(48, 0) {
		t.Errorf("the blocks are at %v and %v", a, b)
	}
}

// Columns that follow their contents are tall enough for a positioned box to
// stay in them, and in columns with some room it goes on into the next.
func TestColumnsHoldPositionedBoxes(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=m style="columns:1;width:100px"><div style="height:50px"></div>
		<div style="position:relative;height:13px"><div id=p style="position:absolute;width:100%;height:50px"></div></div></div>`, 800)
	if m, p := g["m"].Bounds, g["p"].Bounds; m != image.Rect(0, 0, 100, 100) || p != image.Rect(0, 50, 100, 100) {
		t.Errorf("the columns are at %v and the box at %v", m, p)
	}
	_, g = lay(t, `<body style="margin:0"><div style="columns:2;column-fill:auto;column-gap:0;width:100px;height:100px">
		<div id=i style="columns:2;column-fill:auto;column-gap:0;width:50px"><div style="position:relative">
		<div id=p style="position:absolute;width:25px;height:400px"></div></div></div></div>`, 800)
	if p := g["p"].Bounds; p != image.Rect(0, 0, 100, 100) {
		t.Errorf("the box is at %v", p)
	}
}

// Columns with a height of their own go on in rows, one below another and a
// row gap apart, and a box across the columns starts where a row would.
func TestColumnsWrapIntoRows(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=m style="columns:2 / 0;width:100px;gap:20px 0;column-fill:auto">
		<div id=a style="contain:size;height:20px"></div><div id=b style="contain:size;height:20px"></div>
		<div id=c style="contain:size;height:20px"></div><div id=d style="contain:size;height:20px"></div></div>`, 800)
	if b, c, d := g["b"].Bounds, g["c"].Bounds, g["d"].Bounds; b.Min != image.Pt(50, 0) || c.Min != image.Pt(0, 20) || d.Min != image.Pt(50, 20) || g["m"].Bounds.Dy() != 20 {
		t.Errorf("the blocks are at %v, %v and %v in %v", b, c, d, g["m"].Bounds)
	}
	_, g = lay(t, `<body style="margin:0"><div id=m style="columns:2;column-height:40px;width:100px;gap:20px 0">
		<div id=s style="column-span:all;height:50px"></div><div id=a style="height:80px"></div></div>`, 800)
	if a := g["a"].Bounds; a != image.Rect(0, 60, 100, 100) || g["m"].Bounds.Dy() != 100 {
		t.Errorf("the block is at %v in %v", a, g["m"].Bounds)
	}
	// A height is enough to make columns, and nowrap sends them to the side.
	_, g = lay(t, `<body style="margin:0"><div style="column-height:40px;row-gap:20px;width:100px"><div id=a style="height:80px"></div></div>
		<div style="column-height:40px;column-wrap:nowrap;column-gap:0;width:100px"><div id=b style="height:80px"></div></div>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; a != image.Rect(0, 0, 100, 100) || b != image.Rect(0, 100, 200, 140) {
		t.Errorf("the blocks are at %v and %v", a, b)
	}
}

func deepColumns() string {
	const depth = 14
	return `<style>div{columns:2;column-gap:0;border:2px solid}</style>` + strings.Repeat("<div>a", depth) + strings.Repeat("<p>text</p></div>", depth)
}

// Balancing nested columns can split fragments repeatedly without doing
// another full layout. Count allocations as well as layouts to catch both.
func TestDeepColumns(t *testing.T) {
	markup := deepColumns()
	var layouts int
	allocs := testing.AllocsPerRun(1, func() {
		r, _ := layoutMarkup(t, markup, 800)
		layouts = r.Stats.Layouts
		r.Close()
	})
	// About 45 layouts and 6.3 million allocations at depth 14.
	if layouts > 100 || allocs > 12_000_000 {
		t.Fatalf("%d layouts, %.0f allocations", layouts, allocs)
	}
}

func BenchmarkDeepColumns(b *testing.B) {
	markup := deepColumns()
	b.ReportAllocs()
	for b.Loop() {
		r, _ := layoutMarkup(b, markup, 800)
		r.Close()
	}
}

func TestNestedColumnsFloatEndBorder(t *testing.T) {
	_, g := lay(t, `<div style="columns:12;column-fill:auto;height:2px">
 <div style="columns:1;text-indent:1000px"><ruby> </ruby>
 <div id=f style="float:left;border-bottom:3px solid"><div style="columns:10;height:10px;contain:size"></div></div>
 </div></div>`, 800)
	if bounds := g["f"].Bounds; bounds.Empty() || bounds.Dx() > 800 {
		t.Errorf("float continued outside columns: %v", bounds)
	}
}

// Columns are only as tall as a positioned box needs to fit in all of them.
func TestColumnsFitPositioned(t *testing.T) {
	_, g := lay(t, `<style>*{margin:0}</style><div id=m style="column-count:2;column-gap:0;width:100px"><div style="position:relative"><div style="height:100px"></div><div style="position:absolute;top:0;width:50px;height:200px"></div></div><div style="column-span:all"></div></div>`, 800)
	if got := g["m"].Bounds.Dy(); got != 100 {
		t.Errorf("columns %d high, want 100", got)
	}
}
