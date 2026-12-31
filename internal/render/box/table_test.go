package box_test

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
)

// Columns share their widths down the table, and the space the content does
// not need goes to the columns with no width of their own.
func TestTableMissingCells(t *testing.T) {
	checkRects(t, "trailing columns", plain+`<table id=t style="border-spacing:5px"><col span=3 style="width:40px"><col style="width:50%"><tr><td style="padding:0;height:10px"></td></tr></table>`, 300,
		map[string]image.Rectangle{"t": image.Rect(0, 0, 265, 20)})
	checkRects(t, "percentages past 100", plain+`<table id=t style="border-spacing:5px"><col span=4 style="width:50%"><tr><td style="padding:0;width:10px;height:10px"></td><td style="padding:0;width:10px"></td></tr></table>`, 300,
		map[string]image.Rectangle{"t": image.Rect(0, 0, 35, 20)})
}

func TestTableColumns(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0 style="width:300px"><tbody id=body><tr id=r1><td id=a style="width:50px;height:10px"></td><td id=b><div style="width:60px;height:20px"></div></td></tr><tr id=r2><td id=c><div style="width:20px;height:10px"></div></td><td id=d></td></tr></tbody></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 300, 30), "body": image.Rect(0, 0, 300, 30),
		"r1": image.Rect(0, 0, 300, 20), "r2": image.Rect(0, 20, 300, 30),
		"a": image.Rect(0, 0, 50, 20), "b": image.Rect(50, 0, 300, 20),
		"c": image.Rect(0, 20, 50, 30), "d": image.Rect(50, 20, 300, 30),
	})
}

// A table with no width fits its content, and one that is too narrow for
// its content is widened to it.
func TestTableFitsItsContent(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=auto><tr><td id=a><div style="width:40px;height:10px"></div></td><td id=b><div style="width:60px"></div></td></tr></table><table id=small cellspacing=0 cellpadding=0 style="width:20px"><tr><td><div style="width:70px;height:10px"></div></td></tr></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"auto": image.Rect(0, 0, 110, 16), "a": image.Rect(2, 2, 44, 14), "b": image.Rect(46, 2, 108, 14),
		"small": image.Rect(0, 16, 70, 26),
	})
}

// Percentage columns take their share of the table, and widen a table that
// is sized by its content so the other columns still fit beside them.
func TestTablePercentageColumns(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0 style="width:400px"><tr><td id=a style="width:25%;height:10px"></td><td id=b></td></tr></table><table id=u cellspacing=0 cellpadding=0><tr><td width="25%" style="height:10px"></td><td id=c><div style="width:100px"></div></td><td width="25%"></td></tr></table>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 100, 10), "b": image.Rect(100, 0, 400, 10),
		"u": image.Rect(0, 10, 200, 20), "c": image.Rect(50, 10, 150, 20),
	})
}

// A spanning cell covers its columns and rows, and widens or heightens them
// only by what they lack.
func TestTableSpans(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0><tr><td id=a colspan=2><div style="width:100px;height:10px"></div></td><td id=b rowspan=2><div style="width:30px;height:60px"></div></td></tr><tr><td id=c><div style="width:20px;height:10px"></div></td><td id=d><div style="width:20px"></div></td></tr></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 130, 60), "a": image.Rect(0, 0, 100, 30), "b": image.Rect(100, 0, 130, 60),
		"c": image.Rect(0, 30, 50, 60), "d": image.Rect(50, 30, 100, 60),
	})
}

// Cells are as tall as their row. Their content sits in the middle in an
// HTML table unless it is aligned, and on a shared baseline otherwise.
func TestTableVerticalAlignment(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table cellspacing=0 cellpadding=0><tr><td id=tall style="height:50px;width:10px"></td><td><div id=mid style="width:10px;height:10px"></div></td><td style="vertical-align:top"><div id=top style="width:10px;height:10px"></div></td><td valign=bottom><div id=low style="width:10px;height:10px"></div></td></tr></table><div style="display:table"><div style="display:table-cell"><div id=x style="width:10px;height:10px"></div></div><div style="display:table-cell;height:30px"></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"mid": image.Rect(10, 20, 20, 30), "top": image.Rect(20, 0, 30, 10), "low": image.Rect(30, 40, 40, 50),
		"x": image.Rect(0, 50, 10, 60),
	})
}

// Collapsed borders are shared: each cell has half of the line beside it,
// and the wider of two borders wins.
func TestTableCollapsedBorders(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellpadding=0 style="border-collapse:collapse"><tr><td id=a style="border:2px solid red"><div id=x style="width:20px;height:10px"></div></td><td id=b style="border:4px solid red"><div id=y style="width:20px;height:10px"></div></td></tr></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"x": image.Rect(2, 4, 22, 14), "y": image.Rect(26, 4, 46, 14), "t": image.Rect(0, 0, 50, 18),
	})
}

// A caption takes the width of the table, which is never narrower than the
// caption's longest word.
func TestTableCaption(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0><caption id=c><div style="height:20px"></div></caption><tr><td id=a><div style="width:50px;height:10px"></div></td></tr></table><div id=u style="display:table"><div id=pic style="width:80px;height:10px"></div><div id=d style="display:table-caption;caption-side:bottom"><div style="float:left;width:50px;height:5px"></div><div style="float:left;width:50px;height:5px"></div></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 50, 30), "c": image.Rect(0, 0, 50, 20), "a": image.Rect(0, 20, 50, 30),
		"u": image.Rect(0, 30, 80, 50), "pic": image.Rect(0, 30, 80, 40), "d": image.Rect(0, 40, 80, 50),
	})
}

// Content that is not in a cell, and cells that are not in a table, get the
// missing boxes around them. A table given another display is not a table.
func TestTableMissingParts(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div><div id=a style="display:table-cell;width:20px;height:10px"></div> <div id=b style="display:table-cell;width:30px"></div></div><table id=t style="display:block" cellspacing=0 cellpadding=0><tr><td id=c style="width:40px;height:10px"></td></tr></table><table style="display:flex"><tr id=r><td>a</td></tr></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 20, 10), "b": image.Rect(20, 0, 50, 10),
		"t": image.Rect(0, 10, 390, 20), "c": image.Rect(0, 10, 40, 20),
	})
}

// An empty table with a height shares it among its rows.
func TestTableHeight(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0 style="height:90px;width:50px"><tr id=a><td style="height:10px"></td></tr><tr id=b><td style="height:20px"></td></tr></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 50, 90), "a": image.Rect(0, 0, 50, 30), "b": image.Rect(0, 30, 50, 90),
	})
}

// A collapsed row takes its height and spacing out of the table, but the
// columns stay as wide as if it were there.
func TestTableCollapsedRows(t *testing.T) {
	const cell = `<td style="padding:0"><div style="height:20px;width:`
	row := func(id, style, width string) string {
		return `<tr id=` + id + ` style="` + style + `">` + cell + width + `"></div></td></tr>`
	}
	const gone = "visibility:collapse"
	checkRects(t, "rows and spacing", plain+`<table id=t style="border-spacing:5px">`+row("a", "", "30px")+row("b", gone, "80px")+row("c", "", "30px")+`</table>`, 300,
		map[string]image.Rectangle{"t": image.Rect(0, 0, 90, 55), "a": image.Rect(5, 5, 85, 25), "b": image.Rect(5, 30, 85, 30), "c": image.Rect(5, 30, 85, 50)})
	checkRects(t, "given height", plain+`<table id=t style="border-spacing:0;height:150px">`+row("a", "", "30px")+row("b", gone, "30px")+row("c", "", "30px")+`</table><p id=p style="margin:0">x</p>`, 300,
		map[string]image.Rectangle{"t": image.Rect(0, 0, 30, 100), "c": image.Rect(0, 50, 30, 100), "p": image.Rect(0, 100, 300, 120)})
	checkRects(t, "group", plain+`<table id=t style="border-spacing:0"><tbody id=g style="`+gone+`">`+row("a", "", "30px")+row("b", "", "30px")+`</tbody><tbody id=h>`+row("c", "", "30px")+`</tbody></table>`, 300,
		map[string]image.Rectangle{"t": image.Rect(0, 0, 30, 20), "g": image.Rect(0, 0, 30, 0), "h": image.Rect(0, 0, 30, 20)})
	checkRects(t, "hidden row", plain+`<table id=t style="border-spacing:0">`+row("a", "", "30px")+row("b", "visibility:hidden", "30px")+`</table>`, 300,
		map[string]image.Rectangle{"t": image.Rect(0, 0, 30, 40)})
	checkRects(t, "spanning cell", plain+`<table style="border-spacing:0"><tr><td id=s rowspan=3 style="padding:0"><div style="height:60px;width:10px"></div></td>`+cell+`30px"></div></td></tr>`+row("b", gone, "30px")+row("c", "", "30px")+`</table>`, 300,
		map[string]image.Rectangle{"s": image.Rect(0, 0, 10, 40)})
	// What sticks out of the spanning cell is clipped to it.
	for _, c := range drawn(t, `<table style="border-spacing:0"><tr><td rowspan=2 style="padding:0"><div style="height:60px;width:10px;background:red"></div></td></tr>`+row("b", gone, "30px")+`</table>`, 300) {
		if c.Clip == nil || c.Clip.Dy() >= 60 {
			t.Errorf("content of the spanning cell has clip %v", c.Clip)
		}
	}
}

// The line where a collapsed row was is still drawn at its full thickness.
func TestTableCollapsedRowBorders(t *testing.T) {
	const cell = `<td style="padding:0"><div style="height:20px;width:30px"></div></td></tr>`
	red := map[int]bool{}
	for _, c := range drawn(t, `<table style="border-collapse:collapse"><tr>`+cell+`<tr style="visibility:collapse;border:4px solid red">`+cell+`<tr>`+cell+`</table>`, 300) {
		if c.Box == nil {
			continue
		}
		b := c.Bounds
		if c.Box.BorderColour[0].R == 255 {
			for i := range c.Box.Border[0] {
				red[b.Min.Y+i] = true
			}
		}
		if c.Box.BorderColour[2].R == 255 {
			for i := range c.Box.Border[2] {
				red[b.Max.Y-1-i] = true
			}
		}
	}
	if len(red) != 4 {
		t.Errorf("red rows of pixels: %v, want 4 together", red)
	}
}

// Columns have a size of their own, and a collapsed one comes out of the table.
func TestColumnBoxes(t *testing.T) {
	const page = `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0><col id=a><col id=b%s><tr><td><div style="width:30px;height:10px"></div><td><div style="width:50px"></div><tr><td id=both colspan=2></table>`
	_, g := lay(t, fmt.Sprintf(page, ""), 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 30, 10), "b": image.Rect(30, 0, 80, 10), "t": image.Rect(0, 0, 80, 10)})
	_, g = lay(t, fmt.Sprintf(page, ` style="visibility:collapse"`), 400)
	expect(t, g, map[string]image.Rectangle{"t": image.Rect(0, 0, 30, 10), "both": image.Rect(0, 10, 30, 10)})
}

// Rows and columns paint their backgrounds in their cells, not in the gaps.
func TestTableBackgroundsStayInCells(t *testing.T) {
	r, _ := lay(t, `<style>body{margin:0}td{width:20px;height:10px;padding:0}</style><table style="border-spacing:5px"><col style="background:red"><tr style="background:lime"><td><td></table>`, 400)
	var got []string
	for _, cmd := range r.Paint(nil).Commands[1:] {
		got = append(got, fmt.Sprint(cmd.Bounds, cmd.Colour.R, cmd.Colour.G))
	}
	want := []string{"(5,5)-(25,15) 255 0", "(5,5)-(25,15) 0 255", "(30,5)-(50,15) 0 255"}
	if !slices.Equal(got, want) {
		t.Errorf("painted %q, want %q", got, want)
	}
}

// A CSS table is as wide as its cells together, not as its widest one
// (GOV.UK's popular links).
func TestTableWidthIsTheSumOfItsCells(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:bold 19px Helvetica"><div style="width:360px"><div id=table style="display:table;max-width:410px"><span id=icon style="display:table-cell;width:56px"></span><span id=cell style="display:table-cell"><a id=link>HMRC account: sign in or set up</a></span></div></div>`, 390)
	if n := len(g["link"].Rects); n != 1 {
		t.Errorf("link wrapped onto %d lines: %v", n, g["link"].Rects)
	}
	if got, want := g["table"].Bounds.Dx(), 56+g["link"].Bounds.Dx(); got != want {
		t.Errorf("table width %d, want %d", got, want)
	}
}

// A title across two columns takes its room from the one that is to have all
// it can, and the other stays as wide as its content.
func TestTableTitleOverPercentages(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table id=t cellspacing=0 cellpadding=0><tr><th colspan=2><div style="width:200px;height:10px"></div></th></tr><tr><td id=a style="width:1%"><div style="width:40px;height:10px"></div></td><td id=b style="width:100%"><div style="width:50px"></div></td></tr></table>`, 200)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 10, 40, 20), "b": image.Rect(40, 10, 200, 20)})
}

// A table shown as a block has the real table inside it. Both have a border,
// and the inner one is the outer half of its cells' lines.
func TestTableBordersInsideBlock(t *testing.T) {
	const page = `<body style="margin:0"><table id=t cellpadding=0 style="display:block;width:fit-content;border-collapse:collapse;border:1px solid red"><tr><td style="border:1px solid blue"><div id=x style="width:20px;height:10px"></div></td></tr></table>`
	_, g := lay(t, page, 390)
	expect(t, g, map[string]image.Rectangle{"x": image.Rect(2, 2, 22, 12), "t": image.Rect(0, 0, 24, 14)})
	var lines []image.Rectangle
	for _, c := range drawn(t, page, 390) {
		if c.Box != nil && c.Box.Border != [4]int{} {
			lines = append(lines, c.Bounds)
		}
	}
	if !slices.Contains(lines, image.Rect(1, 1, 23, 13)) {
		t.Errorf("borders are drawn at %v", lines)
	}
}

// Alignment set by CSS goes on into tables, and that of the HTML doesn't.
func TestTableTextAlignment(t *testing.T) {
	const table = `<table width=100% cellspacing=0 cellpadding=0><tr><td><span id=a style="display:inline-block;width:20px;height:10px"></span></td></tr></table>`
	for markup, x := range map[string]int{
		`<div style="text-align:center">` + table:                                     40,
		`<center>` + table:                                                            0,
		`<center><div style="text-align:center">` + table:                             40,
		`<table width=100% cellspacing=0 cellpadding=0><tr><td align=center>` + table: 0,
	} {
		if _, g := lay(t, `<body style="margin:0">`+markup, 100); g["a"].Bounds.Min.X != x {
			t.Errorf("%s: at %d, want %d", markup, g["a"].Bounds.Min.X, x)
		}
	}
}

// Alignment from the HTML moves blocks too, through any element between them.
func TestMarkupAlignsBlocks(t *testing.T) {
	const block = `<div id=a style="width:20px">a</div>`
	for markup, x := range map[string]int{
		`<div align=CENTER>` + block:                                                  40,
		`<div align=right>` + block:                                                   80,
		`<div align=left dir=rtl>` + block:                                            0,
		`<div align=right style="text-align:left">` + block:                           0,
		`<center>` + block:                                                            40,
		`<center><form>` + block:                                                      40,
		`<center><form><table id=a style="width:20px"><tr><td></table>`:               40,
		`<center><div id=a style="width:20px;margin-left:10px">a</div>`:               45,
		`<center><div id=a style="width:20px;margin-left:auto">a</div>`:               80,
		`<center><div id=a style="width:120px">a</div>`:                               0,
		`<center><div style="text-align:center">` + block:                             0,
		`<div style="text-align:center">` + block:                                     0,
		`<div style="text-align:-webkit-right">` + block:                              80,
		`<table width=100% cellspacing=0 cellpadding=0><tr><td align=center>` + block: 40,
	} {
		if _, g := lay(t, `<body style="margin:0">`+markup, 100); g["a"].Bounds.Min.X != x {
			t.Errorf("%s: at %d, want %d", markup, g["a"].Bounds.Min.X, x)
		}
	}
}

// Lines in relief all face the same way, with half in the box on each side. One of
// a pixel is plain.
func TestTableCollapsedReliefBorders(t *testing.T) {
	for border, want := range map[string]string{
		"4px inset red": "outset inset", "4px ridge red": "outset inset",
		"4px outset red": "inset outset", "4px groove red": "inset outset",
		"4px solid red": "solid solid", "1px inset red": "solid none",
	} {
		styles := [2]string{"none", "none"} // of the table and its cell
		for _, c := range drawn(t, `<table style="border-collapse:collapse"><tr><td style="border:`+border+`">a</table>`, 300) {
			if c.Box != nil && c.Box.Border[0] > 0 {
				at := 0
				if c.Node.Data == "td" {
					at = 1
				}
				styles[at] = c.Box.BorderStyle[0]
			}
		}
		if got := styles[0] + " " + styles[1]; got != want {
			t.Errorf("%s: painted %s, want %s", border, got, want)
		}
	}
}

// A table clips its rows to its own box, below a caption, and a table that is
// asked to scroll clips nothing.
func TestTableClipsToItsGrid(t *testing.T) {
	page := func(overflow, caption string) string {
		return `<style>table { overflow: ` + overflow + `; border-spacing: 0 } caption { margin-bottom: 10px } td { padding: 0 }
			div { width: 20px; height: 25px; border-top: solid red 10px; margin-top: -15px; background: black }</style>
			<body style="margin:0"><table>` + caption + `<tr><td><div id=d></div></table>`
	}
	clip := func(markup string) *image.Rectangle {
		r, _ := lay(t, markup, 800)
		for _, c := range r.Paint(nil).Commands {
			if c.Node == nil {
				continue
			}
			if id, _ := state.Attr(c.Node, "id"); id == "d" {
				return c.Clip
			}
		}
		t.Fatal("nothing drawn")
		return nil
	}
	if got := clip(page("hidden", "<caption></caption>")); got == nil || got.Min.Y != 10 {
		t.Errorf("under a caption the box is clipped to %v, want from 10 down", got)
	}
	if got := clip(page("auto", "")); got != nil && got.Min.Y > -15 {
		t.Errorf("in a table that is asked to scroll the box is clipped to %v, want all of it", got)
	}
}

// Where the line around a collapsed table is not the same all the way along
// a side, each cell at the edge draws the whole width of its own stretch.
func TestUnevenTableEdgeIsDrawnByCells(t *testing.T) {
	r, _ := lay(t, `<body style="margin:0"><table style="border-collapse:collapse"><tr><td id=a style="border-top:4px solid green;width:50px;height:20px"></td><td id=b style="width:50px"></td></tr></table>`, 800)
	for _, c := range r.Paint(nil).Commands {
		if c.Box == nil || c.Box.BorderColour[0] != (color.RGBA{0, 128, 0, 255}) {
			continue
		}
		if c.Bounds.Max.X > 52 || c.Bounds.Min.Y != 0 || c.Box.Border[0] != 4 {
			t.Errorf("green is drawn in %v, want it above the first cell only, from the top of the table", c.Bounds)
		}
		return
	}
	t.Error("no green border")
}

// The height attribute of a table is its height.
func TestTableHeightAttribute(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:10px/10px serif"><table id=t height=40><tr><td>x</td></tr></table>`, 800)
	if h := g["t"].Bounds.Dy(); h != 40 {
		t.Errorf("the table is %dpx tall, want 40", h)
	}
}

func TestVerticalTableFillsAvailableRows(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><table cellspacing=0 cellpadding=0 style="writing-mode:vertical-rl;width:120px;height:80px"><tr><td id=a>A</td></tr><tr><td id=b>B</td></tr></table>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(60, 0, 120, 80), "b": image.Rect(0, 0, 60, 80),
	})
}

// A table element laid out as a block keeps the spacing and padding of its
// cells, which go in a table of their own inside it.
func TestTableElementAsBlock(t *testing.T) {
	const cell = `<div style="width:20px;height:10px"></div>`
	_, g := lay(t, `<body style="margin:0"><table style="display:block"><tr><td id=a>`+cell+`</td><td id=b>`+cell+`</td></tr></table>`+
		`<table style="display:block" cellspacing=7 cellpadding=5><tr><td id=c>`+cell+`</td></tr></table>`+
		`<table style="border-collapse:collapse"><tr><td><table><tr><td id=d>`+cell+`</td></tr></table></td></tr></table>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(2, 2, 24, 14), "b": image.Rect(26, 2, 48, 14),
		"c": image.Rect(7, 23, 37, 43), "d": image.Rect(3, 53, 25, 65),
	})
}

// Rows with a percentage share what the table has to spare, and don't make it
// taller than it is.
func TestTablePercentageRows(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}table{border-spacing:0;width:100px;height:100px}td{padding:0}</style>
 <table id=a><tr><td id=b style="height:20px"><tr><td id=c style="height:100%"></table>
 <table id=d><tr style="height:50px"><td style="height:100%"><tr style="height:50px"><td id=e style="height:100%"></table>`, 400)
	for id, want := range map[string]int{"a": 100, "b": 20, "c": 80, "d": 100, "e": 50} {
		if got := g[id].Bounds.Dy(); got != want {
			t.Errorf("%s is %d tall, want %d", id, got, want)
		}
	}
}

func TestTableFixedAndFreeRowsAcrossGroups(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}table{border-spacing:0;height:100px;width:50px}td{padding:0}tbody{background:green}</style>
	<table><tbody><tr id=fixed style="height:40px"><td></td></tr></tbody>
	<tbody><tr id=first><td></td></tr></tbody>
	<tbody><tr id=second><td></td></tr></tbody></table>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"fixed":  image.Rect(0, 0, 50, 40),
		"first":  image.Rect(0, 40, 50, 70),
		"second": image.Rect(0, 70, 50, 100),
	})
}

// An omitted doctype affects text in table cells, including a block in a
// cell. Explicit standards mode retains the block's minimum line height.
func TestCellInlineLineHeight(t *testing.T) {
	const markup = `<style>td,div{padding:0;font:16px/24px serif}span{font:10px/12px serif}</style>
	<table><tr><td id="cell"><span>label</span></td><td><div id="header"><span>author</span></div></td></tr></table>
	<div id="outside"><span>label</span></div>`
	for prefix, want := range map[string]int{"": 12, "<!doctype html>": 24} {
		_, g := lay(t, prefix+markup, 400)
		if g["cell"].Bounds.Dy() != want || g["header"].Bounds.Dy() != want || g["outside"].Bounds.Dy() != 24 {
			t.Errorf("doctype %q: cell %v header %v outside %v", prefix, g["cell"].Bounds, g["header"].Bounds, g["outside"].Bounds)
		}
	}
}
