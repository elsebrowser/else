package box_test

import (
	"fmt"
	"image"
	"testing"
)

const words = `one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty`

// Lines beside a float are shortened, and lines below it are not.
func TestLinesWrapAroundAFloat(t *testing.T) {
	r, g := lay(t, `<body style="margin:0;font:16px Helvetica"><div style="width:300px"><div id=f style="float:left;width:100px;height:60px;margin-right:10px"></div><p style="margin:0"><span id=t>`+words+`</span></p></div>`, 390)
	rects := g["t"].Rects
	if len(rects) < 4 || rects[0].Min.X != 110 || rects[len(rects)-1].Min.X != 0 {
		t.Fatalf("lines start at %v\n%s", rects, r.Dump())
	}
	for i, rect := range rects {
		if beside := rect.Min.Y < 60; beside != (rect.Min.X == 110) {
			t.Errorf("line %d at %v", i, rect)
		}
	}
}

// A float in one subtree shortens lines in another, because both are in the
// same block formatting context.
func TestFloatReachesIntoALaterSubtree(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px Helvetica"><div style="width:300px"><div><div><div id=f style="float:right;width:120px;height:80px"></div></div></div><section style="padding-left:20px"><article><p style="margin:0"><span id=t>`+words+`</span></p></article></section></div>`, 390)
	first, last := g["t"].Rects[0], g["t"].Rects[len(g["t"].Rects)-1]
	if first.Min.X != 20 || first.Max.X > 180 {
		t.Errorf("first line %v, want it between 20 and 180", first)
	}
	if last.Min.Y < 80 {
		t.Fatalf("text ends at %v, above the float's bottom", last)
	}
}

// Clearing moves a block below the floats, and a flow root grows to hold them.
func TestClearAndFlowRoot(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=plain style="width:300px"><div style="float:left;width:50px;height:70px"></div><div id=c style="clear:both;height:10px"></div></div><div id=root style="display:flow-root;width:300px"><div style="float:left;width:50px;height:70px"></div></div><div id=after style="height:5px"></div>`, 390)
	want := map[string]image.Rectangle{"c": image.Rect(0, 70, 300, 80), "plain": image.Rect(0, 0, 300, 80), "root": image.Rect(0, 80, 300, 150), "after": image.Rect(0, 150, 390, 155)}
	for id, rect := range want {
		if g[id].Bounds != rect {
			t.Errorf("%s: %v, want %v", id, g[id].Bounds, rect)
		}
	}
}

// Floats fill a row and wrap to the next, as in a float-based grid.
func TestFloatsWrapIntoRows(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><ul style="margin:0;padding:0;width:400px;display:flow-root"><li id=a style="float:left;width:25%;height:40px;display:block"></li><li id=b style="float:left;width:25%;height:50px;display:block"></li><li id=c style="float:left;width:25%;height:40px;display:block"></li><li id=d style="float:left;width:25%;height:40px;display:block"></li><li id=e style="float:left;width:25%;height:40px;display:block"></li></ul>`, 420)
	want := map[string]image.Point{"a": {0, 0}, "b": {100, 0}, "c": {200, 0}, "d": {300, 0}, "e": {200, 40}}
	for id, at := range want {
		if g[id].Bounds.Min != at {
			t.Errorf("%s at %v, want %v", id, g[id].Bounds.Min, at)
		}
	}
}

// A float among text that cannot break is placed once the text is, so one
// with no room goes below the line (WPT float-nowrap-8).
func TestFloatInTextThatCannotBreak(t *testing.T) {
	for markup, top := range map[string]int{
		`some <i id=a></i>text that overflows`:               20,
		`<p>one <span>two<i id=a></i> that overflows</span>`: 40,
		`<p>one <span><i id=a></i>two that overflows</span>`: 0,
		`some <i id=a></i>`:                                  0,
		`<span>s<i id=a></i>ome text that overflows</span>`:  20,
	} {
		_, g := lay(t, `<!doctype html><style>body{margin:0;font:16px/20px monospace}div{width:120px;white-space:nowrap}p{margin:0;white-space:normal}span{white-space:nowrap}i{float:right;width:40px;height:40px}</style><div>`+markup+`</div>`, 300)
		if got := g["a"].Bounds.Min.Y; got != top {
			t.Errorf("%s: float at %d, want %d", markup, got, top)
		}
	}
}

// Text shares the float's font but must stay in normal flow inside it.
func TestTextInsideFloat(t *testing.T) {
	_, g := lay(t, `<div id=f style="float:left;font:16px/24px Helvetica">word<div id=b>block</div></div>`, 390)
	if got := g["b"].Bounds.Min.Y - g["f"].Bounds.Min.Y; got != 24 {
		t.Fatalf("block starts %dpx below float, want one line of text", got)
	}
}

// A line break that clears moves what follows it under the floats, and makes
// the block reach them if nothing does.
func TestBreakClears(t *testing.T) {
	const floats = `<div style="float:left;width:40px;height:50px"></div><div style="float:right;width:40px;height:80px"></div>One`
	for markup, want := range map[string]int{
		`<br clear=all>Two`:                     98,
		`<br clear=left>Two`:                    68,
		`<br clear=RIGHT>Two`:                   98,
		`<br style="clear:both">Two`:            98,
		`<br clear=none>Two`:                    36,
		`<br clear=all style="clear:none">Two`:  36,
		`<br clear=all>`:                        80,
		`<br><br clear=all><br>Two`:             116,
		`<span><br clear=all>Two</span>`:        98,
		`<span><br clear=all> </span>Two`:       36,
		`<span><br clear=all><b></b></span>Two`: 98,
	} {
		_, g := lay(t, `<!doctype html><body style="margin:0;font:14px/18px Helvetica"><div id=a style="width:170px">`+floats+markup+`</div>`, 400)
		if got := g["a"].Bounds.Dy(); got != want {
			t.Errorf("%s is %d high, want %d", markup, got, want)
		}
	}
}

// A line made taller by what is on it keeps clear of a float that starts
// lower down than its own text would reach.
func TestTallLineClearsLowerFloat(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="width:400px"><div style="float:left;width:150px;height:75px"></div><div style="float:right;width:300px;height:75px"></div><span id=a style="display:inline-block;vertical-align:top;width:200px;height:50px"></span> <span id=b style="display:inline-block;vertical-align:top;width:200px;height:50px"></span></div>`, 800)
	if got, want := g["a"].Bounds, image.Rect(150, 0, 350, 50); got != want {
		t.Errorf("first box at %v, want %v", got, want)
	}
	if got, want := g["b"].Bounds, image.Rect(0, 150, 200, 200); got != want {
		t.Errorf("second box at %v, want %v under both floats", got, want)
	}
}

// A box that lays out apart from floats and has no room beside one keeps its
// top margin to itself, so the float does not come down with it.
func TestSeparateBoxLeavesFloatInPlace(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="overflow:hidden;width:200px"><div><div><div id=f style="float:left;width:200px;height:200px"></div></div><div id=b style="margin-top:200px;overflow:hidden;width:200px;height:1px"></div></div></div>`, 800)
	if got, want := g["f"].Bounds, image.Rect(0, 0, 200, 200); got != want {
		t.Errorf("float at %v, want %v", got, want)
	}
	if got, want := g["b"].Bounds, image.Rect(0, 200, 200, 201); got != want {
		t.Errorf("box at %v, want %v", got, want)
	}
}

// Such a box fits beside a float by its border box: its far margin gives way,
// but it does not go under a float outside its parent.
func TestSeparateBoxFitsByItsBorderBox(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="width:100px"><div style="float:left;width:50px;height:100px"></div><div id=a style="overflow:hidden;margin-right:1px;width:50px;height:100px"></div></div><div style="width:100px;clear:both"><div style="float:right;width:50px;height:50px"></div><div style="margin-right:50px"><div id=b style="overflow:hidden;width:100px;height:50px"></div></div></div>`, 800)
	if got, want := g["a"].Bounds, image.Rect(50, 0, 100, 100); got != want {
		t.Errorf("box with a margin at %v, want %v beside the float", got, want)
	}
	if got, want := g["b"].Bounds, image.Rect(0, 150, 100, 200); got != want {
		t.Errorf("wide box at %v, want %v under the float", got, want)
	}
}

// A float too wide for its block goes below a float outside the block that
// it would cover, and below a float on its own side that it would stick out
// beside.
func TestWideFloatKeepsOffOuterFloats(t *testing.T) {
	for name, markup := range map[string]string{
		"across": `<div style="float:right;width:50px;height:300px"></div><div style="margin-right:100px"><div id=f style="float:left;width:475px;height:10px"></div></div>`,
		"beside": `<div style="float:left;width:50px;height:300px"></div><div style="margin-left:100px"><div id=f style="float:left;width:425px;height:10px"></div></div>`,
	} {
		_, g := lay(t, `<body style="margin:0"><div style="float:left;width:500px;height:500px">`+markup+`</div>`, 800)
		if y := g["f"].Bounds.Min.Y; y != 300 {
			t.Errorf("%s: the float is at %d, want 300", name, y)
		}
	}
}

// A box with no room beside a float goes right under it, however large its
// margin, when it is the first thing in its block; after other content its
// margin is measured from that content.
func TestSeparateBoxUnderFloatDropsItsMargin(t *testing.T) {
	box := `<div style="float:left;width:200px;height:150px"></div><div id=b style="margin-top:300px;overflow:hidden;width:200px;height:100px"></div>`
	for markup, want := range map[string]int{
		`<div>` + box + `</div>`:                                150,
		`<div><div style="height:10px"></div>` + box + `</div>`: 310,
	} {
		_, g := lay(t, `<body style="margin:0"><div style="display:flow-root;width:200px">`+markup+`</div>`, 800)
		if y := g["b"].Bounds.Min.Y; y != want {
			t.Errorf("%s: the box is at %d, want %d", markup, y, want)
		}
	}
}

// A space that wraps, collapsed into the space ending a box that does not
// wrap, still lets the line break there.
func TestLineBreaksBetweenBoxesThatDoNotWrap(t *testing.T) {
	_, g := lay(t, `<style>span{white-space:nowrap}</style><div id=d style="width:100px;font:16px/20px monospace"><span>XXXX </span> <span>XXXX </span> <span>XXXX </span> <span>XXXX </span></div>`, 800)
	if h := g["d"].Bounds.Dy(); h != 40 {
		t.Errorf("the block is %dpx tall, want two lines of 20px", h)
	}
}

// Chrome measures an empty block that clears from the top of its parent, so
// the margin before it stays inside the parent when floats end below there.
func TestMarginBeforeClearingBlock(t *testing.T) {
	page := func(float int) string {
		return fmt.Sprintf(`<!DOCTYPE html><style>body{margin:0}#w{display:flow-root}#p:after{content:"";display:block;clear:both}
#c{margin-bottom:30px}.f{float:left;width:30px;height:%dpx}.s{height:100px}</style><div id=w><div id=p><div id=c><div class=f></div><div class=s></div></div></div></div>`, float)
	}
	for float, want := range map[int]int{29: 100, 31: 130, 200: 200} {
		_, g := lay(t, page(float), 400)
		if got := g["p"].Bounds.Dy(); got != want {
			t.Errorf("float %dpx tall: parent is %d high, want %d", float, got, want)
		}
	}
}

func TestVerticalFloatsWrapAndClear(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0}
	section {writing-mode:vertical-rl;width:120px;height:100px}
	div {float:left;width:20px;height:40px;margin:5px}
	</style><section>
	<div id=a></div><div id=b style="float:right"></div>
	<div id=c></div><div id=d style="clear:both"></div>
	</section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(95, 5, 115, 45), "b": image.Rect(95, 55, 115, 95),
		"c": image.Rect(65, 5, 85, 45), "d": image.Rect(35, 5, 55, 45),
	})
}

func TestShapeOutsideLineBands(t *testing.T) {
	for _, shape := range []string{"shape(from 0 0, line to 0 100%, line to 100% 100%, close)", "path('M0 0 L0 100 L100 100 Z')"} {
		_, g := lay(t, `<body style="margin:0;width:200px;line-height:25px"><div style="float:left;width:100px;height:100px;shape-outside:`+shape+`"></div><span id=t>a<br>b<br>c<br>d<br>e</span>`, 390)
		rects := g["t"].Rects
		for i, x := range []int{25, 50, 75, 100, 0} {
			if len(rects) <= i || rects[i].Min.X != x {
				t.Fatalf("%s line %d want x=%d, got %v", shape, i, x, rects)
			}
		}
	}
}

func TestShapeMarginAndRoundedBox(t *testing.T) {
	for _, test := range []struct {
		style string
		want  []int
	}{
		// The margin is a disc carried along the sides, kept to the float's margin box.
		{"shape-outside:inset(25px 50px 25px 0);shape-margin:10px", []int{60, 60, 60, 60, 0}},
		{"shape-outside:inset(25px 50px 25px 0);shape-margin:5%", []int{60, 60, 60, 60, 0}},
		{"shape-outside:inset(25px 50px 25px 0);shape-margin:9999px", []int{100, 100, 100, 100, 0}},
		{"shape-outside:border-box;border-radius:0 100px 0 0", []int{66, 87, 97, 100, 0}},
		{"box-sizing:border-box;border:20px solid;shape-outside:half-border-box", []int{90, 90, 90, 90, 0}},
	} {
		_, g := lay(t, `<body style="margin:0;width:200px;line-height:25px"><div style="float:left;width:100px;height:100px;`+test.style+`"></div><span id=t>a<br>b<br>c<br>d<br>e</span>`, 390)
		rects := g["t"].Rects
		for i, x := range test.want {
			if len(rects) <= i || rects[i].Min.X < x-1 || rects[i].Min.X > x+1 {
				t.Errorf("%s: line %d should start at %d, got %v", test.style, i, x, rects)
				break
			}
		}
	}
}

func TestLineMovesDownBesideShape(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;width:100px;line-height:10px"><div style="float:left;width:100px;height:100px;shape-outside:polygon(0 0, 100% 0, 0 100%)"></div><i id=t style="display:inline-block;width:50px;height:10px"></i>`, 390)
	if y := g["t"].Bounds.Min.Y; y < 49 || y > 52 {
		t.Errorf("the box should fit half way down the shape, got %v", g["t"].Bounds)
	}
}

func TestVerticalTextBesideFloat(t *testing.T) {
	const page = `<style>
	body {margin:0}
	section {writing-mode:%s;inline-size:200px;line-height:0}
	#f {float:%s;inline-size:50px;block-size:60px}
	i {display:inline-block;inline-size:80px;block-size:30px}
	</style><section id=s><div id=f></div><i id=a></i><i id=b></i><i id=c></i></section>`
	for _, test := range []struct {
		mode, side       string
		s, f, a, b, last image.Rectangle
	}{
		{"vertical-rl", "left", image.Rect(0, 0, 90, 200), image.Rect(30, 0, 90, 50), image.Rect(60, 50, 90, 130), image.Rect(30, 50, 60, 130), image.Rect(0, 0, 30, 80)},
		{"vertical-lr", "right", image.Rect(0, 0, 90, 200), image.Rect(0, 150, 60, 200), image.Rect(0, 0, 30, 80), image.Rect(30, 0, 60, 80), image.Rect(60, 0, 90, 80)},
		{"sideways-lr", "left", image.Rect(0, 0, 90, 200), image.Rect(0, 150, 60, 200), image.Rect(0, 70, 30, 150), image.Rect(30, 70, 60, 150), image.Rect(60, 120, 90, 200)},
	} {
		_, g := lay(t, fmt.Sprintf(page, test.mode, test.side), 400)
		expect(t, g, map[string]image.Rectangle{"s": test.s, "f": test.f, "a": test.a, "b": test.b, "c": test.last})
	}
}

func TestVerticalBlocksBesideFloat(t *testing.T) {
	const page = `<style>
	body {margin:0}
	section {writing-mode:%s;width:%s;height:100px;line-height:0;align-content:%s}
	#f {float:left;inline-size:20px;block-size:60px}
	i {display:inline-block;inline-size:50px;block-size:30px}
	#b {inline-size:10px;block-size:10px;clear:%s}
	</style><section id=s><div id=f></div><div><i id=a></i></div><div id=b></div></section>`
	for _, test := range []struct {
		mode, width, align, clear string
		s, f, a, b                image.Rectangle
	}{
		{"vertical-lr", "200px", "normal", "none", image.Rect(0, 0, 200, 100), image.Rect(0, 0, 60, 20), image.Rect(0, 20, 30, 70), image.Rect(30, 0, 40, 10)},
		{"vertical-rl", "200px", "normal", "both", image.Rect(0, 0, 200, 100), image.Rect(140, 0, 200, 20), image.Rect(170, 20, 200, 70), image.Rect(130, 0, 140, 10)},
		{"vertical-lr", "200px", "end", "none", image.Rect(0, 0, 200, 100), image.Rect(140, 0, 200, 20), image.Rect(140, 20, 170, 70), image.Rect(170, 0, 180, 10)},
		{"vertical-rl", "200px", "end", "none", image.Rect(0, 0, 200, 100), image.Rect(0, 0, 60, 20), image.Rect(30, 20, 60, 70), image.Rect(20, 0, 30, 10)},
		{"vertical-rl", "max-content", "normal", "both", image.Rect(0, 0, 70, 100), image.Rect(10, 0, 70, 20), image.Rect(40, 20, 70, 70), image.Rect(0, 0, 10, 10)},
	} {
		_, g := lay(t, fmt.Sprintf(page, test.mode, test.width, test.align, test.clear), 400)
		expect(t, g, map[string]image.Rectangle{"s": test.s, "f": test.f, "a": test.a, "b": test.b})
	}
}

func TestLogicalInsetsInVerticalText(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0}
	section {position:absolute;writing-mode:vertical-rl;width:200px;height:100px}
	i {position:absolute;inline-size:30px;block-size:20px;inset-block-start:10px;inset-inline-start:5px}
	</style><section><i id=a></i></section>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(170, 5, 190, 35)})
}

func TestShapeFromGradient(t *testing.T) {
	const page = `<style>
	body {margin:0;line-height:0}
	section {width:200px}
	#f {float:left;width:100px;height:40px;shape-outside:%s}
	i {display:inline-block;width:80px;height:20px}
	</style><section><div id=f></div><i id=a></i><br><i id=b></i></section>`
	for _, test := range []struct {
		shape string
		a, b  int
	}{
		{"linear-gradient(to right, black 60px, transparent 60px)", 60, 60},
		{"linear-gradient(black 20px, transparent 20px)", 100, 0},
		{"linear-gradient(to right, black 60px, transparent 60px);shape-margin:10px", 70, 70},
		{"linear-gradient(to right, black, transparent);shape-image-threshold:.5", 50, 50},
		{"linear-gradient(transparent, transparent)", 0, 0},
	} {
		_, g := lay(t, fmt.Sprintf(page, test.shape), 400)
		expect(t, g, map[string]image.Rectangle{"a": image.Rect(test.a, 0, test.a+80, 20), "b": image.Rect(test.b, 20, test.b+80, 40)})
	}
}

func TestWideGradientFloat(t *testing.T) {
	const src = `<style>
 body {margin:0; font-size:0}
 section {width:50000px}
 div {float:left;width:46400px;height:30px;
      shape-outside:linear-gradient(to right, black 10px, transparent 10px);
      shape-margin:%dpx}
 i {display:inline-block;width:10px;height:10px}
 </style><section id=container><div id=float></div><i></i><br><i id=probe></i></section>`
	for _, margin := range []int{60000, 65535, 65536, 65537, 70000} {
		t.Run(fmt.Sprintf("%dpx", margin), func(t *testing.T) {
			_, g := lay(t, fmt.Sprintf(src, margin), 800)
			expect(t, g, map[string]image.Rectangle{
				"container": image.Rect(0, 0, 50000, 20),
				"float":     image.Rect(0, 0, 46400, 30),
				"probe":     image.Rect(46400, 10, 46410, 20),
			})
		})
	}
}
