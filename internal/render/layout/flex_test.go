package layout_test

import (
	"image"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

func TestFlexNavigation(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}ul{display:flex;padding:0;margin:0;gap:12px}li{display:none} @media only screen and (min-width:48rem){li{display:inline-flex}} li>a:link,li>a:visited{color:white;text-decoration:none}</style>
 <ul><li><a href="/go">Go</a></li><li><a href="/docs">Docs</a></li></ul>`, 1280)
	goPos, docs := l.text("Go").Bounds.Min, l.text("Docs").Bounds.Min
	if goPos.X != 0 || docs.X != 33 || goPos.Y != docs.Y {
		t.Errorf("Go at %v, Docs at %v, want x=0 and x=33 on one line", goPos, docs)
	}
	text := runs(l.List)
	if len(text) == 0 {
		t.Fatal("missing navigation text")
	}
	if text[0].Colour.R != 255 || len(l.Links) != 2 {
		t.Errorf("first text colour %v, links %d, want red channel 255 and two links", text[0].Colour, len(l.Links))
	}
}
func TestInlineFlexInText(t *testing.T) {
	l := placeWithPaint(t, `<body>Before <span style="display:inline-flex;gap:10px"><a href="/a">A</a><b>B</b></span> after`, 480)
	if l.text("B").Bounds.Min.X-l.text("A").Bounds.Max.X != 10 || l.text("Before").Bounds.Max.X > l.text("A").Bounds.Min.X || l.text("after").Bounds.Min.X < l.text("B").Bounds.Max.X || l.text("Before").Bounds.Min.Y >= l.text("B").Bounds.Max.Y || l.HitTest(l.text("A").Bounds.Min) == nil {
		t.Fatal(l, l.Links)
	}
}

func TestFlexButtonBounds(t *testing.T) {
	minAbs := func(v int) int { return max(v, -v) }
	l := placeWithPaint(t, `<style>*, :before, :after{box-sizing:border-box}body{margin:0}main{display:flex}
 a,a:hover,a:visited{max-width:180px}a:hover{max-width:10px}
 a{display:flex;width:100%;height:64px;align-items:center;justify-content:center;border:2px solid red}
 </style><main><a style="margin-right:20px" href="/a">A</a><a href="/b">B</a></main>`, 500)
	for i, name := range []string{"A", "B"} {
		v := l.line(name)
		if v.Min.Y != 20 || minAbs(v.Min.X+v.Max.X-2*(90+200*i)) > 2 || l.HitTest(v.Min) == nil {
			t.Fatal(name, l)
		}
	}
}

func TestIconFallback(t *testing.T) {
	l := build(t, `<body style="margin:0"><nav style="display:flex"><a href="/">Docs<i style="font-family:'Material Icons';font-size:24px">arrow_drop_down</i></a><span>Next</span></nav><div>arrow_drop_down</div><i style="font-family:'Material Icons'">arrow_drop_down</i>`, 390)
	r := runs(l)
	if len(r) != 5 || r[4].Text != "▾" || r[1].Text != "▾" || r[2].Bounds.Min.X > 80 || r[3].Text != "arrow_drop_down" {
		t.Fatal(r)
	}
}

func TestRoundedFlexCards(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{display:flex;height:96px}section{display:flex;flex-direction:column;height:100%;width:150px;background:white;border-radius:4px;box-shadow:0 1px 4px gray}a{margin:auto}</style><main><section><a href="/">Logo</a></section><section></section></main>`, 320)
	cards := l.all("section")
	for _, g := range cards {
		if g.Bounds.Dy() != 96 || g.Bounds.Min.Y != 0 {
			t.Fatal(g.Bounds)
		}
	}
	logo := l.line("Logo")
	if len(cards) != 2 || logo.Min.Y != 36 || l.HitTest(logo.Min) == nil {
		t.Fatal(l)
	}
}

func TestNestedHeaderStretch(t *testing.T) {
	l := placeWithPaint(t, `<style>body,ul{padding:0;margin:0}
 nav,ul,li,a{display:flex}nav{height:56px;align-items:center}
 ul{height:100%;align-items:stretch}li{padding:4px 0}
 a{align-items:center;background:teal}</style>
 <nav><ul><li><a href="/learn">Learn</a></li></ul></nav>`, 1280)
	if len(l.Links) != 1 || l.line("Learn").Min.Y != 16 || l.Links[0].Bounds != l.box("a").Bounds || l.box("a").Bounds.Dy() != 48 || l.Bounds.Dy() != 56 {
		t.Fatal(l, l.Links, l.Bounds)
	}
}

func TestHiddenAfterReservesTabWidth(t *testing.T) {
	const markup = `<style>body{margin:0}nav{display:flex;height:52px}
 a{display:flex;flex-direction:column;justify-content:center;border-bottom:3px solid transparent;box-sizing:border-box;padding-top:7px}
 a::after{content:attr(data-name);height:0;font-weight:600;visibility:hidden}
 </style><nav><a href="/go" data-name="Patterns">Go</a><span>Next</span></nav><b>Patterns</b>`
	l := placeWithPaint(t, markup, 400)
	if l.line("Next").Min.X < l.line("Patterns").Dx() || l.line("Next").Min.X > l.line("Patterns").Dx()+1 || l.line("Go").Min.Y != 16 || l.line("Patterns").Min.Y != 52 || len(l.Links) != 1 {
		t.Fatal(l, l.Links)
	}
}

func TestFlexOrderWrapAndSelf(t *testing.T) {
	l := placeWithPaint(t, `<!doctype html><style>body{margin:0}main{display:flex;flex-wrap:wrap;width:150px;gap:10px}a{width:70px;height:30px}</style>
 <main><a href="/a" style="order:1">A</a><a href="/b" style="height:60px">B</a><a href="/c" style="align-self:flex-end">C</a></main>`, 390)
	if l.line("C").Min.X != 80 || l.line("C").Min.Y != 30 || l.line("A").Min.Y != 70 || l.HitTest(l.line("C").Min) == nil {
		t.Fatal(l)
	}
}

func TestFeatureFallbackResetsFlexInheritance(t *testing.T) {
	l := place(t, `<style>
 body{margin:0;--distribution:space-between;--padding:20px}
 @supports not ((margin-trim:none) or (-moz-orient:inline)){
 *,::before,::after{--distribution:initial;--padding:0px}
 }
 main{display:flex;justify-content:var(--distribution,flex-start)}
 i{flex:0 0 1px;padding:var(--padding);height:12px;background:black}
 </style><main><i></i><span>Label</span></main>`, 300)
	if l.text("Label").Bounds.Min.X != 1 {
		t.Fatal(l)
	}
}

func TestFitContentFlexLabel(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;width:fit-content}span{display:inline-flex;gap:10px}i{width:38px}</style><main><span><b>Payment options</b><i></i></span></main>`, 420)
	if len(l.text("Payment options").Rects) != 1 {
		t.Fatal(l)
	}
}

func TestFlexSeparatorStretch(t *testing.T) {
	l := place(t, `<main style="display:flex;align-items:center"><span style="height:28px">A</span><i style="flex:0 0 1px;align-self:stretch;margin:3px 0;background:red"></i><span>B</span></main>`, 400)
	if got := l.box("i").Bounds.Size(); got != image.Pt(1, 22) {
		t.Fatal(got)
	}
}

func TestFlexRowMinHeightAlignment(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;align-items:center;min-height:100px;box-sizing:border-box;padding:10px}span{height:20px;line-height:20px}</style><main><span>center</span><span style="align-self:flex-end">bottom</span></main>`, 360)
	if l.line("center").Min.Y != 40 || l.line("bottom").Min.Y != 70 {
		t.Fatal(l)
	}
}

func TestFlexColumnPercentageHeight(t *testing.T) {
	for _, tc := range []struct{ name, header, nav, extra string }{
		{"definite height", "height:64px", "", ""},
		{"only growing row in minimum height", "min-height:64px", "flex:1 1 auto;", `<aside hidden></aside>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := place(t, `<style>body{margin:0}header{display:flex;flex-direction:column;`+tc.header+`}nav{display:flex;`+tc.nav+`height:100%;align-items:center}span{height:20px;line-height:20px}</style><header><nav><span>Payments</span></nav>`+tc.extra+`</header>`, 390)
			if got := l.line("Payments").Min.Y; got != 22 {
				t.Fatalf("Payments starts at y=%d, want 22", got)
			}
		})
	}
}

// Buttons take white-space from the toolbar, as in Chrome.
func TestFlexibleToolbarLabels(t *testing.T) {
	const src = `<!doctype html><style>body{margin:0}nav,div{display:flex;white-space:nowrap}button{flex:1 0 0px}</style><nav><div><button>One</button><button id=a>Two words here</button></div></nav>`
	height := 0
	for _, width := range []int{480, 150} {
		l := place(t, src, width)
		if lines := len(l.text("Two words here").Rects); lines != 1 {
			t.Errorf("width %d: label has %d lines, want one", width, lines)
		}
		got := l.box("#a").Bounds.Dy()
		if got <= 0 || got > 30 || height != 0 && got != height {
			t.Errorf("width %d: button height %d, want consistent height up to 30px", width, got)
		}
		height = got
	}
}

func TestLayeredNavigationFlow(t *testing.T) {
	l := place(t, `<style>@layer components{header,nav{display:flex} header{flex-flow:column}nav{flex-flow:wrap row;gap:8px}}</style><header><div>Repo</div><nav><span>Code</span><span>Issues</span></nav></header>`, 390)
	if l.text("Repo").Bounds.Min.Y >= l.text("Code").Bounds.Min.Y || l.text("Code").Bounds.Min.Y != l.text("Issues").Bounds.Min.Y || l.text("Code").Bounds.Max.X >= l.text("Issues").Bounds.Min.X {
		t.Fatal(l)
	}
}

func TestFlexIntrinsicRelativeWidth(t *testing.T) {
	l := place(t, `<nav style="display:flex"><div><button style="display:flex;width:100%"><span style="width:calc(100% - 12px)">Explore</span><span style="width:12px">+</span></button></div><div>Search</div></nav>`, 640)
	if l.text("Explore").Bounds.Max.X > l.text("+").Bounds.Min.X || l.text("+").Bounds.Max.X > l.text("Search").Bounds.Min.X {
		t.Fatal(l)
	}
}

func TestBlockPseudoReservesOneLabelWidth(t *testing.T) {
	l := place(t, `<style>nav{display:flex}span::before{display:block;content:attr(data-content);visibility:hidden;height:0}</style><nav><span data-content="Code">Code</span><b>Next</b></nav>`, 320)
	if l.text("Next").Bounds.Min.X-l.text("Code").Bounds.Max.X > 1 {
		t.Fatal(l)
	}
}

func TestWrappedLineDistribution(t *testing.T) {
	for align, want := range map[string][2]int{"space-between": {0, 76}, "center": {24, 52}, "space-evenly": {16, 60}, "space-around": {12, 64}, "end": {48, 76}} {
		l := placeWithPaint(t, `<style>body{margin:0}main{display:flex;flex-wrap:wrap;height:100px;gap:4px;align-content:`+align+`}a{width:70px}</style><main><a href="/a">A</a><a href="/b">B</a></main>`, 100)
		for i, name := range []string{"A", "B"} {
			if got := l.line(name); got.Min.Y != want[i] || l.HitTest(got.Min) == nil {
				t.Fatal(align, name, got)
			}
		}
	}
}

func TestFractionalShrink(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex}div{width:100px;flex-shrink:.25}</style><main><div>A</div><div>B</div></main>`, 120)
	if x := l.text("B").Bounds.Min.X; x != 80 {
		t.Fatal(x)
	}
}

func TestInlineFlexNavigationHeight(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}nav{display:flex;height:64px}div{height:100%}
 a{display:inline-flex;align-items:center;height:100%;min-height:44px}
 a::after{content:"";position:absolute;display:block;width:20px;height:2px;background:red;opacity:0}
 </style><nav><div><a href="/">Home</a></div></nav>`, 960)
	if l.line("Home").Min.Y+l.line("Home").Max.Y != 64 {
		t.Fatal(l)
	}
	for _, cmd := range l.Commands {
		if cmd.Colour.R == 255 && cmd.Colour.G == 0 && cmd.Colour.A != 0 {
			t.Fatal("painted transparent indicator", cmd)
		}
	}
}

func TestResponsiveHiddenNavigation(t *testing.T) {
	const page = `<style>nav{display:flex} @media(min-width:37.5rem){.sections{display:block}.toggle{display:none}}</style>
 <nav><div hidden class="sections"><a href="/home">Home</a></div><a class="toggle" href="/menu">Menu</a><a hidden href="/hidden">Hidden</a></nav>`
	for width, want := range map[int]string{390: "Menu", 960: "Home"} {
		l := build(t, page, width)
		r := runs(l)
		if len(r) != 1 || r[0].Text != want || len(l.Links) != 1 {
			t.Errorf("width %d: %v %v", width, r, l.Links)
		}
	}
}

func TestNavigationDisclosureFragment(t *testing.T) {
	const markup = `<style>ul{list-style:none}.list{display:block}.more{display:none}@media(min-width:600px){.mobile{display:none}.more{display:block}}</style>
 <nav><div id="main"><span class="mobile"><a href="#main">Menu</a></span>
 <div hidden class="list"><ul><li><a href="/home">Home</a></li></ul></div></div>
 <a class="more" href="#extra">More</a><div id="extra"><div hidden class="list"><ul><li><a href="/science">Science</a></li></ul></div></div></nav>`
	for _, tc := range []struct {
		width          int
		fragment, want string
	}{
		{960, "", "Home More"}, {960, "extra", "Home More Science"}, {390, "", "Menu"}, {390, "main", "Menu Home Science"},
	} {
		base, _ := url.Parse("https://example.org/")
		base.Fragment = tc.fragment
		page, err := html.ParseAt([]byte(markup), base)
		if err != nil {
			t.Fatal(err)
		}
		list, err := layout.Page(&page, tc.width)
		if err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, r := range runs(list) {
			labels = append(labels, r.Text)
		}
		if strings.Join(labels, " ") != tc.want || len(list.Links) != len(labels) {
			t.Errorf("%+v: %v", tc, labels)
		}
	}
}

func TestReverseFlexDirections(t *testing.T) {
	const page = `<style>body{margin:0}main{display:flex;flex-flow:column-reverse;gap:10px}
 a{display:block;width:60px;height:30px}
 @media (min-width:500px){main{flex-direction:row-reverse}}
 </style><main><a href="/a">A</a><a href="/b">B</a></main>`
	for _, tc := range []struct{ width, ax, ay, bx, by int }{
		{390, 0, 40, 0, 0}, {640, 580, 0, 510, 0},
	} {
		l := placeWithPaint(t, page, tc.width)
		if l.line("A").Min.X != tc.ax || l.line("A").Min.Y != tc.ay || l.line("B").Min.X != tc.bx || l.line("B").Min.Y != tc.by || l.HitTest(l.line("A").Min) == nil || l.HitTest(l.line("B").Min) == nil {
			t.Fatal(l, l.Links)
		}
	}
}

func TestReverseColumnSpace(t *testing.T) {
	for _, tc := range []struct {
		css  string
		a, b int
	}{
		{"", 80, 60}, {"main{justify-content:flex-end}", 20, 0}, {".a{margin-top:auto}", 80, 0},
	} {
		l := place(t, `<style>body{margin:0}main{display:flex;flex-direction:column-reverse;height:100px}div{height:20px}`+tc.css+`</style><main><div class="a">A</div><div>B</div></main>`, 390)
		if l.line("A").Min.Y != tc.a || l.line("B").Min.Y != tc.b {
			t.Fatal(tc, l)
		}
	}
}

func TestFlexColumnCrossAlignment(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{display:flex;flex-direction:column;align-items:center;padding:8px}
 div{width:98px} .end{align-self:flex-end} .left{margin-right:auto}</style>
 <main><div>Middle</div><div class="end"><a href="/story">Story</a></div><div class="left">Left</div></main>`, 164)
	if l.text("Middle").Bounds.Min.X != 33 || l.text("Story").Bounds.Min.X != 58 || l.text("Left").Bounds.Min.X != 8 || l.HitTest(l.text("Story").Bounds.Min) == nil {
		t.Fatal(l, l.Links)
	}
}

func TestResponsiveFlexBasisReset(t *testing.T) {
	for _, reset := range []string{"unset", "initial"} {
		l := place(t, `<style>body{margin:0}main{display:flex;gap:10px}aside{flex-basis:50%;flex-shrink:0}
 @media(max-width:500px){aside{width:122px;flex-basis:`+reset+`}}article{flex-grow:1}</style>
 <main><aside>A</aside><article>B</article></main>`, 370)
		if l.text("B").Bounds.Min.X != 132 {
			t.Fatal(reset, l)
		}
	}
}

func TestEmptyBlockMinWidthInFlexItem(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;width:500px;gap:10px}
 section{flex:1;min-width:0;text-align:right}aside div{min-width:100px}</style>
 <main><section>A</section><aside><div></div></aside></main>`, 520)
	if l.text("A").Bounds.Max.X != 390 {
		t.Fatal(l)
	}
}

func TestFlexItemNegativeVerticalMargins(t *testing.T) {
	l := place(t, `<style>body{margin:0}footer{display:flex;padding-top:4px}
 span{margin-top:-4px;margin-bottom:-2px;line-height:16px}</style><footer><span>Time</span></footer>After`, 390)
	if l.line("Time").Min.Y != 0 || l.line("After").Min.Y != 14 {
		t.Fatal(l)
	}
}

func TestFlexButtonWidths(t *testing.T) {
	l := place(t, `<style>body{margin:0}button{display:flex;box-sizing:border-box;background:red;border-radius:4px;border:0;padding:8px 16px;gap:8px}span{width:20px;height:22px}</style>
	<button><span></span><span></span></button><button style="width:100%"><span></span></button>`, 320)
	buttons := l.all("button")
	if len(buttons) != 2 || buttons[0].Bounds.Dx() != 80 || buttons[1].Bounds.Dx() != 320 {
		t.Fatal(l)
	}
}

func TestFlexRatioOverlayButton(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;aspect-ratio:0.8;justify-content:space-around;align-items:center}
	section{position:relative;height:100%;aspect-ratio:0.8;max-width:100%}
	button{position:absolute;display:inline-flex;width:56px;height:56px;left:calc(50% - 28px);top:calc(50% - 28px);background:red;border-radius:50%;padding:0;border:0}</style>
	<main><section><button>Play</button></section></main>`, 320)
	if got := l.box("button").Bounds; got != image.Rect(132, 172, 188, 228) {
		t.Fatal(got)
	}
}

func TestFlexLabelSpacing(t *testing.T) {
	l := place(t, `<style>body{margin:0}nav{display:flex;white-space:nowrap}</style><nav><span>i i i i i i i i i i</span><span>Next</span></nav>`, 320)
	gap := l.text("Next").Bounds.Min.X - l.text("i i i i i i i i i i").Bounds.Max.X
	if gap < -1 || gap > 1 {
		t.Fatalf("unexpected gap after nowrap label: %d", gap)
	}
}

func TestWrappingFlexChildMaximum(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;flex-wrap:wrap}section{max-width:70px}span{display:block;width:120px}</style><main><div><section><span>A</span></section></div><div>B</div></main>`, 110)
	if l.text("B").Bounds.Min.X != 70 || l.text("A").Bounds.Min.Y != l.text("B").Bounds.Min.Y {
		t.Fatal(l)
	}
}

func TestPercentageFlexBasesAndPadding(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;flex-wrap:wrap}div{flex:1 0 25%;box-sizing:border-box;padding:2%}</style><main><div>A</div><div>B</div><div>C</div><div>D</div></main>`, 402)
	if l.text("A").Bounds.Min.Y != l.text("D").Bounds.Min.Y || l.text("A").Bounds.Min.X != 8 || l.text("C").Bounds.Min.X != 209 {
		t.Fatal(l)
	}
}

func TestFlexAutoMarginAndStretch(t *testing.T) {
	l := place(t, `<style>body{margin:0;display:flex;justify-content:center}section{width:50px;margin-left:auto}</style><div style="width:40px;height:70px"></div><section><div style="height:100%;background:red">A</div></section>`, 300)
	if got := l.box("section div").Bounds; got != image.Rect(250, 0, 300, 70) {
		t.Fatal(got)
	}
}

func TestSelfScrollTimelineOnWrappingFlex(t *testing.T) {
	const markup = `<style>
 body{margin:0}
 nav{display:flex;align-items:flex-start;overflow:hidden;max-height:30px;--show:none;animation:linear reveal;animation-timeline:scroll(self)}
 @keyframes reveal {0%,to{--show:flex}}
 section{display:flex;flex-wrap:wrap;overflow:hidden;flex-grow:1}
 div{width:85px;height:30px}
 aside{display:var(--show)}
 </style><nav><section><div>A</div><div>B</div><div>C</div></section><aside>More</aside></nav>`
	for _, width := range []int{220, 320} {
		found := false
		for _, cmd := range runs(build(t, markup, width)) {
			if cmd.Text == "More" {
				found = true
			}
		}
		if found != (width == 220) {
			t.Errorf("width %d: More visible = %t", width, found)
		}
	}
}

func TestNestedFlexMinimumKeepsItemsTogether(t *testing.T) {
	list := place(t, `<style>body{margin:0}nav,aside{display:flex}nav{overflow:hidden}section{width:300px;min-width:0}aside{gap:8px}span{width:30px;height:20px;background:red}</style><nav><section></section><aside><span></span><span></span></aside></nav>`, 200)
	spans := list.all("span")
	if len(spans) != 2 || spans[0].Bounds.Min.X != 132 || spans[1].Bounds.Max.X != 200 {
		t.Fatalf("nested row: %v", spans)
	}
}

func TestWrapUsesFractionalPercentageWidths(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;flex-wrap:wrap}span{width:16.66667%}b{width:66.66666%}</style><main><span>A</span><b>B</b><span>C</span></main>`, 358)
	if l.text("A").Bounds.Min.Y != l.text("C").Bounds.Min.Y {
		t.Fatal("rounded column widths forced the last item onto a new row")
	}
}

func TestFlexShrinkIgnoresOuterEdges(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex}section{width:100%}section:nth-child(2){margin:0 15px}</style><main><section>A</section><section>B</section><section>C</section></main>`, 330)
	if l.text("B").Bounds.Min.X != 115 || l.text("C").Bounds.Min.X != 230 {
		t.Fatal(l)
	}
}

func TestFlexMaximumDoesNotGrowSiblings(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex}section{width:70%;max-width:200px}aside{width:30%;text-align:right}</style><main><section>A</section><aside>B</aside></main>`, 400)
	if l.text("B").Bounds.Max.X != 320 {
		t.Fatal(l)
	}
}

func TestFlexRowFraction(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;flex-wrap:wrap}div{width:100%;line-height:20.4px}</style><main>`+strings.Repeat("<div>A</div>", 10)+`</main><footer style="background:red;height:1px"></footer>`, 300)
	if got := l.box("footer").Bounds.Min.Y; got != 204 {
		t.Fatal(got)
	}
}

func TestFlexCenterSnapsHalfPixel(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;justify-content:center}span{width:41px}</style><main><span>X</span></main>`, 120)
	if l.text("X").Bounds.Min.X != 40 {
		t.Fatal(l)
	}
}

func TestFlexFlow(t *testing.T) {
	for _, tc := range []struct {
		css    string
		width  int
		second image.Point
	}{
		{"", 320, image.Pt(170, 0)}, {"flex-wrap:wrap", 320, image.Pt(0, 44)}, {"flex-direction:column", 500, image.Pt(0, 44)}, {"justify-content:space-between", 500, image.Pt(300, 0)},
	} {
		l := placeWithPaint(t, `<style>body{margin:0}main{display:flex;gap:20px;`+tc.css+`}a{width:200px}</style><main><a href="/a">One</a><a href="/b">Two</a></main>`, tc.width)
		if len(l.Links) != 2 || l.line("Two").Min != tc.second || l.HitTest(tc.second) == nil {
			t.Error(tc, l.Links)
		}
	}
}

func TestFlexBasisConstraints(t *testing.T) {
	for _, tc := range []struct {
		limit string
		x     int
	}{
		{"", 200}, {"min-width:240px", 240}, {"max-width:120px", 120},
	} {
		l := placeWithPaint(t, `<style>body{margin:0}main{display:flex}a{flex:1}</style><main><a href="/" style="`+tc.limit+`">Longer</a><a href="/two">B</a></main>`, 400)
		if len(l.Links) != 2 || l.text("B").Bounds.Min.X != tc.x {
			t.Fatal(tc, l.Links)
		}
	}
}
