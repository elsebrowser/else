package layout_test

import (
	"fmt"
	"image"
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	dom "golang.org/x/net/html"
)

func TestFixedViewport(t *testing.T) {
	page, err := html.ParseAt([]byte(`<body style="margin:0"><div style="height:2000px">Article</div>
 <div style="position:fixed;bottom:10px;left:0;width:300px;height:60px;background:red">Footer<a href="/link" style="position:absolute;top:5px;left:100px;width:80px">Link</a></div>
 <div style="position:absolute;top:600px">Normal</div>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	for _, height := range []int{300, 600} {
		doc, err := p.LayoutViewport(390, height, 1.25)
		if err != nil {
			t.Fatal(err)
		}
		fg := doc.Fixed
		if fg == nil || fg.Bounds != image.Rect(0, 0, 390, height) || fg.Zoom != 1.25 || len(doc.Links) != 0 || doc.Bounds.Dy() != 2000 {
			t.Fatalf("invalid split %+v", doc)
		}
		if r := runs(doc); len(r) != 2 || r[1].Text != "Normal" {
			t.Fatal(r)
		}
		if r := runs(fg); len(r) != 2 || r[0].Bounds.Min.Y != height-70 || r[1].Bounds.Min.Y != height-65 {
			t.Fatal(r)
		}
		if fg.HitTest(image.Pt(101, height-64)) == nil {
			t.Fatal(fg.Links)
		}
	}
	flat, err := p.Layout(390)
	if err != nil || flat.Fixed != nil || len(runs(flat)) != 4 || len(flat.Links) != 1 {
		t.Fatal("flattened export changed", err)
	}
}

func TestStickyHeader(t *testing.T) {
	page, err := html.ParseAt([]byte(`<!doctype html><body style="margin:0"><div style="height:90px"></div><section><header style="position:sticky;top:8px;background:green;height:40px"><a href="/nav">Menu</a></header><div style="height:600px">Story</div></section><div style="height:700px">After</div>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, StickyLayers: true}
	doc, err := p.LayoutViewport(390, 300, 1)
	if err != nil || doc.Fixed == nil || doc.Fixed.Sticky == nil {
		t.Fatal(err)
	}
	b := doc.Fixed.Sticky
	if b.Start != 90 || b.End != 690 || b.Top != 8 || len(doc.Links) != 0 || doc.Fixed.HitTest(image.Pt(2, 2)) == nil {
		t.Fatal(b, doc.Fixed.Links)
	}
	if r := runs(doc); len(r) != 2 || r[0].Bounds.Min.Y != 130 {
		t.Fatal(r)
	}
	p.StickyLayers = false
	flat, err := p.LayoutViewport(390, 300, 1)
	if err != nil || flat.Fixed != nil || len(flat.Links) != 1 || flat.Bounds != doc.Bounds {
		t.Fatal(err)
	}
}

// A bar held at the bottom moves with its links, and one taller than the window
// is painted afresh at each place.
func TestStickyFooter(t *testing.T) {
	for _, height := range []int{40, 400} {
		page, err := html.ParseAt(fmt.Appendf(nil, `<!doctype html><body style="margin:0"><div style="height:1000px"></div><footer style="position:sticky;bottom:10px;height:%dpx"><a href="/nav">Menu</a></footer>`, height), &url.URL{Scheme: "https", Host: "example.invalid"})
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page, StickyLayers: true}
		doc, err := p.LayoutViewport(390, 300, 1)
		if err != nil || doc.Fixed == nil || len(doc.Links) != 0 || len(doc.Fixed.Links) != 1 {
			t.Fatal(height, err)
		}
		link := doc.Fixed.Links[0].Bounds.Min.Y
		if height == 40 {
			if b := doc.Fixed.Sticky; b == nil || *b != (paint.Sticky{Start: 0, End: 1000, Top: 250}) || link >= 40 {
				t.Fatal(b, link)
			}
		} else if doc.Fixed.Sticky != nil || link >= 40 || layout.AtScroll(doc, 1100).Fixed.Links[0].Bounds.Min.Y >= -90 {
			t.Fatal(doc.Fixed.Sticky, link)
		}
	}
}

func TestStickyLogicalInset(t *testing.T) {
	page, err := html.ParseAt([]byte(`<body style="margin:0"><header style="position:sticky;inset-block-start:5%;height:32px">Menu</header><div style="height:800px">Story</div>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, StickyLayers: true}
	doc, err := p.LayoutViewport(390, 400, 1)
	if err != nil || doc.Fixed == nil || doc.Fixed.Sticky == nil || doc.Fixed.Sticky.Top != 20 {
		t.Fatal(err, doc.Fixed)
	}
}

func TestSharedStickyForeground(t *testing.T) {
	page, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0}header,nav{position:sticky;top:4px;height:32px}nav{top:36px}aside{position:fixed;top:100px;left:0}</style>
<section><header><a href="/a">One</a></header><div style="height:50px"></div><nav><a href="/b">Two</a></nav><div style="height:500px"></div></section><aside><a href="/c">Fixed</a></aside><div style="height:800px">Body</div>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, StickyLayers: true}
	doc, err := p.LayoutViewport(390, 300, 1)
	if err != nil || doc.Fixed == nil || !doc.ScrollDependent || doc.Fixed.Sticky != nil || len(doc.Links) != 0 {
		t.Fatal(err, doc)
	}
	check := func(list *paint.List, first, second int) {
		t.Helper()
		fg := list.Fixed
		r := runs(fg)
		if len(fg.Links) != 3 || len(r) != 3 {
			t.Fatal(fg.Links, r)
		}
		for i, y := range []int{first, second, 100} {
			if fg.Links[i].Bounds.Min.Y != y || r[i].Bounds.Min.Y != y {
				t.Fatalf("scroll %d index %d want %d got %v %v", list.ScrollTop, i, y, fg.Links[i].Bounds, r[i].Bounds)
			}
		}
	}
	check(doc, 4, 82)
	pinned := layout.AtScroll(doc, 120)
	check(pinned, 4, 36)
	end := layout.AtScroll(pinned, 600)
	check(end, -18, -18)
	check(layout.AtScroll(end, 0), 4, 82)
	check(doc, 4, 82)
	check(pinned, 4, 36)
}

// Generated content moves with the sticky box it is in.
func TestStickyGeneratedContent(t *testing.T) {
	page, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0}header{position:sticky;top:0;height:32px}header::before{content:"Generated"}</style><header></header><div style="height:900px">Body</div>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, StickyLayers: true}
	doc, err := p.LayoutViewport(390, 300, 1)
	if err != nil || doc.Fixed == nil || doc.Fixed.Sticky == nil || len(runs(doc)) != 1 || len(runs(doc.Fixed)) != 1 {
		t.Fatal(err, runs(doc))
	}
}

func TestMovingStickyFallback(t *testing.T) {
	for _, css := range []string{"top:0", "top:32px;box-shadow:2px 3px 5px black", "top:32px;height:10px"} {
		page, err := html.ParseAt([]byte(`<!doctype html><body style="margin:0"><header style="position:sticky;top:0;height:32px">Title</header><div style="height:100px"></div><nav style="position:sticky;height:32px;`+css+`">Menu</nav><div style="height:1900px">Body</div>`), nil)
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page, StickyLayers: true, StickyBands: true}
		doc, err := p.LayoutViewport(390, 300, 1)
		if err != nil || !doc.ScrollDependent || doc.Fixed == nil || len(doc.Fixed.Bands) != 0 {
			t.Fatal(css, err)
		}
	}
}

func TestStickySectionRelease(t *testing.T) {
	page, err := html.ParseAt([]byte(`<!doctype html><body style="margin:0"><section>
 <header style="position:sticky;top:0;height:32px">Title</header>
 <div style="height:100px"></div><nav style="position:sticky;top:32px;height:32px">Menu</nav>
 <div style="height:400px"></div></section><div style="height:900px"></div>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, StickyLayers: true, StickyBands: true}
	doc, err := p.LayoutViewport(390, 300, 1)
	if err != nil || doc.Fixed == nil || len(doc.Fixed.Bands) != 0 || !doc.ScrollDependent {
		t.Fatal("section should still release", err)
	}
	if y := runs(layout.AtScroll(doc, 550).Fixed)[1].Bounds.Min.Y; y != -18 {
		t.Fatal(y)
	}
}

func TestRepeatedRenderCascade(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	main {container-type:inline-size}
	p {width:11px}
	@media (min-height:500px) {main:has(b) p {width:22px}}
	@container (min-width:600px) {main:has(b) p {width:33px}}
	</style><main><p><b>article</b></p></main>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, Width: 400, ViewportHeight: 300}
	p.PrepareRenderStyles()
	for n := range page.DOM.Descendants() {
		if n.Data != "p" {
			continue
		}
		for _, tc := range []struct{ width, height, want int }{{400, 300, 11}, {400, 550, 22}, {700, 550, 33}, {700, 300, 33}} {
			t.Run(image.Pt(tc.width, tc.height).String(), func(t *testing.T) {
				t.Parallel()
				view := p
				view.ViewportHeight = tc.height
				for range 3 {
					m, _ := view.ComputeStyles(tc.width)
					if got := m[n].Width.Pixels(tc.width); got != tc.want {
						t.Fatalf("width %d, want %d", got, tc.want)
					}
					delete(m, n)
				}
			})
		}
		if got := p.Styles[n].Width.Pixels(400); got != 11 {
			t.Fatal(got)
		}
		return
	}
	t.Fatal("missing paragraph")
}

// The same viewport can acquire different container sizes after ad filtering.
func TestRenderCascadeRemeasuresContainers(t *testing.T) {
	p := fixturePage(t, `<!doctype html><style>
	body {margin:0;display:flex}
	aside {width:200px}
	main {flex:1;container-type:inline-size}
	p {width:11px}
	@container (min-width:500px) {p {width:22px}}
	</style><aside></aside><main><p>article</p></main>`, nil)
	p.Width = 600
	p.PrepareRenderStyles()
	var aside, paragraph *dom.Node
	for n := range p.Page.DOM.Descendants() {
		switch n.Data {
		case "aside":
			aside = n
		case "p":
			paragraph = n
		}
	}
	for _, tc := range []struct {
		hide bool
		want int
	}{{false, 11}, {true, 22}, {true, 22}, {false, 11}} {
		p.HiddenAds = map[*dom.Node]bool{aside: tc.hide}
		computed, _ := p.ComputeStyles(p.Width)
		if got := computed[paragraph].Width.Pixels(p.Width); got != tc.want {
			t.Fatalf("hidden=%t got %dpx, want %dpx", tc.hide, got, tc.want)
		}
	}
}

func TestContainerQueryContentWidth(t *testing.T) {
	list := build(t, `<style>
 body{margin:0}section{container:outer/inline-size;width:180px;padding:10px}
 div{container-type:inline-size;width:120px}
 @container outer (width >= 180px) and (width < 181px){span{font-size:24px}}
 @container (width < 130px){em{font-size:22px}}
 @container (width > 130px){em{font-size:33px}}
 </style><section><div><span>one</span><em>two</em></div></section>`, 600)
	r := runs(list)
	if len(r) != 2 || r[0].Style.Size != 24 || r[1].Style.Size != 22 {
		t.Fatalf("unexpected query matches: %+v", r)
	}
}

// A container's size keeps its fractions of a pixel, in queries and in units.
func TestContainerQueryFractionalWidth(t *testing.T) {
	list := build(t, `<style>
 body{margin:0}section{container-type:inline-size;width:100.5px;padding:0 10.25px}
 @container (width < 100.75px){span{font-size:24px}}
 em{font-size:20cqw}
 </style><section><span>one</span><em>two</em></section>`, 600)
	r := runs(list)
	if len(r) != 2 || r[0].Style.Size != 24 || r[1].Style.Size < 20.09 || r[1].Style.Size > 20.11 {
		t.Fatalf("unexpected query matches: %+v", r)
	}
}

func TestViewportSizedOverlayWithCollapsingMargins(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
 body{margin:0}main{padding-top:12px}section{position:relative;margin:auto;width:50dvh}
 aside{position:absolute;top:0;width:100%;height:calc(100vh - 20px);background:red}
 article,div{margin-top:12px;background:black}div{height:100dvh;overflow:hidden}
 </style><main><section><article><aside></aside><div></div></article></section></main>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	for _, h := range []int{400, 600} {
		p.EnsureViewport(800, h)
		all, err := p.Measure(800, h)
		if err != nil {
			t.Fatal(err)
		}
		boxes := map[string]image.Rectangle{}
		for n, g := range all {
			boxes[n.Data] = g.Bounds
		}
		want := image.Rect(400-h/4, 24, 400+h/4, 24+h)
		if boxes["div"] != want || boxes["section"].Min.Y != 24 || boxes["aside"].Min.Y != 24 || boxes["aside"].Dy() != h-20 {
			t.Fatalf("height %d: %v", h, boxes)
		}
	}
}

// Switching from rendering to inspection must include hidden descendants
// without losing the height used by viewport media queries.
func TestEnsureStylesAfterRender(t *testing.T) {
	p := fixturePage(t, `<style>@media (min-height:500px){span{width:42px}}</style><div style="display:none"><span>hidden</span></div>`, nil)
	p.Width, p.ViewportHeight = 400, 600
	p.PrepareRenderStyles()
	for n := range p.Page.DOM.Descendants() {
		if n.Data != "span" {
			continue
		}
		if _, ok := p.Styles[n]; ok {
			t.Fatal("render cascade included hidden descendant")
		}
		p.EnsureStyles(400)
		if got := p.Styles[n].Width.Pixels(400); got != 42 {
			t.Fatalf("hidden span width after EnsureStyles = %d, want 42", got)
		}
		return
	}
	t.Fatal("missing span")
}

func TestNestedContainerRemeasurement(t *testing.T) {
	for name, css := range map[string]string{
		"resize": `section {container-type:inline-size;width:100px}
	@container (width > 400px) {section {width:300px}}
	p {width:10px}`,
		"reveal": `section {display:none; container-type:inline-size; width:300px}
	@container (width > 400px) {section {display:block}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := fixturePage(t, `<!doctype html><style>
	main {container-type:inline-size}
	`+css+`
 @container (width > 200px) {p {width:20px}}
	</style><main><section><p>text</p></section></main>`, nil)
			p.Width = 600
			p.PrepareRenderStyles()
			for n := range p.Page.DOM.Descendants() {
				if n.Data == "p" {
					if got := p.Styles[n].Width.Pixels(p.Width); got != 20 {
						t.Fatalf("initial inner query returned %dpx", got)
					}
					for range 2 {
						m, _ := p.ComputeStyles(p.Width)
						if got := m[n].Width.Pixels(p.Width); got != 20 {
							t.Fatalf("inner query used the wrong container width, got %dpx", got)
						}
					}
					return
				}
			}
			t.Fatal("missing paragraph")
		})
	}
}

func TestContainerRenumbersLaterMarker(t *testing.T) {
	p := fixturePage(t, `<!doctype html><style>
	main {container-type:inline-size}
	li:first-child {list-style:none}
	@container (width > 400px) {li:first-child {display:none}}
	</style><main><ol><li>one</li><li>two</li></ol></main>`, nil)
	p.Width = 600
	p.PrepareRenderStyles()
	for n := range p.Page.DOM.Descendants() {
		if n.Data == "li" && n.NextSibling == nil {
			marker := p.Styles[n].Marker
			if marker == nil || marker.FirstChild == nil || marker.FirstChild.Data == "" || marker.FirstChild.Data[0] != '1' {
				t.Fatal("expected second item to renumber to 1")
			}
			return
		}
	}
	t.Fatal("missing list item")
}

func TestVerticalQueryContainer(t *testing.T) {
	list := build(t, `<style>
 section{container-type:size;width:300px;height:400px}
 div{writing-mode:vertical-lr;container-type:inline-size;width:100px;height:200px}
 @container (inline-size:200px) and (height:200px){span{font-size:10cqi}}
 @container (width:300px){em{font-size:10cqw}}
 @container (block-size:400px){b{font-size:10cqb}}
 </style><section><div><span>a</span><em>b</em><b>c</b></div></section>`, 600)
	r := runs(list)
	// The section matches the block-size query at 400px. The vertical
	// child resolves cqb along its own block axis, the section's width.
	want := []float64{20, 30, 30}
	if len(r) != len(want) {
		t.Fatalf("got %d runs, want %d", len(r), len(want))
	}
	for i, run := range r {
		if run.Style.Size != want[i] {
			t.Errorf("%s size %v, want %v", run.Text, run.Style.Size, want[i])
		}
	}
}
