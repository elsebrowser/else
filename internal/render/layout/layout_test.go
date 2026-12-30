package layout_test

import (
	"image"
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
)

func build(t *testing.T, markup string, width int) *paint.List {
	t.Helper()
	p := fixturePage(t, markup, nil)
	list, err := p.Layout(width)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func runs(l *paint.List) []paint.Command {
	var result []paint.Command
	for _, c := range l.Commands {
		if c.Text != "" && c.Text != " " {
			result = append(result, c)
		}
	}
	return result
}

func TestLinkFragments(t *testing.T) {
	const markup = `<a href="next">first <b>second</b> third fourth fifth</a>`
	narrow, wide := build(t, markup, 120), build(t, markup, 600)
	if len(narrow.Links) < 2 || len(wide.Links) != 1 || narrow.Bounds.Dy() <= wide.Bounds.Dy() {
		t.Fatal("expected link to wrap at narrow width")
	}
	for _, link := range narrow.Links {
		hit := narrow.HitTest(link.Bounds.Min)
		if hit == nil || hit.URL.Path != "/docs/next" || hit.Node.Data != "a" || !hit.Bounds.In(narrow.Bounds) {
			t.Fatalf("link: %+v", hit)
		}
	}
	if narrow.HitTest(image.Pt(0, 0)) != nil {
		t.Fatal("margin is not clickable")
	}
}

func TestLayoutLimits(t *testing.T) {
	page, err := html.Parse([]byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{-1, 0, 16385} {
		if _, err := layout.Page(&page, w); err == nil {
			t.Errorf("accepted width %d", w)
		}
	}
}

func TestAuthorColour(t *testing.T) {
	l := build(t, `<style>body {background:#fffaf0;color:navy}h1{color:#abc}</style><h1>Heading</h1><p>Body <b style="color:red;color:invalid">override</b></p>`, 390)
	r := runs(l)
	if len(r) != 3 || r[0].Colour.R != 170 || r[1].Colour.B != 128 || r[2].Colour.R != 255 || l.Commands[0].Colour.B != 240 {
		t.Fatalf("wrong colours %+v", r)
	}
}

func TestAfterContent(t *testing.T) {
	const markup = `<style>
 a::after{content:" " attr(data-name) " \2192";color:red}
 .off::after{content:none}
 </style><a href="/go" data-name="Go">Open</a><a class="off">Off</a>`
	p, err := html.ParseAt([]byte(markup), &url.URL{Scheme: "https", Host: "example.org"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		l, err := layout.Page(&p, 400)
		if err != nil {
			t.Fatal(err)
		}
		r := runs(l)
		if len(r) != 4 || r[1].Text != "Go" || r[2].Text != "→" || r[2].Colour.R != 255 || r[2].Colour.G != 0 || l.HitTest(r[1].Bounds.Min) == nil {
			t.Fatal(r, l.Links)
		}
	}
}

func TestLegacySameOriginLink(t *testing.T) {
	const markup = `<base href="https://cdn.invalid/"><p><a href="http://example.invalid/home?one=1&amp;two=2#top">Visit the homepage</a></p>`
	const want = "https://example.invalid/home?one=1&two=2#top"
	list := build(t, markup, 100)
	if len(list.Links) == 0 {
		t.Fatal("missing hit regions")
	}
	for _, link := range list.Links {
		if hit := list.HitTest(link.Bounds.Min); hit == nil || hit.URL.String() != want {
			t.Fatal(hit)
		}
	}
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(markup), u)
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Body[0].Links[0].URL; got == nil || got.String() != want {
		t.Fatal(got)
	}
}
