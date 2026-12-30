package box_test

import (
	"image"
	"testing"
)

func TestColumnRatioBasisIgnoresMinimum(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;flex-direction:column;align-items:start;height:200px"><div id=a style="flex:1 0 auto;min-height:100px;aspect-ratio:1"><div style="width:1px"></div></div><div style="flex:1 0 1px"></div></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 100)})
}

// A wrapping row breaks into lines, and each line shares out its own free
// space and takes the height of its own tallest item.
func TestRowWraps(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=row style="display:flex;flex-wrap:wrap;width:300px;gap:10px"><div id=a style="flex:1 1 120px;height:20px"></div><div id=b style="flex:1 1 120px;height:50px"></div><div id=c style="flex:1 1 120px;height:20px"></div><div id=d style="flex:1 1 120px;height:20px"></div><div id=e style="flex:1 1 120px;height:20px"></div></div><div id=fixed style="display:flex;flex-wrap:wrap;width:300px"><div id=x style="flex:none;width:200px;height:10px"></div><div id=y style="flex:none;width:200px;height:10px"></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 145, 20), "b": image.Rect(155, 0, 300, 50),
		"c": image.Rect(0, 60, 145, 80), "d": image.Rect(155, 60, 300, 80),
		"e": image.Rect(0, 90, 300, 110), "row": image.Rect(0, 0, 300, 110),
		"x": image.Rect(0, 110, 200, 120), "y": image.Rect(0, 120, 200, 130),
	})
}

// In a column with a definite height, the growing item takes the space the
// others leave, and a percentage height inside it resolves against that.
func TestColumnSharesADefiniteHeight(t *testing.T) {
	r, g := lay(t, `<body style="margin:0"><div id=col style="display:flex;flex-direction:column;width:200px;height:300px"><div id=head style="height:50px"></div><div id=main style="flex:1"><div id=fill style="height:100%"></div></div><div id=foot style="height:30px"></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"head": image.Rect(0, 0, 200, 50), "main": image.Rect(0, 50, 200, 270),
		"fill": image.Rect(0, 50, 200, 270), "foot": image.Rect(0, 270, 200, 300),
	})
	if r.Stats.Relayouts != 1 {
		t.Errorf("%d second layouts, want 1", r.Stats.Relayouts)
	}
}

// Items stretch across a column unless they are aligned, when they shrink
// to their content. A column with no definite height stacks its items.
func TestColumnAlignsAcross(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/1.5 Helvetica"><div id=col style="display:flex;flex-direction:column;width:200px;row-gap:5px"><div id=wide>wide</div><div id=mid style="align-self:center"><span id=text>mid</span></div><div id=end style="align-self:flex-end;width:40px;height:10px"></div><div id=row style="display:flex"><div id=cell style="flex:1">a</div><div style="height:60px"></div></div></div>`, 390)
	if g["wide"].Bounds.Dx() != 200 || g["mid"].Bounds.Dx()-g["text"].Bounds.Dx() > 1 {
		t.Errorf("wide %v mid %v text %v", g["wide"].Bounds, g["mid"].Bounds, g["text"].Bounds)
	}
	if c := g["mid"].Bounds; c.Min.X+c.Max.X < 199 || c.Min.X+c.Max.X > 201 {
		t.Errorf("mid %v is not centred", c)
	}
	expect(t, g, map[string]image.Rectangle{"end": image.Rect(160, 58, 200, 68), "cell": image.Rect(0, 73, 200, 133), "col": image.Rect(0, 0, 200, 133)})
}

// A flex: 1 item starts from a zero basis, but is never made shorter than
// its content. Page layouts put their main content in one of these, often in
// a column with no height of its own.
func TestColumnItemIsNotShorterThanItsContent(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=page style="display:flex;flex-direction:column"><div id=main style="flex:1 0 0px"><div style="height:80px"></div></div><div id=foot style="height:30px"></div></div><div id=short style="display:flex;flex-direction:column;height:50px"><div id=tall style="flex:1 0 0px"><div style="height:80px"></div></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"main": image.Rect(0, 0, 390, 80), "foot": image.Rect(0, 80, 390, 110),
		"page": image.Rect(0, 0, 390, 110), "tall": image.Rect(0, 110, 390, 190),
	})
}

// A percentage width is of the row, and sizes the item when it has no basis.
// It still shrinks when the row is full, but not below its content.
func TestRowPercentageWidths(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;width:400px"><div id=a style="width:25%;height:10px"></div><div id=b style="width:50%"></div></div><div style="display:flex;width:400px"><div id=c style="width:100%;height:10px"></div><div id=d style="flex:none;width:100px"></div></div><div style="display:flex;flex-wrap:wrap;width:400px"><div id=e style="width:50%;height:10px"></div><div id=f style="width:50%"></div><div id=g style="width:50%;height:10px"></div></div><div style="display:flex;width:400px"><div id=h style="width:100%;height:10px"><div style="width:350px"></div></div><div id=i style="width:100%"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 100, 10), "b": image.Rect(100, 0, 300, 10),
		"c": image.Rect(0, 10, 300, 20), "d": image.Rect(300, 10, 400, 20),
		"e": image.Rect(0, 20, 200, 30), "f": image.Rect(200, 20, 400, 30), "g": image.Rect(0, 30, 200, 40),
		"h": image.Rect(0, 40, 350, 50), "i": image.Rect(350, 40, 400, 50),
	})
}

// An item that reaches its limit gives its share to the others, whether the
// row is growing or shrinking. Padding never shrinks.
func TestRowSharesAroundLimits(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;width:300px"><div id=a style="flex:1;max-width:50px;height:10px"></div><div id=b style="flex:1"></div><div id=c style="flex:1"></div></div><div style="display:flex;width:300px"><div id=d style="flex:0 1 200px;min-width:180px;height:10px"></div><div id=e style="flex:0 1 200px"></div></div><div style="display:flex;width:300px"><div id=f style="flex:0 1 200px;box-sizing:border-box;padding-left:100px;height:10px"></div><div id=g style="flex:0 1 200px"></div></div><div style="display:flex;width:300px"><div id=h style="flex:.5 1 0px;height:10px"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 50, 10), "b": image.Rect(50, 0, 175, 10), "c": image.Rect(175, 0, 300, 10),
		"d": image.Rect(0, 10, 180, 20), "e": image.Rect(180, 10, 300, 20),
		"f": image.Rect(0, 20, 167, 30), "g": image.Rect(167, 20, 300, 30),
		"h": image.Rect(0, 30, 150, 40),
	})
}

// Automatic margins take the space left in a row or column, before it is
// used for alignment, and an item with one across the line is not stretched.
func TestFlexAutoMargins(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;width:300px;height:50px"><div id=a style="width:50px"></div><div id=b style="width:50px;margin-left:auto"></div></div><div style="display:flex;width:300px;height:50px;justify-content:flex-end"><div id=c style="width:100px;height:10px;margin:auto"></div></div><div style="display:flex;flex-direction:column;width:300px;height:100px"><div id=d style="height:10px"></div><div id=e style="margin:auto auto 0;max-width:100px;width:100%;height:20px"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 50, 50), "b": image.Rect(250, 0, 300, 50),
		"c": image.Rect(100, 70, 200, 80),
		"d": image.Rect(0, 100, 300, 110), "e": image.Rect(100, 180, 200, 200),
	})
}

// A minimum height is shared out like a definite one, and a stretched item
// keeps to its maximum width.
func TestFlexMinimumHeight(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=page style="display:flex;flex-direction:column;min-height:200px"><div id=a style="height:20px"></div><div id=b style="flex:1;max-width:100px"></div><div id=c style="height:30px"></div></div><div id=row style="display:flex;min-height:50px"><div id=d style="width:10px"></div><div id=e style="width:10px;height:10px;align-self:center"></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"page": image.Rect(0, 0, 390, 200), "b": image.Rect(0, 20, 100, 170), "c": image.Rect(0, 170, 390, 200),
		"row": image.Rect(0, 200, 390, 250), "d": image.Rect(0, 200, 10, 250), "e": image.Rect(10, 220, 20, 230),
	})
}

// Content that does not fit is centred past both edges.
func TestRowCentresOverflow(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;width:100px;margin-left:100px;justify-content:center"><div id=a style="flex:none;width:200px;height:10px"></div></div><div style="display:flex;width:100px;justify-content:space-evenly"><div id=b style="width:20px;height:10px"></div><div id=c style="width:20px"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(50, 0, 250, 10), "b": image.Rect(20, 10, 40, 20), "c": image.Rect(60, 10, 80, 20),
	})
}

// An item taller than its row is centred over the row, not over itself.
func TestRowCentresTallItem(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;height:20px;margin-top:50px;align-items:center"><div id=a style="width:10px;height:40px"></div><div id=b style="width:10px;height:10px"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 40, 10, 80), "b": image.Rect(10, 55, 20, 65)})
}

// Clipping lets an item shrink below its content, but a clipped box inside
// an item still counts towards the item's own minimum.
func TestClippedContentKeepsItsMinimum(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;width:200px"><div id=a style="width:150px;height:10px"><div style="overflow:hidden"><div style="width:150px"></div></div></div><div id=b style="width:150px;overflow:hidden"><div style="width:150px"></div></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 150, 10), "b": image.Rect(150, 0, 200, 10)})
}

func TestColumnItemFitsItsContent(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;flex-direction:column;width:200px"><div id=a style="width:fit-content"><div style="width:60px;height:10px"></div></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 60, 10)})
}

func TestWrappedLinesShareTheHeight(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		top, tall int
	}{
		{"normal", 50, 50}, {"flex-start", 20, 20}, {"flex-end", 80, 20}, {"center", 50, 20}, {"space-between", 80, 20},
	} {
		_, got := lay(t, `<style>body{margin:0}div{display:flex;flex-wrap:wrap;width:100px;height:100px;align-content:`+tc.mode+`}i{width:60px;min-height:20px}</style><div><i></i><i id=a></i></div>`, 400)
		if r := got["a"].Bounds; r.Min.Y != tc.top || r.Dy() != tc.tall {
			t.Errorf("%s: %v", tc.mode, r)
		}
	}
}

// Space alone is not a flex or grid item, whatever white-space is, so it adds
// no gap (Cloudflare's main button). Space beside text is kept with it.
func TestSpaceIsNotAnItem(t *testing.T) {
	for _, display := range []string{"inline-flex", "inline-grid;grid-auto-flow:column"} {
		for _, space := range []string{"normal", "nowrap", "pre", "pre-wrap", "break-spaces", "pre-line"} {
			_, g := lay(t, `<style>a{display:`+display+`;gap:8px;white-space:`+space+`}b{width:20px;height:9px}</style><body style="margin:0;font:16px Helvetica">
<a id=bare> <b></b>
</a><br><a id=hard>&nbsp;<b></b></a>`, 390)
			if w := g["bare"].Bounds.Dx(); w != 20 {
				t.Errorf("%s, %s: %dpx wide with space around the item, want 20", display, space, w)
			}
			if w := g["hard"].Bounds.Dx(); w <= 28 {
				t.Errorf("%s, %s: %dpx wide with a no-break space, want over 28", display, space, w)
			}
		}
	}
}

// A stretched flex item is laid out a second time at the row's height, so a
// child with a percentage height fills it.
func TestStretchedItemIsLaidOutAgain(t *testing.T) {
	r, g := lay(t, `<body style="margin:0"><div id=row style="display:flex;width:300px"><div id=short style="width:100px"><div id=fill style="height:100%;background:red">a</div></div><div id=tall style="width:100px;height:120px"></div></div>`, 390)
	if g["short"].Bounds.Dy() != 120 || g["fill"].Bounds.Dy() != 120 {
		t.Errorf("short %v fill %v, want both 120 tall", g["short"].Bounds, g["fill"].Bounds)
	}
	if r.Stats.Relayouts != 1 {
		t.Errorf("%d second layouts, want 1", r.Stats.Relayouts)
	}
}

// A column with only a least height has no height for its items to share, so
// a percentage height inside the item that grows is that of its content.
func TestColumnWithOnlyALeastHeightGivesNoPercentageBase(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=col style="display:flex;flex-direction:column;width:200px;min-height:300px"><div id=main style="flex:1"><div id=fill style="height:100%"><div style="height:20px"></div></div></div></div>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"col": image.Rect(0, 0, 200, 300), "main": image.Rect(0, 0, 200, 300), "fill": image.Rect(0, 0, 200, 20),
	})
}

func TestBalancedFlexLines(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;flex-wrap:balance;gap:10px;width:100px}i{width:25px;height:25px}</style>
	<div><i></i><i></i><i id=a></i><i></i></div>
	<div style="flex-line-count:2"><i></i><i id=b></i><i id=c></i></div>
	<div style="flex-direction:column;height:100px;align-content:start"><i style="height:40px"></i><i></i><i id=d></i><i></i></div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 35, 25, 60),
		"b": image.Rect(35, 60, 60, 85),
		"c": image.Rect(0, 95, 25, 120),
		"d": image.Rect(35, 120, 60, 145),
	})
}

func TestBalancedIntrinsicSize(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;width:max-content;flex-wrap:balance;flex-line-count:2;gap:20px}i{width:40px;height:40px}</style>
	<div id=a><i></i><i></i><i></i></div>
	<div id=b style="flex-direction:column"><i></i><i></i><i></i></div>
	<div style="flex-direction:column;width:100px"><i style="width:60%" id=c></i><i></i></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 100), "b": image.Rect(0, 100, 100, 200), "c": image.Rect(0, 200, 60, 240)})
}

func TestVerticalFlexAxes(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;writing-mode:vertical-rl;flex-wrap:wrap;block-size:70px;inline-size:50px;gap:10px 5px}i{width:30px;height:20px}</style>
	<div><i id=a></i><i id=b></i><i id=c></i></div>
	<div style="writing-mode:sideways-lr"><i id=d></i></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(40, 0, 70, 20), "b": image.Rect(40, 25, 70, 45), "c": image.Rect(0, 0, 30, 20), "d": image.Rect(0, 80, 30, 100)})
}

func TestLegacyBoxSingleLine(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:-webkit-box;width:90px;flex-wrap:balance"><div style="width:60px;height:20px"></div><div id=b style="width:60px;height:20px"></div></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"b": image.Rect(45, 0, 90, 20)})
}

func TestFlexSelfStart(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;direction:rtl;flex-direction:column;width:100px;position:relative"><i id=a style="width:20px;height:20px;align-self:self-start;direction:ltr"></i><i id=b style="position:absolute;width:20px;height:20px;align-self:self-end;direction:ltr"></i></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 20, 20), "b": image.Rect(80, 0, 100, 20)})
}

func TestVerticalFlexText(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;flex-direction:column;align-items:start}span{writing-mode:vertical-rl;line-height:20px}</style><div><span id=a>one<br>two</span></div>`, 400)
	if got := g["a"].Bounds.Dx(); got != 40 {
		t.Errorf("two vertical lines span %d pixels, want 40", got)
	}
}

// Upright letters take an em each in a font with no heights for them, and so
// does the hyphen of a divided word.
func TestVerticalUprightText(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{font:20px monospace;writing-mode:vertical-rl;text-orientation:upright;width:min-content}</style><div id=a>abc</div><div id=b style="height:4em">abc&shy;def</div><div id=c style="height:5ch"></div>`, 400)
	if a, b, c := g["a"].Bounds, g["b"].Bounds, g["c"].Bounds; a.Dy() != 60 || b.Dx() != 2*a.Dx() || c.Dy() != 100 {
		t.Errorf("got %v, %v and %v", a, b, c)
	}
}

func TestColumnCentralBaseline(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;flex-direction:column;align-items:baseline;width:200px}span{writing-mode:vertical-lr;line-height:10px}</style><div><span style="padding-left:30px;margin-left:10px">one<br>two</span><span id=b>three</span></div>`, 400)
	if got := g["b"].Bounds.Min.X; got != 40 {
		t.Errorf("aligned line starts at %d, want 40", got)
	}
}

func TestVerticalBlockOverflow(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-rl;direction:rtl;height:100px;overflow:auto}div{width:30px}</style><section><div id=a></div><div id=b style="height:140px"></div></section>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(30, 0, 60, 100), "b": image.Rect(0, -40, 30, 100)})
}

func TestFlexFractionalSpaceAndReverseOverflow(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;width:40.5px;justify-content:space-between}i{width:5px;height:5px}</style>
	<div><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i id=a></i></div>
	<div style="height:10px;flex-wrap:wrap-reverse"><i id=b style="height:20px"></i></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(36, 0, 41, 5), "b": image.Rect(0, -5, 5, 15)})
}

func TestIntrinsicFlexGrowth(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=row style="display:flex;width:min-content;height:20px">
	<div style="flex:.5 1 200px;width:500px"></div>
	<div style="flex:.5 0 100px;width:200px"></div></div>
	<div id=zero style="display:flex;width:max-content;height:10px"><div style="flex:0;width:200px"></div></div>`, 800)
	if width := g["row"].Bounds.Dx(); width != 450 {
		t.Errorf("fractional growth gave %d, want 450", width)
	}
	if width := g["zero"].Bounds.Dx(); width != 0 {
		t.Errorf("zero growth gave %d, want 0", width)
	}
}

func TestIntrinsicColumnBaselines(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=col style="display:flex;flex-flow:column wrap;align-items:baseline;width:max-content;height:80px">
	<div id=a style="width:10px;height:40px;margin-left:20px"></div>
	<div id=b style="width:10px;height:40px;margin-right:20px"></div>
	<div id=c style="width:10px;height:40px"></div></div>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"col": image.Rect(0, 0, 60, 80), "a": image.Rect(20, 0, 30, 40),
		"b": image.Rect(20, 40, 30, 80), "c": image.Rect(50, 0, 60, 40),
	})
}

func TestFlexInputFixedPart(t *testing.T) {
	_, g := lay(t, `<div style="display:flex;width:300px"><div style="flex:0 0 200px"></div>
	<input id=field style="border:0;padding:0;width:calc(100% + 130px)"></div>`, 500)
	if got := g["field"].Bounds.Dx(); got != 130 {
		t.Errorf("field width %d, want 130", got)
	}
}

func TestIntrinsicFlexStretchedPicture(t *testing.T) {
	_, g := lay(t, `<div id=row style="display:inline-flex;height:100px"><canvas style="align-self:stretch"></canvas></div>`, 500)
	if got := g["row"].Bounds.Dx(); got != 200 {
		t.Errorf("row width %d, want 200 for a stretched 2:1 canvas", got)
	}
}

func TestCollapsedRowItems(t *testing.T) {
	_, g := lay(t, `<body style="margin:0">
	<div id=row style="display:flex;width:max-content;gap:5px">
	  <div style="width:20px"></div>
	  <div style="visibility:collapse;width:100px;height:30px"></div>
	  <div id=end style="width:10px"></div>
	</div>
	<div style="display:flex;width:50px;flex-wrap:wrap">
	  <div id=first style="width:50px;height:10px"></div>
	  <div style="visibility:collapse;width:10px"></div>
	  <div id=last style="width:30px;height:40px"></div>
	</div>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"row": image.Rect(0, 0, 35, 30), "end": image.Rect(25, 0, 35, 30),
		"first": image.Rect(0, 30, 50, 40), "last": image.Rect(0, 70, 30, 110),
	})
}

// A field with no text in it lines up as one with text does.
func TestEmptyFieldBaseline(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;align-items:baseline;line-height:20px}input{height:44px;margin:0;box-sizing:border-box}</style>
	<div><b id=a>x</b><input></div><div><b id=b>x</b><input value=v></div><div><b id=c>x</b><form style="display:flex;margin:0"><input type=search></form></div>`, 400)
	for i, id := range []string{"a", "b", "c"} {
		if at := g[id].Bounds.Min.Y - 44*i; at < 10 || at > 14 {
			t.Errorf("%s is %dpx down its row", id, at)
		}
	}
}

func TestVerticalFlexJustification(t *testing.T) {
	_, g := lay(t, `<body style="margin:0">
	<div style="display:flex;writing-mode:vertical-rl;justify-content:right;width:40px;height:80px">
	  <div id=bottom style="height:20px"></div>
	</div>`, 300)
	expect(t, g, map[string]image.Rectangle{"bottom": image.Rect(0, 60, 40, 80)})
}

func TestFlexBaselineOutsideItem(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=row style="display:flex;align-items:baseline">
		<div style="height:100px"><div style="margin-top:200px">text</div></div>
	</div>`, 400)
	expect(t, g, map[string]image.Rectangle{"row": image.Rect(0, 0, 400, 100)})
}

func TestFlexColumnSynthesizedBaseline(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="direction:rtl;width:50px;display:flex;flex-direction:column;align-items:baseline">
		<div id=a style="width:10px;height:10px"></div>
		<div id=b style="width:30px;height:10px;margin:0 5px 0 2px"></div>
	</div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(15, 0, 25, 10), "b": image.Rect(15, 10, 45, 20),
	})
}

func TestOrthogonalFlexBaseline(t *testing.T) {
	_, g := lay(t, `<style>span{display:inline-block;width:20px;height:10px}</style>
	<body style="margin:0"><div style="display:flex;align-items:baseline;line-height:0">
		<div style="height:40px;width:10px"></div>
		<div id=v style="writing-mode:vertical-lr"><span id=a></span><br><span id=b></span></div>
	</div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"v": image.Rect(10, 30, 50, 40),
		"a": image.Rect(10, 30, 30, 40), "b": image.Rect(30, 30, 50, 40),
	})
}

func TestVerticalFlexClampedBaseline(t *testing.T) {
	_, g := lay(t, `<style>span{display:inline-block;width:20px;height:10px}</style>
	<body style="margin:0"><div style="display:flex;align-items:last baseline;writing-mode:vertical-rl;height:100px;line-height:0">
		<div id=a><span></span></div>
		<div id=b style="line-clamp:2 no-ellipsis;overflow:hidden;padding:5px"><div><span></span><br><span></span><br><span></span></div></div>
	</div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(5, 0, 25, 10), "b": image.Rect(0, 10, 50, 30),
	})
}

func TestVerticalFlexParallelBaselines(t *testing.T) {
	_, g := lay(t, `<style>span{display:inline-block;width:20px;height:10px}</style>
	<body style="margin:0"><div style="display:flex;align-items:last baseline;writing-mode:vertical-lr;height:150px;line-height:0">
		<div id=a><span></span></div>
		<div id=b style="columns:2;column-gap:0;height:100px">
			<div id=c><span></span><br><span></span></div>
			<div id=d style="break-before:column"><span></span></div>
		</div>
	</div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(20, 0, 40, 10), "b": image.Rect(0, 10, 40, 110),
		"c": image.Rect(0, 10, 40, 60), "d": image.Rect(0, 60, 20, 110),
	})
}

func TestVerticalGridFlexBaseline(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0;line-height:0;font-size:10px}
	span {display:inline-block;width:10px;height:8px}
	</style><div style="display:flex;writing-mode:vertical-rl;align-items:baseline;height:120px">
	<div id=a><span></span></div>
	<div id=grid style="display:grid;grid-template:40px 30px / 20px 30px;gap:4px;align-items:baseline">
		<div><span id=b></span></div>
		<div><span id=c style="width:20px"></span></div>
		<div><span id=d></span></div>
	</div></div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(59, 0, 69, 8), "grid": image.Rect(0, 8, 74, 62),
		"b": image.Rect(59, 8, 69, 16), "c": image.Rect(54, 32, 74, 40), "d": image.Rect(20, 8, 30, 16),
	})
}

func TestVerticalTableFlexBaseline(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0;line-height:0;font-size:10px}
	span {display:inline-block;width:10px;height:10px}
	td {padding:0;vertical-align:baseline}
	</style><div style="display:flex;writing-mode:vertical-lr;align-items:last baseline;height:120px">
	<div id=a><span></span></div>
	<table id=t style="border-spacing:0"><caption style="width:12px">A</caption>
	<tr><td><span></span></td><td><span></span></td></tr>
	<tr><td><span id=b></span></td><td><span id=c style="width:20px"></span></td></tr>
	</table></div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(27, 0, 37, 10), "t": image.Rect(0, 10, 42, 30),
		"b": image.Rect(27, 10, 37, 20), "c": image.Rect(22, 20, 42, 30),
	})
}

func TestVerticalFieldsetFlexBaseline(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0;line-height:0}span{display:inline-block;width:12px;height:10px}</style>
	<div style="display:flex;writing-mode:vertical-lr;align-items:baseline;height:100px">
	<div id=a><span></span></div>
	<fieldset style="border:4px solid;padding:3px;margin:0">
	<legend id=l><span></span></legend><span id=b></span></fieldset></div>`, 400)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(15, 0, 27, 10), "l": image.Rect(0, 17, 12, 31), "b": image.Rect(15, 17, 27, 27),
	})
}

func TestOrthogonalInlineBaseline(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;line-height:0"><div style="display:inline-block;writing-mode:vertical-rl;height:40px;width:20px">abc</div><div id=a style="display:inline-block;width:10px;height:15px"></div>`, 400)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(20, 25, 30, 40)})
}

// Min and max heights constrain the distributed sizes. Applying them to
// the auto bases first changes both free space and the shrink factors.
func TestColumnAutoBasisBeforeHeightLimits(t *testing.T) {
	_, g := lay(t, `<style>
		body {margin:0}
		section {display:flex;flex-direction:column;height:200px}
		div {flex:1 1 auto}
	</style>
	<section><div id=a style="height:30px"></div><div id=b style="height:10px;min-height:60px"></div></section>
	<section><div id=c style="height:150px;max-height:130px"></div><div id=d style="height:100px"></div></section>`, 100)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 100, 110), "b": image.Rect(0, 110, 100, 200),
		"c": image.Rect(0, 200, 100, 320), "d": image.Rect(0, 320, 100, 400),
	})
}

func TestVerticalFlexWrappedIntrinsicWidth(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0;line-height:0;font-size:10px}
	section {writing-mode:vertical-lr;width:200px;height:100px}
	span {display:inline-block;width:20px;height:15px}
	</style><section style="display:flex;flex-direction:column">
	<div id=a style="height:20px"><span></span> <span></span></div>
	</section><section><div id=b style="height:20px"><span></span> <span></span></div>
	<div style="height:0"></div><div id=c style="width:10px;height:10px"></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 40, 20), "b": image.Rect(0, 100, 40, 120),
		"c": image.Rect(40, 100, 50, 110),
	})
}

func TestFlexColumnIntrinsicMinimumOfReplacedItem(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;flex-direction:column;width:100px;height:0">
	<canvas id=a style="height:100px;min-height:min-content"></canvas></div>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 50)})
}

func TestStretchResolvesColumnPercentageBasis(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex">
	<div style="height:80px"></div><div style="display:flex;flex-direction:column;width:100px">
	<div id=a style="flex:0 0 50%"></div></div></div>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 40)})
}

func TestFlexIntrinsicHeightRestretchesItems(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0}
	section {display:flex;width:80px}
	div {width:50px}
	p {margin:0;height:20px}
	</style><section style="height:0;min-height:min-content"><div id=a><p></p></div></section>
	<section style="height:150px;max-height:max-content;flex-wrap:wrap"><div id=b><p></p></div><div id=c><p></p></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 50, 20), "b": image.Rect(0, 20, 50, 40), "c": image.Rect(0, 40, 50, 60),
	})
}

func TestFlexContentBasisOfCanvas(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:flex;flex-direction:column;width:80px;height:120px">
	<canvas width=80 height=40 id=a style="flex:0 0 content;height:10px"></canvas>
	<canvas width=80 height=40 id=b style="flex:0 0 content;height:5px;width:40px"></canvas></div>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 80, 40), "b": image.Rect(0, 40, 40, 60)})
}

func TestFlexBasisVerticalFloats(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0}
	section {display:flex;height:70px;width:70px}
	div {writing-mode:vertical-lr;flex:0 0 fit-content;min-width:0;min-height:0}
	i {float:left;width:20px;height:40px}
	</style><section><div id=a><i></i><i></i></div></section>
	<section style="flex-direction:column"><div id=b><i></i><i></i></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 40, 70), "b": image.Rect(0, 70, 70, 140)})
}

func TestWrappingColumnFitsAvailableWidth(t *testing.T) {
	_, g := lay(t, `<style>
	body {margin:0}
	section {display:inline-flex;flex-flow:column wrap;height:40px;vertical-align:top}
	div {flex:none;width:80px;height:30px}
	</style><section id=s><div></div><div id=b></div></section>`, 120)
	expect(t, g, map[string]image.Rectangle{
		"s": image.Rect(0, 0, 120, 40), "b": image.Rect(80, 0, 160, 30),
	})
}

func TestFlexInflexibleTextContributesUnwrappedWidth(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=row style="display:flex;width:min-content">
	<div style="flex:none">one two</div><div id=end style="flex:none">three four</div></div>`, 400)
	if g["end"].Bounds.Max.X != g["row"].Bounds.Max.X {
		t.Errorf("last item %v overflows row %v", g["end"].Bounds, g["row"].Bounds)
	}
}

func TestIntrinsicFlexMainContributions(t *testing.T) {
	_, g := lay(t, `<style>
	body{margin:0}
	section{display:flex;width:max-content;height:min-content}
	div{margin:2px;padding:3px}
	i{display:block;width:30px;height:20px}
	</style><section id=row>
	<div style="flex:auto;width:5px"><i></i></div>
	<div style="flex:0 1 10px"><i></i></div>
	</section><section id=col style="flex-direction:column">
	<div style="flex:auto;height:5px"><i></i></div>
	<div style="flex:0 1 10px"><i></i></div>
	</section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"row": image.Rect(0, 0, 60, 30), "col": image.Rect(0, 30, 40, 80),
	})
}

func TestFlexPercentHeightAfterWrapping(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{display:flex;flex-direction:column;min-height:80px}
 section>div{flex-grow:1}
 span{display:block;height:100%}
 </style>
 <section style="flex-wrap:wrap"><div><span id=a></span></div></section>
 <section><div style="writing-mode:vertical-rl"><span id=b></span></div></section>`, 300)
	for id, want := range map[string]int{"a": 0, "b": 80} {
		if got := g[id].Bounds.Dy(); got != want {
			t.Errorf("%s height = %d, want %d", id, got, want)
		}
	}
}

func TestVerticalFlexPercentageGaps(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{display:flex;writing-mode:vertical-lr;flex-wrap:wrap;row-gap:20%;column-gap:10%}
 i{width:50px;height:50px;flex:none}
 </style>
 <section id=row><i></i><i id=b></i></section>
 <section id=col style="flex-direction:column"><i></i><i id=d></i></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"row": image.Rect(0, 0, 100, 100), "b": image.Rect(50, 0, 100, 50),
		"col": image.Rect(0, 100, 100, 150), "d": image.Rect(50, 100, 100, 150),
	})
}

func TestVerticalFlexIntrinsicPadding(t *testing.T) {
	_, g := lay(t, `<body style="margin:0">
 <section style="writing-mode:vertical-rl;width:60px">
 <div id=flex style="display:flex">
 <div style="writing-mode:horizontal-tb;padding-right:10%">
 <div id=leaf style="width:60px;height:100px"></div>
 </div></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"flex": image.Rect(-10, 0, 60, 100), "leaf": image.Rect(-10, 0, 50, 100),
	})
}

func TestFlexTableNaturalHeight(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0} section{display:flex;flex-direction:column;width:100px;height:100px} article{display:table;width:100px} div{display:table-cell} i{display:block;height:10px}</style>
 <section><article id=a style="height:300px"><div><i></i></div></article></section>
 <section><article id=b style="min-height:30px;flex:1 0 auto"><div><i></i></div></article><aside style="flex:1 0 10px"></aside></section>
 <section><article id=c style="flex:none;flex-basis:70px"><div style="display:table-caption;height:30px"></div></article></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 100), "b": image.Rect(0, 100, 100, 150), "c": image.Rect(0, 200, 100, 300)})
}

func TestFlexTableWidths(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{display:flex;width:120px} article{display:table;table-layout:fixed;width:100%;height:10px}</style>
 <section><div><article id=a></article></div><div><article id=b></article></div></section>
 <section><div id=c style="display:table;min-width:30px"><div style="display:table-cell"><div style="width:100px;height:10px"></div></div></div><div style="flex-basis:100px;min-width:0"></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 60, 10), "b": image.Rect(60, 0, 120, 10), "c": image.Rect(0, 10, 100, 20)})
}

func TestVerticalFlexBlockMargins(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 section {writing-mode:vertical-rl;overflow:scroll}
 div {display:flex;width:30px;height:20px;margin:0 3px 0 6px}
 </style><section id=s><div id=a></div><div id=b></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"s": image.Rect(0, 0, 75, 20), "a": image.Rect(42, 0, 72, 20), "b": image.Rect(6, 0, 36, 20),
	})
}

func TestVerticalFlexFillsInlineAxis(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><section style="writing-mode:vertical-lr;width:50px;height:60px">
 <div id=f style="display:flex;overflow:scroll"><div id=a style="flex:1;width:90px"></div></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"f": image.Rect(0, 0, 90, 60), "a": image.Rect(0, 0, 90, 60)})
}

func TestScrollFlexColumnWrapThreshold(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 section {display:flex;flex-flow:column wrap;overflow:scroll;width:120px;height:100px}
 div {flex:none;width:50%;height:50px}
 </style>
 <section><div></div><div id=fit></div></section>
 <section style="height:99px"><div></div><div id=wrap></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"fit": image.Rect(0, 50, 60, 100), "wrap": image.Rect(60, 100, 120, 150)})
}

func TestFlexColumnInputMinimum(t *testing.T) {
	_, g := lay(t, `<style>
	body{margin:0}section{display:flex;flex-direction:column;height:120px;width:40px}
	i{flex:none;height:80px}input{writing-mode:vertical-lr;appearance:none;padding:0;margin:0;border:0;height:100%}
	</style><section><i></i><input id=a></section>
	<section><i></i><input id=b type=range style="height:calc(60px + 100%)"></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 80, 40, 120), "b": image.Rect(0, 200, 40, 260),
	})
}

func TestFlexVerticalItemContributions(t *testing.T) {
	_, g := lay(t, `<style>
	body{margin:0}section{display:flex;height:100px}
	section>div{writing-mode:vertical-lr;line-height:0}
	i{display:inline-block;width:50px;height:55px}
	</style>
	<section><div id=pad><div style="width:30px;padding-right:70%"></div></div></section>
	<section style="height:110px"><div id=wrap style="max-height:100px"><i></i><i></i></div></section>
	<section style="width:200px"><div style="display:grid;grid:1fr 1fr / auto;flex:1"><div id=cell></div></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"pad": image.Rect(0, 0, 100, 100), "wrap": image.Rect(0, 100, 100, 200), "cell": image.Rect(0, 210, 100, 310),
	})
}

func TestFlexVerticalIndefiniteBasis(t *testing.T) {
	_, g := lay(t, `<style>
	body{margin:0}section{display:flex;writing-mode:vertical-lr;flex-direction:column;height:40px}
	div{min-width:0;min-height:0;line-height:0}i{display:inline-block;width:20px;height:10px}
	</style>
	<section><div id=pct style="flex:.5 1 0%"><i></i></div></section>
	<section><div id=px style="flex:.5 1 0px"><i></i></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"pct": image.Rect(0, 0, 20, 40), "px": image.Rect(0, 40, 0, 80),
	})
}

func TestFlexEmptyEditingLine(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}div{display:flex;line-height:24px}section div{writing-mode:vertical-rl;height:60px}</style>
 <div id=a contenteditable></div><section><div id=b contenteditable="plaintext-only"></div><div id=c contenteditable=false></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 300, 24), "b": image.Rect(0, 24, 24, 84), "c": image.Rect(0, 84, 0, 144)})
}

func TestFlexFieldsetMinimum(t *testing.T) {
	_, g := lay(t, `<style>body,fieldset{margin:0;border:0;padding:0}fieldset{display:flex;flex-direction:column;justify-content:center;min-height:100px}i{height:40px}</style>
 <fieldset id=outer><i id=auto></i></fieldset><fieldset style="height:100px"><i id=fixed></i></fieldset>`, 300)
	expect(t, g, map[string]image.Rectangle{"outer": image.Rect(0, 0, 300, 100), "auto": image.Rect(0, 0, 300, 40), "fixed": image.Rect(0, 130, 300, 170)})
}

func TestLegacyBoxAlignment(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:-webkit-box;-webkit-box-align:end;height:90px"><i id=a style="display:block;align-self:safe center;min-height:100px;width:30px"></i></div>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, -10, 30, 90)})
}

func TestLegacyBoxInlines(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=box style="display:-webkit-box;-webkit-box-orient:vertical;width:300px;font:10px/20px sans-serif">some text <a href=x>link</a> <i id=a style="display:inline-block;width:30px;height:10px"></i><p id=b style="margin:0">after</p></div>`, 300)
	if got := g["box"].Bounds.Dy(); got != 40 || g["a"].Bounds.Min.X == 0 {
		t.Errorf("a line of text and a paragraph are %d pixels high, want 40, with the box at %v", got, g["a"].Bounds)
	}
	expect(t, g, map[string]image.Rectangle{"b": image.Rect(0, 20, 300, 40)})
}

func TestVerticalTextColumnBasis(t *testing.T) {
	_, g := lay(t, `<style>body{display:flex;flex-direction:column;height:400px}div{writing-mode:vertical-rl;flex:none}</style><div id=small style="height:min-content">word word</div><div id=large style="height:max-content">word word</div>`, 390)
	small, large := g["small"].Bounds.Dy(), g["large"].Bounds.Dy()
	if small <= 0 || large < 2*small-1 {
		t.Fatalf("min and max heights %d and %d", small, large)
	}
}
