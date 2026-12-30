package layout_test

import (
	"fmt"
	"image"
	"testing"
)

func TestGridTracks(t *testing.T) {
	for _, tc := range []struct {
		tracks   string
		width, x int
	}{
		{"3fr minmax(6.25rem, 1fr)", 820, 620},
		{"3fr minmax(6.25rem, 1fr)", 320, 220},
		{"repeat(2, minmax(0, 1fr))", 320, 170},
		{"100px 1fr", 320, 120},
		{"repeat(2,calc((100vw -\n\t62px) / 2))", 390, 184},
		{"calc(90px\t+\n10px) 1fr", 320, 120},
	} {
		l := placeWithPaint(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:`+tc.tracks+`;gap:10px 20px"><div>one<br>two</div><a href="/next">next</a><div hidden>skip</div><div>last</div></main>`, tc.width)
		if l.line("next").Min != image.Pt(tc.x, 0) || l.line("last").Min != image.Pt(0, 58) || l.HitTest(image.Pt(tc.x, 1)) == nil {
			t.Fatal(tc, l)
		}
	}
}

// Reduced from the release list on ghostlinux.dev. The longer label spans
// text nodes and an inline link, and determines the column for both rows.
func TestReleaseGrid(t *testing.T) {
	const markup = `<style>
 body{margin:0}main{max-width:640px;padding:0 24px;margin:0 auto}
 dl{display:grid;grid-template-columns:max-content auto;gap:0.25rem 1.5rem}
 dd{background:teal;margin:0}
 </style><main><dl>
 <dt>Stable (most nodes)</dt><dd>2026.12.11</dd>
 <dt>Testing (<a href="/canary">canary nodes</a>)</dt><dd>2026.12.11</dd>
 </dl></main>`
	for _, w := range []int{390, 1280} {
		l := placeWithPaint(t, markup, w)
		stable, testing, end := l.line("Stable (most nodes)"), l.line("Testing ("), l.line(")")
		boxes := l.all("dd")
		if len(boxes) != 2 || testing.Min.Y != stable.Max.Y+4 || end.Min.Y != testing.Min.Y {
			t.Fatal(w, l)
		}
		for i, y := range []int{stable.Min.Y, testing.Min.Y} {
			b := boxes[i].Bounds
			if gap := b.Min.X - end.Max.X; b.Min.Y != y || gap < 24 || gap > 25 || b.Min.X != boxes[0].Bounds.Min.X || b.Max.X != w-stable.Min.X {
				t.Fatal(w, l)
			}
		}
		link := l.line("canary nodes")
		if hit := l.HitTest(link.Min); hit == nil || hit.URL.Path != "/canary" || link.Min.Y != testing.Min.Y {
			t.Fatal(w, l.Links)
		}
	}
}

func TestAutoWrapsBesideMaxContent(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:max-content auto;gap:8px"><div>two words</div><div>three four five</div></main>`, 150)
	first, second := l.text("two words"), l.text("three four five")
	if len(first.Rects) != 1 || len(second.Rects) != 2 || second.Bounds.Min.X < first.Bounds.Max.X+8 || second.Bounds.Max.X > 150 {
		t.Fatal(l)
	}
}

// Reduced from go.dev. The last child occupies the right side of the first
// row, leaving the actions below the heading at both breakpoints.
func TestResponsiveHeroGrid(t *testing.T) {
	const markup = `<style>
	body{margin:0}main{display:grid;grid-template-columns:3fr minmax(100px,1fr);gap:8px 20px}
	.title{grid-column:1/2}.actions{grid-column:1/3;background:teal}
	.art{grid-column:2/3;grid-row:1/2}
	@media only screen and (min-width:48rem){
	main{grid-template-columns:2.5fr minmax(auto,16.25rem)}
	.actions{grid-column:1/2}.art{grid-row:1/3}
	}
	</style><main><div class="title">Title</div><a href="/start" class="actions">Start</a><div class="art">Art<br>More<br>Lines</div></main><div>After</div>`
	for _, tc := range []struct{ width, artX, actionY, actionWidth, after int }{
		{390, 290, 80, 390, 104},
		{1280, 1020, 40, 1000, 72},
	} {
		l := placeWithPaint(t, markup, tc.width)
		if l.line("Title").Min != image.Pt(0, 0) || l.line("Start").Min != image.Pt(0, tc.actionY) || l.line("Art").Min != image.Pt(tc.artX, 0) || l.line("After").Min.Y != tc.after {
			t.Fatal(tc, l)
		}
		if hit := l.HitTest(image.Pt(1, tc.actionY+1)); hit == nil || hit.URL.Path != "/start" {
			t.Fatal(tc, l.Links)
		}
		if got := l.box(".actions").Bounds.Dx(); got != tc.actionWidth {
			t.Fatalf("actions are %dpx wide, want %d", got, tc.actionWidth)
		}
	}
}

func TestGridReservesExplicitCells(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:repeat(3,100px);gap:10px"><div>auto</div><div style="grid-column:1/span 2;grid-row:1">first</div><div style="grid-column:2">next</div><div>last</div></main>`, 320)
	for name, want := range map[string]image.Point{"auto": {220, 0}, "first": {0, 0}, "next": {110, 34}, "last": {220, 34}} {
		if got := l.line(name).Min; got != want {
			t.Fatal(name, got, want)
		}
	}
}

// Go.dev's mobile logo grid uses percentages as upper bounds. Gaps still
// need to fit inside the container, unlike three fixed percentage tracks.
func TestLogoGridFitsGaps(t *testing.T) {
	for _, tc := range []struct {
		tracks string
		last   int
	}{
		{"repeat(3,minmax(0,33.333%))", 342},
		{"repeat(3,33.333%)", 368},
		{"minmax(100px,50%) minmax(0,50%) 110px", 342},
	} {
		l := place(t, `<style>body{margin:0}main{display:grid;grid-template-columns:`+tc.tracks+`;gap:13px}div{background:red;height:62px}</style><main><div></div><div></div><div></div></main>`, 342)
		if cells := l.all("div"); len(cells) != 3 || cells[2].Bounds.Max.X != tc.last {
			t.Fatal(tc, l)
		}
	}
}

// Reduced from the public LouderLogs navigation.
func TestHeaderGrid(t *testing.T) {
	const markup = `<style>
 body{margin:0;line-height:20px}
 header{display:grid;height:52px;padding:0 calc(20px + env(safe-area-inset-right)) 0 calc(20px + env(safe-area-inset-left));gap:32px;grid-template-columns:minmax(max-content,1fr) minmax(0,440px) minmax(0,1fr)}
 nav, a, aside{display:flex}
 nav{align-items:stretch;gap:32px}
 nav a{flex-direction:column;justify-content:center}
 aside{grid-column:3;align-self:center;justify-self:end;gap:10px}
 </style><header><nav><a>Brand</a><a>Events</a></nav><aside><a>Tour</a><a href="/login">Login</a></aside></header>`
	l := placeWithPaint(t, markup, 1384)
	if l.line("Brand").Min != image.Pt(20, 16) || l.line("Login").Max.X != 1364 || l.line("Login").Min.Y != 16 {
		t.Fatal(l)
	}
	if hit := l.HitTest(image.Pt(1360, 26)); hit == nil || hit.URL.Path != "/login" {
		t.Fatal(l.Links)
	}
}

func TestMaxContentMinimum(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:grid;grid-template-columns:minmax(max-content,1fr) minmax(0,440px) 60px}</style><main><div style="width:180px">one</div><div>two</div><div>three</div></main>`, 500)
	if l.text("two").Bounds.Min.X != 180 || l.text("three").Bounds.Min.X != 440 {
		t.Fatal(l)
	}
}

func TestMobileHeaderRows(t *testing.T) {
	l := place(t, `<style>
 body{margin:0;line-height:20px}
 header{display:grid;grid-template-columns:minmax(0,1fr) auto;padding:0 20px}
 header:has(.guest):has(.tab){grid-template-rows:48px 40px}
 nav:has(.tab){grid-column:1/-1;grid-row:1/-1;display:flex;flex-wrap:wrap;margin:0 -20px;padding:0 20px}
 .name{flex:0 0 100%;height:48px}
 .tab{height:40px}
 .guest{grid-row:1;grid-column:2;align-self:center}
 </style><header><nav><a class="name">Brand</a><a class="tab">Events</a></nav><div class="guest">Login</div></header><main>After</main>`, 390)
	if l.line("Brand").Min.X != 20 || l.line("Events").Min != image.Pt(20, 48) || l.line("Login").Min.Y != 14 || l.line("After").Min.Y != 88 {
		t.Fatal(l)
	}
}

func TestDenseGridAndNegativeLines(t *testing.T) {
	l := placeWithPaint(t, `<!doctype html><style>body{margin:0}main{display:grid;grid-auto-flow:dense;grid-template-columns:repeat(3,100px);gap:10px}
 .wide{grid-column:span 2}</style><main><div class="wide">A</div><div class="wide">B</div><a href="/c">C</a><div style="grid-column:-3/-1;grid-row:3">D</div></main>`, 400)
	if l.line("C").Min != image.Pt(220, 0) || l.line("B").Min.Y != 34 || l.line("D").Min != image.Pt(110, 68) || l.HitTest(image.Pt(221, 1)) == nil {
		t.Fatal(l)
	}
}
func TestIntrinsicGridTrack(t *testing.T) {
	l := place(t, `<!doctype html><body style="margin:0"><main style="display:grid;grid-template-columns:min-content 0.5fr 50px"><div>word word</div><div>A</div><div>B</div></main>`, 400)
	words, a, b := l.text("word word"), l.text("A").Bounds, l.text("B").Bounds
	if len(words.Rects) != 2 || a.Min.X != words.Bounds.Max.X || 2*b.Min.X < 349+a.Min.X || 2*b.Min.X > 351+a.Min.X {
		t.Fatal(l)
	}
}

func TestNamedAreasAcrossContents(t *testing.T) {
	const page = `<style>body{margin:0}main{padding-inline:10px;display:grid;grid-template-columns:[start a] 100px [b] minmax(0,1fr) [end];grid-template-areas:"side title" "side body"}
section{display:contents}aside{grid-area:side}header{grid-area:title}article{grid-area:body}
@media(width < calc(15rem + 10rem)){main{display:block}aside{display:none}}</style>
<main><section><header>Title</header><article>Text</article></section><aside>Sidebar</aside></main>`
	l := place(t, page, 800)
	if l.line("Title").Min.X != 110 || l.line("Text").Min.X != 110 || l.line("Sidebar").Min != image.Pt(10, 0) || l.line("Text").Min.Y <= 0 {
		t.Fatal(l)
	}
	if l := place(t, page, 390); len(l.all("aside")) != 0 || l.line("Title").Min.X != 10 {
		t.Fatal(l)
	}
}

func TestGridAutoRowCardHeights(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:grid;grid-template-columns:repeat(2,minmax(100px,50%));grid-gap:20px}section{display:flex;flex-direction:column;background:red}b{display:block;height:40px}</style><main><section><b>A</b></section><section><b>B</b><b>C</b></section></main>`, 400)
	cards := l.all("section")
	if len(cards) != 2 || cards[0].Bounds != image.Rect(0, 0, 190, 80) || cards[1].Bounds != image.Rect(210, 0, 400, 80) {
		t.Fatal(l)
	}
}

func TestAutoTrackWithPercentageFlexHeading(t *testing.T) {
	text := placeWithPaint(t, `<style>body{margin:0}main{display:grid;grid-template-columns:132px auto;gap:8px}section{display:grid}header{display:flex;width:100%}</style><main><div></div><section><header>One two three four five six seven eight nine ten</header></section></main>`, 358).text("One two three four five six seven eight nine ten")
	if len(text.Rects) < 2 || text.Bounds.Min.X < 140 || text.Bounds.Max.X > 358 {
		t.Fatal(text)
	}
}

func TestFloatedGridLabel(t *testing.T) {
	l := place(t, `<style>body{margin:0}aside{float:left;display:grid;grid-template-columns:auto auto;gap:4px;margin-right:6px}</style><aside><b>o</b><span>LIVE</span></aside>Headline`, 360)
	if l.text("Headline").Bounds.Min.X < l.text("LIVE").Bounds.Max.X+6 || l.text("Headline").Bounds.Min.Y != l.text("o").Bounds.Min.Y {
		t.Fatal(l)
	}
}

func TestGridFooterSpansBothTracks(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:grid;grid-template:min-content 1fr min-content / 120px minmax(0,1fr);column-gap:20px;grid-template-areas:"top top" "side body" "footer footer"}
 aside{grid-area:side}article{grid-area:body}footer{grid-area:footer;background:red}</style>
 <main><aside>Side</aside><article>Body</article><footer>Footer</footer></main>`, 640)
	if l.text("Body").Bounds.Min.X != 140 || l.text("Footer").Bounds.Min.X != 0 || l.text("Footer").Bounds.Min.Y <= l.text("Body").Bounds.Min.Y {
		t.Fatal(l)
	}
	if got := l.box("footer").Bounds.Dx(); got != 640 {
		t.Fatal(got)
	}
}

func TestDirectTableCells(t *testing.T) {
	l := place(t, `<body style="margin:0"><div style="display:table;inline-size:300px"><div>Field</div><div style="display:table-cell;width:1%"><div style="inline-size:50px;block-size:30px">Go</div></div></div>`, 390)
	if l.line("Go").Min != image.Pt(250, 0) {
		t.Fatal(l)
	}
}

func TestGridImplicitRowPattern(t *testing.T) {
	for _, tc := range []struct {
		css string
		y   []int
	}{
		{"grid-template-rows:repeat(2,30px);grid-auto-rows:40px 50px", []int{0, 32, 64, 106, 158, 200}},
		{"grid-auto-rows:minmax(40px,auto)", []int{0, 42, 84, 126, 168, 210}},
		{"height:280px;grid-auto-rows:1fr 2fr", []int{0, 32, 94, 126, 188, 220}},
	} {
		l := placeWithPaint(t, `<style>body{margin:0}main{display:grid;gap:2px;`+tc.css+`}</style><main><div>A</div><div>B</div><div>C</div><div>D</div><div>E</div><a href="/f">F</a></main>`, 200)
		for j, y := range tc.y {
			if got := l.line(string(rune('A' + j))); got.Min.Y != y {
				t.Fatal(tc.css, j, got, y)
			}
		}
		if l.HitTest(l.line("F").Min) == nil {
			t.Fatal("missing link")
		}
	}
}

func TestGridAutoHeightFraction(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-auto-rows:1fr"><div>A</div><div>B<br>C</div><div>D</div></main>`, 200)
	if l.line("B").Min.Y != 48 || l.line("D").Min.Y != 96 {
		t.Fatal(l)
	}
}

// W3C member cards switch from one to several columns within the content box.
func TestGridResponsiveRepeat(t *testing.T) {
	for _, tc := range []struct {
		mode        string
		width, x, y int
	}{
		{"auto-fill", 600, 190, 0}, {"auto-fit", 600, 285, 0}, {"auto-fill", 390, 0, 190}, {"auto-fit", 410, 190, 0},
	} {
		l := placeWithPaint(t, `<style>body{margin:0}main{margin:0 25px;display:grid;grid-template-columns:repeat(`+tc.mode+`, minmax(170px, 1fr));grid-auto-rows:minmax(170px,auto);gap:20px}</style><main><div>A</div><a href="/b">B</a></main>`, tc.width)
		want := image.Pt(tc.x+25, tc.y)
		if l.line("B").Min != want || l.HitTest(want) == nil {
			t.Fatal(tc, l.line("B"))
		}
	}
}

func TestGridMinimumAlignsCardContents(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{display:grid;grid-auto-rows:minmax(80px,auto)}section{display:flex;align-items:center;background:white}</style><main><section><a href="/member">Member</a></section><section><div>A<br>B<br>C<br>D</div></section><section>Last</section></main>`, 300)
	if l.line("Member").Min.Y != 28 || l.line("Last").Min.Y != 204 || l.HitTest(l.line("Member").Min) == nil {
		t.Fatal(l)
	}
}

func TestMixedAutoRepeat(t *testing.T) {
	for _, tc := range []struct {
		mode         string
		middle, last int
	}{
		{"auto-fill", 227, 460}, {"auto-fit", 110, 460},
	} {
		// 100px prefix, three repeated columns at 106-107px, 40px suffix.
		l := placeWithPaint(t, `<style>body{margin:0}main{display:grid;grid-template-columns:100px repeat(`+tc.mode+`,minmax(100px,1fr)) 40px;gap:10px}</style><main><div>A</div><a href="/b" style="grid-column:3">B</a><div style="grid-column:-2">C</div></main>`, 500)
		if l.text("B").Bounds.Min.X != tc.middle || l.text("C").Bounds.Min.X != tc.last || l.HitTest(l.text("B").Bounds.Min) == nil {
			t.Fatal(tc, l.text("B").Bounds, l.text("C").Bounds)
		}
	}
}

func TestGridRepeatGroup(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:repeat(auto-fill,40px 60px);gap:10px"><div>A</div><div>B</div><div>C</div><div>D</div><div>E</div></main>`, 230)
	if l.line("C").Min.X != 120 || l.line("D").Min.X != 170 || l.line("E").Min.Y != 34 {
		t.Fatal(l)
	}
}

func TestGridFitContentAndAutoColumns(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:fit-content(80px);grid-auto-columns:30px 50px;gap:10px"><div>Words which wrap</div><div style="grid-column:4">D</div></main>`, 400)
	if l.text("D").Bounds.Min.X != 190 || len(l.text("Words which wrap").Rects) < 2 {
		t.Fatal(l)
	}
}

func TestGridFractionalRowsFreezeMinimum(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;height:140px;row-gap:10px;grid-template-rows:minmax(75px,1fr) 2fr"><div>A</div><div style="align-self:end">B</div></main><div>C</div>`, 300)
	if l.line("B").Max.Y != 140 || l.line("C").Min.Y != 140 {
		t.Fatal(l)
	}
}

func TestGridSpanningIntrinsicWidth(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:40px max-content 1fr;gap:10px"><div style="grid-column:span 2">SpanningLabel</div><div>After</div></main>`, 400)
	if d := l.text("After").Bounds.Min.X - l.text("SpanningLabel").Bounds.Max.X; d < 10 || d > 11 {
		t.Fatal(d, l)
	}
}

func TestColumnFlowGrid(t *testing.T) {
	l := placeWithPaint(t, `<body style="margin:0"><main style="display:grid;grid-template-rows:32px 42px;grid-auto-columns:80px 60px;grid-auto-flow:column dense;gap:4px"><div>A</div><div>B</div><div>C</div><a href="/d">D</a><div>E</div></main>`, 400)
	for j, want := range []image.Point{{0, 0}, {0, 36}, {84, 0}, {84, 36}, {148, 0}} {
		if got := l.line(string(rune('A' + j))).Min; got != want {
			t.Fatal(j, got, want)
		}
	}
	if l.HitTest(image.Pt(86, 38)) == nil {
		t.Fatal(l.Links)
	}
}

func TestNamedGridLines(t *testing.T) {
	l := place(t, `<body style="margin:0"><main style="display:grid;grid-template-columns:[start] 70px [detail content] 1fr [last];grid-template-rows:[head] 40px [body] auto;gap:6px"><div style="grid-column:start / last">Header</div><div style="grid-row-start:body;grid-column-start:content">Detail</div><div style="grid-column:start / detail;grid-row:body">Label</div></main>`, 360)
	if l.line("Detail").Min != image.Pt(76, 46) || l.line("Label").Min != image.Pt(0, 46) {
		t.Fatal(l)
	}
}

func TestGridContentAlignment(t *testing.T) {
	l := placeWithPaint(t, `<body style="margin:0"><main style="display:grid;height:160px;grid-template:40px 40px / 50px 50px;justify-content:space-between;align-content:center"><div>A</div><a href="/b">B</a><div style="grid-column:span 2;text-align:right">C</div></main>`, 300)
	if l.line("A").Min.Y != 40 || l.line("B").Min != image.Pt(250, 40) || l.line("C").Max.X < 299 || l.line("C").Min.Y != 80 || l.HitTest(image.Pt(252, 45)) == nil {
		t.Fatal(l)
	}
}

func TestImplicitNamedGridArea(t *testing.T) {
	l := place(t, `<style>body{margin:0}
	main{display:grid;grid-template-columns:40px [content-start] repeat(3,80px) [content-end] 40px}
	article{grid-column:content;display:flex;justify-content:end}
	</style><main><article><div style="width:40px">lead</div></article></main>`, 320)
	if l.text("lead").Bounds.Min.X != 240 {
		t.Fatal(l)
	}
}

func TestCompactGridArea(t *testing.T) {
	l := place(t, `<style>body{margin:0}
	main{display:grid;grid-template-columns:minmax(0,1fr)max(100px,25%);gap:20px}
	article{--text:120px;display:grid;grid-template-columns:var(--text)minmax(0,1fr)}
	header{grid-area:1/1/auto/-1}section{grid-area:2/2}
	aside{grid-column:1;grid-area:1/2/span 100}
	</style><main><article><header>title</header><section>photo</section></article><aside>side</aside></main>`, 600)
	if l.line("title").Min.X != 0 || l.line("photo").Min.X != 120 || l.line("side").Min != image.Pt(450, 0) {
		t.Fatal(l)
	}
}

func TestFractionalTrackMinimum(t *testing.T) {
	for _, tc := range []struct {
		track string
		x     int
	}{
		{"1fr", 200}, {"minmax(0,1fr)", 150},
	} {
		l := place(t, `<style>body{margin:0}main{display:grid;grid-template-columns:`+tc.track+` 1fr}</style>
		<main><section><div style="width:200px">first</div></section><section>next</section></main>`, 300)
		if l.text("next").Bounds.Min.X != tc.x {
			t.Fatal(tc.track, l)
		}
	}
}

// The Guardian puts controls above a story and a heading beside it.
// The two spans share the middle track. Chrome sizes these rows to 8, 192, 8.
func TestGridSpanningItemsShareAutoRow(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{display:grid;grid-template-columns:100px 100px;grid-template-rows:auto auto auto}
 aside{grid-row:1/3;grid-column:1;height:42px}header{grid-column:2;grid-row:1;height:8px}
 article{grid-column:2;grid-row:2/4;height:200px}footer{grid-column:1;grid-row:3;height:8px}</style>
 <main><aside>Title</aside><article><a href="/story">Story</a></article><header></header><footer></footer></main>After`, 320)
	if l.line("Story").Min.Y != 8 || l.line("After").Min.Y != 208 || l.HitTest(l.line("Story").Min) == nil {
		t.Fatal(l, l.Links)
	}
}

func TestGridStretchesColumn(t *testing.T) {
	const start = `<style>body{margin:0}main{display:grid;grid-template-columns:100px 100px}
 aside{height:160px}article{display:flex;flex-direction:column}div,a{height:30px}`
	const story = `<a href="/story">Story</a>`
	for _, tc := range []struct {
		name, css, body string
		label           bool
	}{
		{"full height through contents", `section{display:contents}article{height:100%;min-height:100px;justify-content:space-between;background:red}`, `<header><section><article><div>Label</div>` + story + `</article></section></header>`, true},
		{"end aligned", `article{justify-content:flex-end}`, `<article>` + story + `</article>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := placeWithPaint(t, start+tc.css+`</style><main><aside></aside>`+tc.body+`</main>`, 320)
			if got := l.box("article").Bounds.Dy(); got != 160 {
				t.Fatalf("article height %d, want 160", got)
			}
			if tc.label && l.line("Label").Min.Y != 0 {
				t.Errorf("label position %v", l.line("Label"))
			}
			pos := l.line("Story").Min
			if pos.Y != 130 || l.HitTest(pos) == nil {
				t.Errorf("story at %v, links %v", pos, l.Links)
			}
		})
	}
}

func TestNamedGridAutomaticColumns(t *testing.T) {
	// With no explicit track sizes both columns are auto. The clipped
	// column can shrink below its content, leaving 100px for the first.
	l := place(t, `<body style="margin:0"><main style='display:grid;grid-template-areas:"copy art"'><div style="grid-area:copy"><div style="width:100px">one</div></div><div style="grid-area:art;overflow:hidden"><div style="width:300px">two</div></div></main>`, 160)
	if l.text("two").Bounds.Min.X != 100 {
		t.Fatal(l)
	}
}

// Panels that open with a transition from 0fr to 1fr stay closed until then.
func TestGridZeroFraction(t *testing.T) {
	const page = `<body style="margin:0"><div style="display:grid;grid-template-rows:%s"><div style="%s">A<br>B</div></div><p style="margin:0">C`
	for _, tc := range []struct {
		rows, item string
		y          int
	}{
		{"0fr", "overflow:hidden", 0}, {"0fr", "min-height:0", 0}, {"0fr", "", 48}, {"1fr", "overflow:hidden", 48},
		{"0fr 1fr", "overflow:hidden", 48}, {"minmax(30px,0fr)", "overflow:hidden", 30},
		{"auto;max-height:10px", "min-height:0", 10}, // the row is still as tall as its content
	} {
		if l := place(t, fmt.Sprintf(page, tc.rows, tc.item), 200); l.line("C").Min.Y != tc.y {
			t.Error(tc, l.line("C"))
		}
	}
}
