package box_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/lib/resource"
)

// Items go to the lines they name. Several can share a column, and an item
// placed in later rows does not push the ones before it.
func TestGridNamedLines(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=grid style="display:grid;width:400px;column-gap:10px;grid-template-rows:[head-start] auto [head-end content-start] auto [content-end];grid-template-columns:[edge-start] 0px [content-start title-start] repeat(3,minmax(0,1fr)) [hide-start] minmax(0,1fr) [content-end title-end hide-end] 0px [edge-end]"><div id=back style="grid-column:edge;grid-row:1/-1"></div><div id=body style="grid-column:content;grid-row:content;height:100px"></div><div id=title style="grid-column:title;grid-row:head;height:20px"></div><div id=hide style="grid-column:hide;grid-row:head;height:10px"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"grid": image.Rect(0, 0, 400, 120), "back": image.Rect(0, 0, 400, 120),
		"title": image.Rect(10, 0, 390, 20), "body": image.Rect(10, 20, 390, 120),
		"hide": image.Rect(303, 0, 390, 10),
	})
}

// Source order does not matter to items placed in named areas. An area's
// name can also be used as a pair of lines.
func TestGridAreas(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=grid style="display:grid;width:600px;column-gap:20px;grid-template-columns:100px minmax(0,1fr);grid-template-areas:'top top' 'side main' 'foot foot'"><div id=main style="grid-area:main;height:200px"></div><div id=foot style="grid-area:foot;height:30px"></div><div id=side style="grid-area:side"></div><div id=top style="grid-area:top;height:40px"></div></div>`, 800)
	expect(t, g, map[string]image.Rectangle{
		"top": image.Rect(0, 0, 600, 40), "side": image.Rect(0, 40, 100, 240),
		"main": image.Rect(120, 40, 600, 240), "foot": image.Rect(0, 240, 600, 270),
	})
	_, g = lay(t, `<body style="margin:0"><div style="display:grid;width:300px;grid-template-columns:100px 200px;grid-template-areas:'a b'"><div id=x style="grid-column:b;height:10px"></div></div>`, 800)
	if got, want := g["x"].Bounds, image.Rect(100, 0, 300, 10); got != want {
		t.Errorf("column named by an area: got %v, want %v", got, want)
	}
}

// Items with no position fill the gaps left by the others. Sparse packing
// never goes back, and dense packing does.
func TestGridAutoPlacement(t *testing.T) {
	items := `<div id=a style="grid-column:span 2;height:10px"></div><div id=b style="grid-column:span 2;height:10px"></div><div id=c style="height:10px"></div><div id=d style="grid-row:1;grid-column:2;height:10px"></div></div>`
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:300px;grid-template-columns:repeat(3,100px)">`+items, 800)
	expect(t, g, map[string]image.Rectangle{
		"d": image.Rect(100, 0, 200, 10), "a": image.Rect(0, 10, 200, 20),
		"b": image.Rect(0, 20, 200, 30), "c": image.Rect(200, 20, 300, 30),
	})
	_, g = lay(t, `<body style="margin:0"><div style="display:grid;width:300px;grid-auto-flow:dense;grid-template-columns:repeat(3,100px)">`+items, 800)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 10, 200, 20), "b": image.Rect(0, 20, 200, 30), "c": image.Rect(0, 0, 100, 10),
	})
	_, g = lay(t, `<body style="margin:0"><div style="display:grid;width:300px;grid-auto-flow:column;grid-auto-columns:50px;grid-template-rows:20px 30px"><div id=p></div><div id=q></div><div id=r></div></div>`, 800)
	expect(t, g, map[string]image.Rectangle{
		"p": image.Rect(0, 0, 50, 20), "q": image.Rect(0, 20, 50, 50), "r": image.Rect(50, 0, 100, 20),
	})
}

// Whole columns are repeated to fill the width. With auto-fit the unused
// ones are dropped, so the rest can grow.
func TestGridRepeatsToFit(t *testing.T) {
	for mode, want := range map[string]image.Rectangle{"auto-fill": image.Rect(110, 0, 210, 10), "auto-fit": image.Rect(220, 0, 430, 10)} {
		_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:430px;gap:10px;grid-template-columns:repeat(`+mode+`,minmax(100px,1fr))"><div style="height:10px"></div><div id=b></div></div>`, 800)
		if got := g["b"].Bounds; got != want {
			t.Errorf("%s: got %v, want %v", mode, got, want)
		}
	}
}

// Content-sized columns take their preferred width before a fraction gets
// the rest, and a spanning item adds only what its columns lack.
func TestGridContentColumns(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:400px;gap:10px;grid-template-columns:auto 1fr"><div id=a><div style="width:80px;height:10px"></div></div><div id=b></div></div><div style="display:grid;width:400px;justify-content:center;grid-template-columns:auto auto"><div id=c style="width:50px;height:10px"></div><div id=d style="width:50px"></div><div id=e style="grid-column:1/3;width:140px;height:10px"></div></div>`, 800)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 80, 10), "b": image.Rect(90, 0, 400, 10),
		"c": image.Rect(130, 10, 180, 20), "e": image.Rect(130, 20, 270, 30),
	})
}

// A definite or minimum height is shared by the fractional rows, or by the
// automatic rows when there are none, and items stretch to fill their rows.
func TestGridRowsShareAHeight(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:100px;height:200px;grid-template-rows:auto 1fr auto"><div id=a style="height:20px"></div><div id=b><div id=in style="height:100%"></div></div><div id=c style="height:30px"></div></div><div id=min style="display:grid;width:100px;min-height:100px"><div id=d></div><div id=e style="align-self:center;height:10px"></div></div>`, 800)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 100, 20), "b": image.Rect(0, 20, 100, 170), "in": image.Rect(0, 20, 100, 170), "c": image.Rect(0, 170, 100, 200),
		"min": image.Rect(0, 200, 100, 300), "d": image.Rect(0, 200, 100, 245), "e": image.Rect(0, 268, 100, 278),
	})
}

// An aligned item shrinks to its content inside its area, and a width given
// as a percentage is of the area and not of the whole grid.
func TestGridItemsInTheirAreas(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:400px;grid-template-columns:200px 200px"><div id=a style="justify-self:end"><div style="width:60px;height:10px"></div></div><div id=b style="width:50%"></div><div id=c style="grid-column:2;width:40px;margin:0 auto;height:10px"></div></div>`, 800)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(140, 0, 200, 10), "b": image.Rect(200, 0, 300, 10), "c": image.Rect(280, 10, 320, 20),
	})
}

// A track is as wide as its item with the item's margins, so that they don't
// come out of the text (GitHub's branch button).
func TestGridItemKeepsItsMargin(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:14px Helvetica"><div id=grid style="display:grid;width:200px;justify-content:center;grid-template-columns:minmax(0,auto)"><div id=label style="margin-right:8px;white-space:nowrap"><span id=text>master</span></div></div>`, 390)
	if g["label"].Bounds.Dx() < g["text"].Bounds.Dx() {
		t.Errorf("label %v is narrower than its text %v", g["label"].Bounds, g["text"].Bounds)
	}
}

// A column sized by min-content holds the longest word of an item, even one
// that could be narrower. An automatic minimum gives way to the item's own.
func TestGridMinContentKeepsWords(t *testing.T) {
	for _, c := range []struct {
		columns, item string
		want          int // the first column
	}{
		{"min-content 100px", "", 30},
		{"min-content 100px", "min-width:0", 30},
		{"min-content 100px", "min-width:10px", 30},
		{"min-content 100px", "min-width:40px", 40},
		{"min-content 100px", "overflow:hidden", 30},
		{"min-content 100px", "min-width:0;width:12px", 12},
		{"minmax(min-content,1fr) 280px", "min-width:0", 30},
		{"minmax(0,min-content) 100px", "min-width:0", 30},
		{"minmax(auto,min-content) 100px", "min-width:0", 30},
		{"minmax(auto,1fr) 300px", "min-width:0", 0},
		{"minmax(0,1fr) 300px", "", 0},
		// Of the two it covers, only the one sized by its words grows.
		{"min-content minmax(auto,0) 100px", "min-width:0;grid-column:span 2", 30},
	} {
		_, g := lay(t, `<style>*{margin:0;padding:0;font:10px/1 monospace}</style><div style="display:grid;width:300px;grid-template-columns:`+c.columns+`"><p style="grid-row:1;`+c.item+`">XXXXX XXX</p><p id=column style="grid-area:2/1;min-width:0;height:5px"></p></div>`, 600)
		if got := g["column"].Bounds.Dx(); got != c.want {
			t.Errorf("%s with %q: %d wide, want %d", c.columns, c.item, got, c.want)
		}
	}
}

// Pages that lay out bricks give each item a span of many short rows.
func TestGridLongSpans(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:200px;grid-template-columns:100px 100px;grid-auto-rows:1px"><div id=a style="grid-row:span 300"></div><div id=b style="grid-row:span 120"></div><div id=c style="grid-row:span 90"></div></div>`, 800)
	for id, want := range map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 300), "b": image.Rect(100, 0, 200, 120), "c": image.Rect(100, 120, 200, 210)} {
		if got := g[id].Bounds; got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
}

// Sizes in a grid that depend on more than the tracks an item is in.
func TestGridItemSizes(t *testing.T) {
	for name, c := range map[string]struct {
		page string
		want image.Rectangle
	}{
		"a limit as a share of the row": {`<div style="display:grid;height:10px;width:10px;place-items:start"><div id=x style="min-height:100%;max-height:100%;width:5px"><div style="height:30px"></div></div></div>`, image.Rect(0, 0, 5, 10)},
		"padding across fractions":      {`<div style="display:grid;width:100px;grid-template-columns:1fr 1fr;grid-template-rows:20px"><div id=x style="grid-area:1/1"></div><div style="grid-area:1/1/2/3;padding-left:200px"></div></div>`, image.Rect(0, 0, 100, 20)},
		"taller than its ratio":         {`<div style="display:grid;width:50px;aspect-ratio:2;align-content:center"><div id=x style="height:100px"></div></div>`, image.Rect(0, 0, 50, 100)},
		"one line named twice":          {`<div style="display:grid;position:relative;grid:50px 20px/50px 20px"><div id=x style="position:absolute;inset:0;grid-area:1/1/1/1"></div></div>`, image.Rect(0, 0, 50, 50)},
		"a caption in the row":          {`<div style="display:grid;width:80px;height:90px"><table id=x style="border-spacing:0"><caption style="height:20px"></caption><tr><td></table></div>`, image.Rect(0, 0, 80, 90)},
		"text beside a positioned box":  {`<div style="display:grid;line-height:20px">a<b style="position:absolute"></b>b<i id=x style="height:5px"></i></div>`, image.Rect(0, 40, 300, 45)},
	} {
		_, g := lay(t, `<body style="margin:0">`+c.page, 300)
		if got := g["x"].Bounds; got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestGridMinContentPercentageHeight(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;grid-template-rows:min-content auto"><canvas width=100 height=100 style="height:100%"></canvas><div id=next style="height:10px"></div></div>`, 300)
	expect(t, g, map[string]image.Rectangle{"next": image.Rect(0, 100, 300, 110)})
}

func TestGridVerticalPositionedAreas(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 main{position:relative;display:grid;writing-mode:vertical-rl;direction:rtl;grid:80px 40px / 60px 100px}
 div{grid-area:1/1/2/2;width:20px;height:10px}
 #placed{position:absolute;align-self:end;justify-self:end}
 #center{margin:auto}
 </style><main id=grid><div id=placed></div><div id=center></div></main>`, 500)
	expect(t, g, map[string]image.Rectangle{"grid": image.Rect(0, 0, 120, 160), "placed": image.Rect(40, 100, 60, 110), "center": image.Rect(70, 125, 90, 135)})
}

func TestGridVerticalAutoRows(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 main{display:grid;writing-mode:vertical-lr;grid-template-columns:100px;height:500px}
 div{width:20px;height:40px;margin-left:50%}
 aside{width:10px;height:30px}
 </style><main id=grid><div id=item></div><aside id=next></aside></main>`, 500)
	expect(t, g, map[string]image.Rectangle{"grid": image.Rect(0, 0, 80, 500), "item": image.Rect(50, 0, 70, 40), "next": image.Rect(70, 0, 80, 30)})
}

func TestGridOrthogonalJustifyBaseline(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 main{display:grid;grid:50px 50px / 100px;justify-items:baseline}
 div{writing-mode:vertical-rl;width:20px}
 #large{width:50px;margin-inline:0;margin-right:10px}
 </style><main><div id=small></div><div id=large></div></main>`, 400)
	expect(t, g, map[string]image.Rectangle{"small": image.Rect(40, 0, 60, 50), "large": image.Rect(40, 50, 90, 100)})
}

func TestGridVerticalTextRowSpan(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 main{display:inline-grid;grid:40px 40px / auto;height:150px;align-content:space-between}
 div{writing-mode:vertical-lr;line-height:0;grid-row:span 2}
 span{display:inline-block;width:30px;height:60px}
 </style><main id=grid><div id=item><span></span> <span></span></div></main>`, 400)
	expect(t, g, map[string]image.Rectangle{"grid": image.Rect(0, 0, 30, 150), "item": image.Rect(0, 0, 30, 150)})
}

func TestGridPercentageBaselineCycle(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 main{display:inline-grid;grid:50px 50px / auto;justify-items:baseline}
 div{writing-mode:vertical-rl;width:50px}
 #wide{width:200%}
 </style><main><div id=first></div><div id=wide></div></main>`, 300)
	expect(t, g, map[string]image.Rectangle{"first": image.Rect(0, 0, 50, 50), "wide": image.Rect(0, 50, 100, 100)})
}

func TestGridLargeFixedTracks(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid;width:500px;grid-template-columns:repeat(4,100000px) repeat(auto-fill,1px 1px 1px);column-gap:17895600px"><div id=item style="height:20px"></div><div id=end style="grid-column: -2;height:20px"></div></div>`, 640)
	width := min(100000, resource.MaxGridBreadth)
	end := 4*width + 6*resource.MaxGridBreadth + 2
	expect(t, g, map[string]image.Rectangle{"item": image.Rect(0, 0, width, 20), "end": image.Rect(end, 0, end+1, 20)})
}
