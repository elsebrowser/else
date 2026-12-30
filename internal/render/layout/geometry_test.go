package layout_test

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/layout"
)

// measure lays out a page and returns its element boxes by id.
func measure(t *testing.T, markup string, width int) map[string]layout.Geometry {
	t.Helper()
	page, err := html.Parse([]byte(markup))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(width, 800)
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]layout.Geometry{}
	for n, g := range boxes {
		if id, ok := state.Attr(n, "id"); ok {
			result[id] = g
		}
	}
	return result
}

func TestCollapsedMarginScrollHeight(t *testing.T) {
	g := measure(t, `<!doctype html><div id="parent"><div style="height:20px;margin:20px"></div></div>`, 400)["parent"]
	if g.Scroll.Y != 20 || g.Inside.Y != 20 {
		t.Fatalf("collapsed margin enlarged scroll area: %v inside %v", g.Scroll, g.Inside)
	}
}

func TestMarginCollapse(t *testing.T) {
	const reset = `<body style="margin:0;font-size:16px">`
	for _, test := range []struct {
		name, markup string
		want         image.Rectangle
	}{
		{"body and heading", `<h1 id=a style="height:30px">x</h1>`, image.Rect(8, 21, 392, 51)},
		{"body with overflow", `<body style="overflow:auto"><p id=a style="height:30px">x</p>`, image.Rect(8, 16, 392, 46)},
		{"after a fixed height", reset + `<p style="height:20px"></p><p id=a style="height:30px">x</p>`, image.Rect(0, 52, 400, 82)},
		{"through an empty box", reset + `<div style="margin:20px 0"></div><p id=a style="height:30px">x</p>`, image.Rect(0, 20, 400, 50)},
		{"through an empty painted box", reset + `<div style="margin:20px 0;background:red"></div><p id=a style="height:30px">x</p>`, image.Rect(0, 20, 400, 50)},
		{"box of an unpainted parent", reset + `<div id=a><p style="margin:30px 0;height:10px">x</p></div>`, image.Rect(0, 30, 400, 40)},
		{"box of the body", `<body id=a style="margin:8px"><p style="margin:30px 0;height:10px">x</p>`, image.Rect(8, 30, 392, 40)},
		{"after a fixed height parent", reset + `<div style="height:100px"><p style="margin:30px 0 0">x</p></div><div id=a style="height:5px"></div>`, image.Rect(0, 130, 400, 135)},
		{"contained by a table", reset + `<div id=a><div style="display:table"><div style="display:table-row;margin-top:50px"><div style="display:table-cell;height:10px"></div></div></div></div>`, image.Rect(0, 0, 400, 10)},
		{"contained by a formatting context", reset + `<div id=a style="display:flow-root"><div style="margin:20px 0"></div></div>`, image.Rect(0, 0, 400, 20)},
	} {
		if got := measure(t, test.markup, 400)["a"].Bounds; got != test.want {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

// Percentage edges use the width of the containing block, however wide the
// box itself turns out to be.
func TestPercentageEdges(t *testing.T) {
	const reset = `<style>body{margin:0}#a{padding:10% 5%;margin-left:10%;width:50px;height:10px}</style>`
	for _, markup := range []string{
		`<div id=a></div>`,
		`<div style="display:flex"><div id=a></div></div>`,
		`<div style="display:grid"><div id=a></div></div>`,
		`<div id=a style="float:left"></div>`,
		`<div id=a style="position:absolute;top:0;left:0"></div>`,
		`<div style="line-height:0"><div id=a style="display:inline-block"></div></div>`,
	} {
		got := measure(t, reset+markup, 400)["a"]
		if got.Bounds.Min.X != 40 || got.Bounds.Dy() != 90 {
			t.Errorf("%s: got %v", markup, got.Bounds)
		}
	}
}

func TestMeasureBoxes(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div id="box" style="position:relative;left:10px;width:100px;height:50px;padding:5px;border:2px solid;overflow:hidden"><div id="child" style="width:200px;height:100px"></div></div><div hidden id="gone"></div><div style="width:60px"><span id="wrap">one two three four</span></div><div id="fixed" style="position:fixed;bottom:3px;left:2px;width:50px;height:20px"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(390, 600)
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		id, _ := state.Attr(n, "id")
		g, ok := boxes[n]
		switch id {
		case "box":
			if g.Bounds != image.Rect(10, 0, 124, 64) || g.Client.Size() != image.Pt(110, 60) || g.Scroll != image.Pt(210, 110) {
				t.Error(id, g)
			}
		case "child":
			if g.Bounds != image.Rect(17, 7, 217, 107) || g.OffsetParent != n.Parent {
				t.Error(id, g)
			}
		case "fixed":
			if g.Bounds != image.Rect(2, 577, 52, 597) || g.OffsetParent != nil {
				t.Error(id, g)
			}
		case "gone":
			if ok {
				t.Error("hidden box")
			}
		case "wrap":
			if len(g.Rects) < 2 || g.Bounds.Dy() <= g.Rects[0].Dy() {
				t.Error(id, g)
			}
		}
	}
}

func TestMeasureOverflowAndPlacement(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div style="display:flex;justify-content:center"><div id="item" style="width:100px;height:20px"></div></div><pre style="width:40px;overflow:auto">abcdefghijklmno</pre>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(400, 500)
	if err != nil {
		t.Fatal(err)
	}
	for n, g := range boxes {
		if n.Data == "pre" && g.Scroll.X <= g.Client.Dx() {
			t.Fatal(g)
		}
		if id, _ := state.Attr(n, "id"); id == "item" && g.Bounds.Min.X != 150 {
			t.Fatal(g)
		}
	}
}

func TestButtonDefaultBoxSizing(t *testing.T) {
	page, err := html.Parse([]byte(`<style>body{margin:0}button{display:block;width:61px;height:61px;border:0;padding:20px}</style>
 <button>Go</button><button style="box-sizing:content-box">Go</button>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(390, 600)
	if err != nil {
		t.Fatal(err)
	}
	buttons := selector.QueryAll(page.DOM, "button")
	for i, want := range []int{61, 101} {
		if got := boxes[buttons[i]].Bounds.Size(); got != image.Pt(want, want) {
			t.Errorf("button %d size %v, want %d square", i, got, want)
		}
	}
}

func TestBlockBottomMarginInsideBorder(t *testing.T) {
	page, err := html.Parse([]byte(`<style>body{margin:0}section{border-bottom:10px solid transparent}
 div{height:50px;margin-bottom:-10px}main{height:20px}</style>
 <section><div></div></section><main></main>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(390, 600)
	if err != nil {
		t.Fatal(err)
	}
	if y := boxes[selector.QueryAll(page.DOM, "main")[0]].Bounds.Min.Y; y != 50 {
		t.Fatalf("following block starts at %d, want 50", y)
	}
}

// Intrinsic sizes include an item's margins, padding and border across
// different formatting contexts.
func TestIntrinsicOuterSizes(t *testing.T) {
	// Spaces between floats collapse, a table keeps the width of its columns
	// and an automatic repeat counts once until its grid has a width.
	for _, test := range []struct {
		markup string
		want   int
	}{
		{`<div style="float:left;width:50px"></div> <div style="float:left;width:50px"></div>`, 100},
		{`<div style="display:table;max-width:30px"><div style="width:60px"></div></div>`, 60},
		{`<div style="display:grid;grid-template-columns:repeat(auto-fill,50px)"><div></div><div></div></div>`, 50},
	} {
		if got := measure(t, `<body style="margin:0"><div id=a style="float:left">`+test.markup+`</div>`, 400)["a"].Bounds.Dx(); got != test.want {
			t.Errorf("%s: width %d, want %d", test.markup, got, test.want)
		}
	}
	const item = `<div style="width:50px;padding:0 5px;border:1px solid;margin:0 7px;height:10px"></div>`
	for _, markup := range []string{
		item,
		`<div style="display:flex">` + item + `</div>`,
		`<div style="display:grid">` + item + `</div>`,
		`<div><div>` + item + `</div></div>`,
		`<div style="display:table"><div style="display:table-cell">` + item + `</div></div>`,
		`<div style="display:grid;grid-template-columns:auto auto"><div style="width:30px;height:10px"></div><div style="width:46px;height:10px"></div></div>`,
	} {
		for _, outer := range []string{"float:left", "display:inline-block", "display:inline-flex", "position:absolute", "width:fit-content"} {
			if got := measure(t, `<body style="margin:0"><div id=a style="`+outer+`">`+markup+`</div>`, 400)["a"].Bounds.Dx(); got != 76 {
				t.Errorf("%s around %s: width %d, want 76", outer, markup, got)
			}
		}
	}
}

// A side border does not separate a box from its first child's margin.
func TestMarginCollapseThroughSideBorder(t *testing.T) {
	g := measure(t, `<body style="margin:0"><div id=a style="border-left:2px solid"><p id=b style="margin:20px 0">Text`, 200)
	if g["a"].Bounds.Min.Y != 20 || g["b"].Bounds.Min.Y != 20 {
		t.Errorf("box %v, paragraph %v", g["a"].Bounds, g["b"].Bounds)
	}
}

// Hidden content has the size it would have if it were visible.
func TestMeasureHiddenInlines(t *testing.T) {
	const markup = `<p>a <span id=block style="display:inline-block;VIS;width:50px;height:30px">x</span></p>
		<p>a <span id=text style="VIS">some text</span></p> <p>a <img id=image width=40 height=30 style="VIS"></p>
		<p>a <button id=button style="VIS">Go</button></p>
		<p>a <span id=around style="display:inline-block;VIS"><b id=inner style="visibility:visible">x</b></span></p>`
	want := measure(t, strings.ReplaceAll(markup, "VIS", "color:red"), 600)
	for _, hide := range []string{"visibility:hidden", "visibility:collapse"} {
		got := measure(t, strings.ReplaceAll(markup, "VIS", hide), 600)
		for id, g := range want {
			if g.Bounds.Empty() || got[id].Bounds.Size() != g.Bounds.Size() {
				t.Errorf("%s: %s measures %v, want %v", hide, id, got[id].Bounds.Size(), g.Bounds.Size())
			}
		}
	}
}

func TestMeasureUsesViewportStylesForOffsets(t *testing.T) {
	boxes := measure(t, `<style>@media (min-height: 750px) { #outer { position: relative } }</style>
		<div id=outer style="margin-left:40px"><div id=inner style="margin-left:10px">text</div></div>`, 400)
	if got := boxes["inner"].Offset.X; got != 10 {
		t.Fatalf("offset from positioned ancestor = %d, want 10", got)
	}
}

func BenchmarkMeasure(b *testing.B) {
	page, err := html.Parse([]byte(strings.Repeat(`<div style="overflow:auto"><span>some words here</span> and some more</div>`, 200)))
	if err != nil {
		b.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.Measure(400, 800); err != nil {
			b.Fatal(err)
		}
	}
}

func TestNegativeTopMarginInFlowAndFlex(t *testing.T) {
	for _, display := range []string{"block", "flex", "grid"} {
		l := placeWithPaint(t, `<style>body{margin:0}main{padding-top:10px;display:`+display+`}div{margin-top:-4px;line-height:14px}</style><main><div>Text</div></main>`, 320)
		if l.line("Text").Min.Y != 6 || l.Bounds.Dy() != 20 {
			t.Fatal(display, l, l.Bounds)
		}
	}
}

func TestTopMargins(t *testing.T) {
	const box = `<div style="width:10px;height:10px;background:red"></div>`
	for source, want := range map[string]int{
		box:                                   8, // the page's own margin
		`<p style="margin:0">` + box:          8,
		`<div style="margin-top:20px">` + box: 20, // shared with the page
		`<style>body{margin:0}</style><p>a</p>` + box:         16 + 24 + 16,
		`<div style="height:50px"></div>` + box:               58, // the margin above it is spent
		`<div style="min-height:50px"></div>` + box:           58,
		`<div style="height:0"></div>` + box:                  8,
		`<div style="background:blue"></div>` + box:           8, // margins meet through an empty box
		`<div style="display:flow-root"><p>a</p></div>` + box: 8 + 16 + 24 + 16,
	} {
		l := build(t, `<!doctype html>`+source, 390)
		for _, cmd := range l.Commands {
			if got := cmd.Bounds.Min.Y; cmd.Text == "" && cmd.Colour.R == 255 && cmd.Colour.G == 0 && got != want {
				t.Errorf("%s: %d, want %d", source, got, want)
			}
		}
	}
}

func TestBoxGeometry(t *testing.T) {
	for _, tc := range []struct {
		css  string
		box  image.Rectangle
		text image.Point
	}{
		{"width:50%;margin:auto;padding:10px 20px;border:2px solid", image.Rect(78, 0, 322, 48), image.Pt(100, 12)},
		{"box-sizing:border-box;width:50%;margin:auto;padding:10px 20px;border:2px solid", image.Rect(100, 0, 300, 48), image.Pt(122, 12)},
		{"width:100px;margin:4px 0 0 auto;padding:1px 2px 3px 4px", image.Rect(294, 4, 400, 32), image.Pt(298, 5)},
	} {
		l := place(t, `<body style="margin:0"><div style="background:red;`+tc.css+`">word</div>`, 400)
		if l.box("div").Bounds != tc.box || l.line("word").Min != tc.text {
			t.Errorf("%s: %v %v", tc.css, l.box("div").Bounds, l.line("word"))
		}
	}
}

func TestSplitInlineContainingBlock(t *testing.T) {
	g := measure(t, `<!doctype html><body style="margin:0">before <span id=cb style="position:relative">start<div id=middle style="width:10px;height:10px"></div><div id=cover style="position:absolute;inset:0"></div>the long end of the span</span>`, 500)
	parts := g["cb"].Rects
	if len(parts) != 3 || parts[1] != g["middle"].Bounds || g["cover"].Bounds != (image.Rectangle{Min: parts[0].Min, Max: parts[2].Max}) {
		t.Errorf("inline parts %v, cover %v", parts, g["cover"].Bounds)
	}
}

func TestTimelineGeometry(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div style="height:200px;overflow:hidden"><section style="height:100px;margin:800px 0;transform:translateX(40px)"><p style="margin:0;height:100px"></p></section></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	boxes, err := p.Measure(400, 500)
	if err != nil {
		t.Fatal(err)
	}
	for n, g := range boxes {
		if n.Data == "div" && g.Scroll.Y != 1700 {
			t.Fatalf("scroll height %d", g.Scroll.Y)
		}
		if n.Data == "p" && (g.TimelineBounds().Min.X != 0 || g.Bounds.Min.X != 40) {
			t.Fatalf("flow %v, visual %v", g.TimelineBounds(), g.Bounds)
		}
	}
}

// Offsets are of the layout, so moving a box or what it is in leaves them alone.
func TestOffsetsIgnoreTransforms(t *testing.T) {
	page := `<!doctype html><body style="margin:8px"><div id=out style="%s"><div id=in style="height:20px;%[1]s">a <span id=inline>b</span> <b id=block style="display:inline-block;width:9px">c</b></div></div>`
	still, moved := measure(t, fmt.Sprintf(page, "position:relative"), 300), measure(t, fmt.Sprintf(page, "transform:translate(40px,30px)"), 300)
	for _, id := range []string{"out", "in", "inline", "block"} {
		if still[id].Offset != moved[id].Offset {
			t.Errorf("%s: offset %v, and %v when moved", id, still[id].Offset, moved[id].Offset)
		}
	}
	if by := moved["in"].Bounds.Min.Sub(still["in"].Bounds.Min); by != image.Pt(80, 60) {
		t.Errorf("moved by %v", by)
	}
}

func TestFlexUsedAutoMargins(t *testing.T) {
	g := measure(t, `<style>
 section { display:flex;width:100px;height:60px }
 div { margin:auto;width:30px;height:20px }
 </style>
 <section><div id=row></div></section>
 <section style="writing-mode:vertical-rl"><div id=vertical></div></section>
 <section><div id=first></div><div id=second></div></section>`, 300)
	for id, x := range map[string]int{"row": 35, "vertical": 35, "first": 10, "second": 10} {
		if got, want := g[id].Margin, [4]int{20, x, 20, x}; got != want {
			t.Errorf("%s margins = %v, want %v", id, got, want)
		}
	}
}

func TestFractionalOffsetSize(t *testing.T) {
	g := measure(t, `<body style="margin:0"><div style="width:25px;writing-mode:vertical-rl"><div id=a style="width:50%;height:12.5px"></div></div>`, 300)
	if got, want := g["a"].Size, image.Pt(13, 13); got != want {
		t.Errorf("size = %v, want %v", got, want)
	}
}

func TestVerticalScrollRangeInsideBorders(t *testing.T) {
	g := measure(t, `<style>
 section {writing-mode:vertical-rl;direction:rtl;width:40px;max-height:100px;white-space:nowrap;overflow:scroll;border:2px solid}
 i {display:inline-flex;width:40px;height:60px}
 </style><section id=s><i></i><i></i></section>`, 300)
	if got, want := g["s"].Scroll, image.Pt(40, 120); got != want {
		t.Errorf("scroll size = %v, want %v", got, want)
	}
}

func TestClipMarginScrollExtent(t *testing.T) {
	boxes := measure(t, `<div id=parent style="width:100px"><div id=clip style="width:100px;overflow:clip;border:2px solid;overflow-clip-margin:3px"><div style="width:200px;height:10px"></div></div></div>`, 400)
	if got := boxes["parent"].Scroll.X; got != 105 {
		t.Errorf("parent scroll width %d, want 105", got)
	}
	if got := boxes["clip"].Scroll.X; got != 200 {
		t.Errorf("own scroll width %d, want 200", got)
	}
}

// What is wholly on the side of a box that can't be scrolled to adds nothing
// to how far it scrolls, even the other way.
func TestScrollIgnoresUnreachable(t *testing.T) {
	boxes := measure(t, `<style>section{position:relative;width:200px;height:200px;overflow:auto}section div{position:absolute;width:1000px;height:1000px}</style>
 <section id=above><div style="top:-1000px"></div></section><section id=before dir=rtl><div style="right:-1000px"></div></section><section id=partly><div style="top:-999px"></div></section>`, 400)
	for id, want := range map[string]image.Point{"above": {X: 200, Y: 200}, "before": {X: 200, Y: 200}, "partly": {X: 1000, Y: 200}} {
		if got := boxes[id].Scroll; got != want {
			t.Errorf("%s: scroll size %v, want %v", id, got, want)
		}
	}
}

func TestPaintContainmentClipMargin(t *testing.T) {
	boxes := measure(t, `<style>section{overflow:auto;width:100px}section div{width:100px;height:20px;contain:paint}p{margin:0;width:200px;height:10px}</style>
 <section id=margin><div style="overflow-clip-margin:10px"><p></p></div></section><section id=none><div><p></p></div></section>`, 400)
	if margin, none := boxes["margin"].Scroll.X, boxes["none"].Scroll.X; margin != 110 || none != 100 {
		t.Errorf("scroll widths are %d and %d, want 110 and 100", margin, none)
	}
}

func TestInlineFractionalRect(t *testing.T) {
	boxes := measure(t, `<!doctype html><body style="margin:0"><span id=a style="margin-left:10.25px;padding-right:5.5px"></span><div><span id=b>abc<br>def</span></div>`, 320)
	if a := boxes["a"]; float64(a.Bounds.Min.X)+a.Fraction[0] != 10.25 || a.ExactSize[0] != 5.5 {
		t.Errorf("single inline bounds %v, offset %v, size %v", a.Bounds, a.Fraction, a.ExactSize)
	}
	if b := boxes["b"]; len(b.Rects) != 2 || b.ExactSize != [2]float64{} {
		t.Errorf("wrapped inline rects %v, size %v", b.Rects, b.ExactSize)
	}
}

func TestReuseMeasurementGeometry(t *testing.T) {
	var scratch box.StyleBuffer
	measurePage := func(width int) layout.Geometry {
		t.Helper()
		page, err := html.Parse([]byte(fmt.Sprintf(`<!doctype html><div style="width:%dpx;height:30px">text</div>`, width)))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.Reuse(&scratch)
		boxes, err := p.Measure(400, 300)
		if err != nil {
			t.Fatal(err)
		}
		return boxes[page.DOM.LastChild.LastChild.FirstChild]
	}
	first := measurePage(70)
	second := measurePage(120)
	if first.Size.X != 70 || second.Size.X != 120 || len(first.Rects) != 1 || first.Rects[0].Dx() != 70 {
		t.Fatalf("geometry after reuse: %v and %v", first, second)
	}
}
