package box_test

import (
	"image"
	"testing"
)

// checkRects compares the border boxes of elements by id.
func checkRects(t *testing.T, name, markup string, width int, want map[string]image.Rectangle) {
	t.Helper()
	_, g := lay(t, `<body style="margin:0;font:16px/20px Helvetica">`+markup, width)
	for id, r := range want {
		if got := g[id].Bounds; got != r {
			t.Errorf("%s, %s: %v, want %v", name, id, got, r)
		}
	}
}

// The Guardian puts a story's picture first in the page and reverses it.
func TestFlexOrder(t *testing.T) {
	items := `<div id=a style="width:30px;height:10px"></div><div id=b style="width:40px;height:20px"></div></div>`
	for css, want := range map[string]map[string]image.Rectangle{
		`flex-direction:column-reverse`:                                  {"a": image.Rect(0, 20, 30, 30), "b": image.Rect(0, 0, 40, 20)},
		`flex-direction:column-reverse;height:100px`:                     {"a": image.Rect(0, 90, 30, 100), "b": image.Rect(0, 70, 40, 90)},
		`flex-direction:column-reverse;height:100px;justify-content:end`: {"a": image.Rect(0, 90, 30, 100), "b": image.Rect(0, 70, 40, 90)},
		`flex-direction:row-reverse`:                                     {"a": image.Rect(170, 0, 200, 10), "b": image.Rect(130, 0, 170, 20)},
		`flex-direction:row-reverse;justify-content:flex-end`:            {"a": image.Rect(40, 0, 70, 10), "b": image.Rect(0, 0, 40, 20)},
		`flex-direction:row-reverse;justify-content:space-between`:       {"a": image.Rect(170, 0, 200, 10), "b": image.Rect(0, 0, 40, 20)},
	} {
		checkRects(t, css, `<div style="display:flex;width:200px;`+css+`">`+items, 600, want)
	}
	for _, display := range []string{"flex", "grid;grid-template-columns:auto auto;justify-content:start"} {
		checkRects(t, "order in "+display, `<div style="display:`+display+`"><div id=a style="order:1;width:30px;height:10px"></div><div id=b style="width:40px;height:10px"></div><div id=c style="order:-1;width:50px;height:10px"></div></div>`, 600,
			map[string]image.Rectangle{"c": image.Rect(0, 0, 50, 10), "b": image.Rect(50, 0, 90, 10)})
	}
}

// Cloudflare sets white-space: pre-line on its text, which still wraps.
func TestPreservedLinesWrap(t *testing.T) {
	for space, want := range map[string]int{"pre-line": 60, "pre-wrap": 60, "pre": 40} {
		_, g := lay(t, `<body style="margin:0;font:16px/20px Helvetica"><div style="display:flex;flex-direction:column;align-items:flex-start;width:100px"><p id=a style="margin:0;white-space:`+space+`">Several words here`+"\n"+`then more</p></div>`, 600)
		got := g["a"].Bounds
		if got.Dy() != want || (got.Dx() <= 100) != (space != "pre") {
			t.Errorf("%s: %v, want %dpx tall", space, got, want)
		}
	}
	_, g := lay(t, `<body style="margin:0;font:16px/20px Helvetica"><span id=a style="white-space:pre-line">one   `+"\n"+`   two</span><br><span id=b>one</span>`, 600)
	if a, b := g["a"].Rects[0], g["b"].Bounds; a.Dx() != b.Dx() {
		t.Errorf("spaces around a kept line break take room: %v and %v", a, b)
	}
}

// NASA's button labels are calc(100% - 1.2rem) wide, which can't be known
// while the button is sized to its label.
func TestCalculatedPercentageWidth(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/20px Helvetica"><div><a id=a style="display:inline-flex"><span id=s style="width:calc(100% - 20px)">Read all of it</span><i style="flex:none;width:20px"></i></a></div>`, 600)
	if got := g["a"].Bounds; got.Dy() != 20 || got.Dx() < 90 {
		t.Errorf("button is %v, want its label on one line", got)
	}
}

// Percentages of an uneven width add up to the whole of it.
func TestPercentageItemsFillOneLine(t *testing.T) {
	item := func(id, css string) string { return `<div id=` + id + ` style="` + css + `;height:10px"></div>` }
	checkRects(t, "sixths", `<div style="display:flex;flex-wrap:wrap;width:358px">`+item("a", "width:16.66667%")+item("b", "width:66.66667%")+item("c", "width:16.66667%")+`</div>`, 600,
		map[string]image.Rectangle{"c": image.Rect(298, 0, 358, 10)})
	third := "flex:0 0 33.33333%;max-width:33.33333%"
	checkRects(t, "thirds", `<div style="display:flex;flex-wrap:wrap;width:401px">`+item("a", third)+item("b", third)+item("c", third)+`</div>`, 600,
		map[string]image.Rectangle{"c": image.Rect(267, 0, 401, 10)})
}

func TestSpecialWidths(t *testing.T) {
	// The BBC's grids are at least as wide as their content asks for.
	_, g := lay(t, `<body style="margin:0;font:16px/20px Helvetica"><div style="width:300px"><div id=a style="max-width:calc(100% - 32px);min-width:fit-content">Enough words to need more than a single line of text here</div><div id=b style="max-width:20px;min-width:fit-content">Hi you there</div></div><p id=c style="max-width:10ch">0000 0000 0000</p><div id=d style="width:10ch"></div><div id=e style="width:10ch;letter-spacing:-1px"></div>`, 600)
	if got := g["a"].Bounds.Dx(); got != 300 {
		t.Errorf("fit-content minimum gives %d, want 300", got)
	}
	if got := g["b"].Bounds.Dy(); got != 20 {
		t.Errorf("fit-content minimum gives %d lines", got/20)
	}
	if c, d, e := g["c"].Bounds.Dx(), g["d"].Bounds.Dx(), g["e"].Bounds.Dx(); c != 89 || d != 89 || e != 89 {
		t.Errorf("10ch is %d, %d and %d, want 89", c, d, e)
	}
}

// A height of fit-content isn't stretched between top and bottom, and
// unset clears an offset.
func TestPositionedFitContent(t *testing.T) {
	checkRects(t, "fit-content", `<style>#a{right:20px;bottom:0} #a{right:unset}</style><div style="position:relative;height:200px"><div id=a style="position:absolute;top:8px;left:16px;height:fit-content"><div style="width:50px;height:30px"></div></div></div>`, 600,
		map[string]image.Rectangle{"a": image.Rect(16, 8, 66, 38)})
}

// The BBC's logo is as tall as its fixed-height grid, and no wider than its
// ratio makes it.
func TestPercentageHeightImageInAGrid(t *testing.T) {
	g := layPictures(t, `<body style="margin:0"><div style="display:flex;justify-content:center;width:300px"><h1 id=h style="margin:0;display:grid;place-items:center;height:20px"><img id=a style="display:block;width:auto;height:100%"></h1></div>`, 600)
	if got, want := g["a"].Bounds, image.Rect(130, 0, 170, 20); got != want {
		t.Errorf("image %v, want %v in %v", got, want, g["h"].Bounds)
	}
}

// Percentage limits follow the container's height when it changes.
func TestPercentageLimitsAreNotReused(t *testing.T) {
	checkRects(t, "stretched", `<div style="display:flex;width:200px"><div style="width:20px;height:100px"></div><div style="width:50px"><div id=a style="min-height:50%"></div></div></div>`, 600,
		map[string]image.Rectangle{"a": image.Rect(20, 0, 70, 50)})
}

// Python.org's floats are percentages that add up to the whole width.
func TestPercentageFloatsFillOneLine(t *testing.T) {
	half := "float:left;height:10px;width:48.93617%"
	checkRects(t, "halves", `<div style="width:1152px"><div id=a style="`+half+`;margin-right:2.12766%"></div><div id=b style="`+half+`"></div></div>`, 1200,
		map[string]image.Rectangle{"a": image.Rect(0, 0, 564, 10), "b": image.Rect(588, 0, 1152, 10)})
	third := "float:right;height:10px;width:33.33333%"
	checkRects(t, "thirds", `<div style="width:401px"><div id=a style="`+third+`"></div><div id=b style="`+third+`"></div><div id=c style="`+third+`"></div></div>`, 600,
		map[string]image.Rectangle{"c": image.Rect(0, 0, 134, 10)})
}

// Python.org's header shrinks to fit the floats side by side in it.
func TestFloatsAddToTheirContainer(t *testing.T) {
	f := `<div style="float:left;width:50px;height:10px"></div>`
	for markup, want := range map[string]int{
		f + f:                100,
		f + `<p></p>` + f:    50,
		f + `<img width=30>`: 80,
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0"><div id=a style="float:right">`+markup+`</div>`, 600)
		if got := g["a"].Bounds.Dx(); got != want {
			t.Errorf("%s: %d wide, want %d", markup, got, want)
		}
	}
}

// Tailwind writes a span on both sides of the slash.
func TestSpanOnBothLines(t *testing.T) {
	checkRects(t, "span", `<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));width:200px"><div id=a style="grid-column:span 2/span 2;height:10px"></div></div>`, 600,
		map[string]image.Rectangle{"a": image.Rect(0, 0, 200, 10)})
}
