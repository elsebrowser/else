package box_test

import (
	"fmt"
	"image"
	"strings"
	"testing"
)

const plain = `<!doctype html><style>body{margin:0;font:16px/20px Helvetica}ul,ol{margin:0;padding:0;list-style:none}</style>`

// A row sized by its own content keeps that size when an item that spans it
// needs more, if another row in the span has no size yet.
func TestSpanFillsUnsizedRow(t *testing.T) {
	checkRects(t, "spanning rows", plain+`<div style="display:grid;grid-template-columns:50px 50px;grid-template-rows:auto auto auto">
<div id=title style="grid-area:1/1/3/2"></div>
<div id=small style="grid-area:1/2/2/3;height:8px"></div>
<div id=main style="grid-area:2/2/4/3;height:300px"></div>
<div id=foot style="grid-area:3/1/4/2;height:10px"></div></div>`, 300, map[string]image.Rectangle{
		"title": image.Rect(0, 0, 50, 298), "main": image.Rect(50, 8, 100, 308), "foot": image.Rect(0, 298, 50, 308)})
}

// An item that spans a flexible column leaves the others at their own size.
func TestSpanOfFlexibleColumn(t *testing.T) {
	checkRects(t, "flexible span", plain+`<div style="display:grid;width:300px;grid-template-columns:1fr max-content">
<div id=a style="height:10px"></div><div id=b style="width:60px;height:10px"></div>
<div style="grid-column:1/3"><div style="width:280px;height:10px"></div></div></div>`, 300, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 240, 10), "b": image.Rect(240, 0, 300, 10)})
}

func TestColumns(t *testing.T) {
	list := func(n int, css string) string {
		var out strings.Builder
		for i := range n {
			fmt.Fprintf(&out, `<li id=i%d style="%s">x</li>`, i, css)
		}
		return out.String()
	}
	for _, tc := range []struct {
		name, markup string
		want         map[string]image.Rectangle
	}{
		{"count", `<ul id=u style="column-count:2;column-gap:20px">` + list(5, "") + `</ul>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 60), "i2": image.Rect(0, 40, 100, 60), "i3": image.Rect(120, 0, 220, 20)}},
		{"shorthand", `<ul id=u style="columns:3;column-gap:20px">` + list(3, "") + `</ul>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 20), "i2": image.Rect(160, 0, 220, 20)}},
		{"width", `<ul id=u style="column-width:90px;column-gap:20px">` + list(4, "") + `</ul>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 40), "i2": image.Rect(120, 0, 220, 20)}},
		{"margins", `<ul id=u style="column-count:2;column-gap:20px">` + list(4, "margin-bottom:10px") + `</ul>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 60), "i1": image.Rect(0, 30, 100, 50), "i2": image.Rect(120, 0, 220, 20)}},
		{"nested list", `<div id=u style="column-count:2;column-gap:20px"><ul id=in style="padding-top:5px">` + list(4, "") + `</ul></div>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 45), "in": image.Rect(0, 0, 220, 45), "i1": image.Rect(0, 25, 100, 45), "i2": image.Rect(120, 0, 220, 20)}},
		{"unbroken", `<div id=u style="column-count:2;column-gap:20px"><div id=a style="break-inside:avoid">` + strings.Repeat("x<br>", 6) + `</div><div id=b>x</div></div>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 120), "a": image.Rect(0, 0, 100, 120), "b": image.Rect(120, 0, 220, 20)}},
		{"lines", `<div id=u style="column-count:2;column-gap:20px">` + strings.Repeat("x<br>", 5) + `x</div>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 60)}},
		{"height", `<div id=u style="height:30px;column-count:2;column-gap:20px">` + list(4, "") + `</div>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 30), "i1": image.Rect(120, 0, 220, 20), "i2": image.Rect(240, 0, 340, 20)}},
		{"positioned box", `<div id=u style="column-count:2;column-gap:20px"><div>x</div><div style="padding-left:5px">x<span id=abs style="position:absolute;width:4px;height:4px"></span></div></div>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 220, 20), "abs": image.Rect(133, 0, 137, 4)}},
		{"shrink to fit", `<div id=u style="float:left;column-count:2;column-gap:20px"><div style="width:50px;height:20px"></div><div style="width:50px;height:20px"></div></div>`, map[string]image.Rectangle{
			"u": image.Rect(0, 0, 120, 20)}},
	} {
		checkRects(t, tc.name, plain+`<div style="width:220px">`+tc.markup+`</div>`, 400, tc.want)
	}
	// Laying the same content out twice must not move it twice.
	checkRects(t, "columns in a stretched item", plain+`<div style="display:flex;width:220px;height:80px"><div style="flex:1"><ul style="column-count:2;column-gap:20px">`+list(4, "")+`</ul></div></div>`, 400,
		map[string]image.Rectangle{"i1": image.Rect(0, 20, 100, 40), "i2": image.Rect(120, 0, 220, 20)})
}

func TestLineClamp(t *testing.T) {
	const five = `x<br>x<br>x<br>x<br>x`
	for _, tc := range []struct {
		css  string
		tall int
	}{
		{"display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2", 40},
		{"display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:9", 100},
		{"display:block;-webkit-box-orient:vertical;-webkit-line-clamp:2", 100},
		{"display:-webkit-box;-webkit-line-clamp:2", 100},
		{"display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;padding:3px", 46},
	} {
		wide := image.Rect(0, 0, 100, tc.tall)
		checkRects(t, tc.css, plain+`<div style="width:100px"><span id=a style="overflow:hidden;`+tc.css+`">`+five+`</span></div>`, 300, map[string]image.Rectangle{"a": wide})
		if !strings.Contains(tc.css, "padding") {
			checkRects(t, "paragraphs, "+tc.css, plain+`<div style="width:100px"><div id=a style="overflow:hidden;`+tc.css+`"><div>x</div><div>x<br>x<br>x<br>x</div></div></div>`, 300, map[string]image.Rectangle{"a": wide})
		}
	}
}

func TestBoxRatio(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		want         image.Rectangle
	}{
		{"height from width", `<div id=a style="aspect-ratio:2"></div>`, image.Rect(0, 0, 200, 100)},
		{"picture that fills it", `<div style="aspect-ratio:2"><img id=a style="display:block;width:100%;height:100%"></div>`, image.Rect(0, 0, 200, 100)},
		{"width from height", `<div id=a style="aspect-ratio:2;height:40px"></div>`, image.Rect(0, 0, 80, 40)},
		{"grows with its content", `<div id=a style="aspect-ratio:2;width:50px"><div style="height:60px"></div></div>`, image.Rect(0, 0, 50, 60)},
		{"clips its content", `<div id=a style="aspect-ratio:2;width:50px;overflow:hidden"><div style="height:60px"></div></div>`, image.Rect(0, 0, 50, 25)},
		{"border box", `<div id=a style="aspect-ratio:2;box-sizing:border-box;padding:10px"></div>`, image.Rect(0, 0, 200, 100)},
		{"content box", `<div id=a style="aspect-ratio:2;padding:0 10px"></div>`, image.Rect(0, 0, 200, 90)},
		{"grid item", `<div style="display:grid;grid-template-columns:100px 100px"><div id=a style="aspect-ratio:2"></div><div style="height:80px"></div></div>`, image.Rect(0, 0, 100, 50)},
		{"float", `<div id=a style="float:left;height:40px;aspect-ratio:2"></div>`, image.Rect(0, 0, 80, 40)},
	} {
		checkRects(t, tc.name, plain+`<div style="width:200px">`+tc.markup+`</div>`, 300, map[string]image.Rectangle{"a": tc.want})
	}
}

func TestSmallHeightFaults(t *testing.T) {
	checkRects(t, "picture in a flex row", plain+`<div style="display:flex;width:300px"><div style="flex:1 1 1000px"></div><img id=a width=512 height=256 style="max-width:100%;max-height:100px;width:max-content"></div>`, 400,
		map[string]image.Rectangle{"a": image.Rect(100, 0, 300, 100)})
	checkRects(t, "inline-start float", plain+`<div style="width:300px"><div id=a style="float:inline-start;width:50px;height:20px"></div><div id=b style="float:inline-end;width:50px;height:20px"></div><div id=c style="clear:inline-start;height:5px"></div></div>`, 400,
		map[string]image.Rectangle{"a": image.Rect(0, 0, 50, 20), "b": image.Rect(250, 0, 300, 20), "c": image.Rect(0, 20, 300, 25)})
	checkRects(t, "caption margins", plain+`<div style="width:300px"><figure style="margin:0"><div style="height:10px"></div><figcaption id=a>x</figcaption></figure></div>`, 400,
		map[string]image.Rectangle{"a": image.Rect(0, 10, 300, 30)})
	checkRects(t, "text in a flex row", plain+`<div id=a style="display:flex;width:60px">word word word</div>`, 400,
		map[string]image.Rectangle{"a": image.Rect(0, 0, 60, 60)})
}

func TestEmptyBlockMargins(t *testing.T) {
	const after = `<div id=b style="height:10px"></div>`
	for _, tc := range []struct {
		name, markup string
		top          int
	}{
		{"alone in a new context", `<div style="display:flow-root"><div style="margin:24px 0"></div></div>` + after, 24},
		{"between blocks", `<div style="height:5px;margin-bottom:10px"></div><div style="margin:20px 0"> </div><div style="margin-top:15px"></div>` + after, 25},
		{"first in a block", `<div style="height:5px"></div><div><div style="margin:8px 0 20px"></div>` + after + `</div>`, 25},
		{"nested", `<div style="height:5px"></div><div style="margin:4px 0"><div style="margin:8px 0 12px"></div></div>` + after, 17},
		{"padding keeps margins apart", `<div style="height:5px"></div><div style="margin:4px 0;padding-top:1px"></div>` + after, 14},
		{"tiny padding on a parent", `<div style="height:5px"></div><div id=p style="padding-top:.05px"><div id=b style="margin-top:20px;height:10px"></div></div>`, 25},
	} {
		want := map[string]image.Rectangle{"b": image.Rect(0, tc.top, 100, tc.top+10)}
		if strings.HasPrefix(tc.name, "tiny") {
			want["p"] = image.Rect(0, 5, 100, 35)
		}
		checkRects(t, tc.name, plain+`<div style="display:flow-root;width:100px">`+tc.markup+`</div>`, 300, want)
	}
}

// Margins stay apart where a box goes under a float, and meet through boxes with
// nothing in them. A limit on a height keeps in the margin at its bottom.
func TestMarginsThatMeet(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=box style="width:100px"><div><div style="float:left;width:100px;height:50px"></div></div><div id=under style="margin-top:400px;clear:left;height:50px"></div></div><div id=limited style="min-height:50px"><div style="height:49px;margin-bottom:10px"></div></div><div style="height:0;margin:20px 0 30px"></div><div id=last style="margin-top:10px;height:5px"></div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"box": image.Rect(0, 0, 100, 100), "under": image.Rect(0, 50, 100, 100),
		"limited": image.Rect(0, 100, 400, 150), "last": image.Rect(0, 180, 400, 185),
	})
}

// A float in a link comes before a box that clears it, as any other does.
func TestClearsAFloatInALink(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div><a href=x><img style="float:left;width:50px;height:40px"></a><div><div style="clear:both"></div><div id=menu style="overflow:hidden;height:10px"></div></div></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"menu": image.Rect(0, 40, 400, 50)})
}

// Percentage heights in a cell are of the cell, once a height is given.
func TestPercentageHeightInCell(t *testing.T) {
	const page = `<body style="margin:0"><div style="display:table"><div style="display:table-cell;width:50px;%s"><div id=a style="height:50%%"><div style="height:10px"></div></div></div></div>`
	for style, want := range map[string]int{"height:100px": 50, "": 10} {
		_, g := lay(t, fmt.Sprintf(page, style), 400)
		expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 50, want)})
	}
}
