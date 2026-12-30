package html

import (
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestTitle(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"<TITLE> Go &amp;\n HTML </TITLE>", "Go & HTML"},
		{"<head><title>First</title><title>Second</title></head>", "First"},
		{"<body><title>Body</title><svg><title>Icon</title></svg>", ""},
		{"<head><title></title></head>", ""},
		{"<head><title>Unclosed", "Unclosed"},
	} {
		page, err := Parse([]byte(tc.input))
		if err != nil || page.Title != tc.want {
			t.Errorf("Title(%q) = %q, %v; want %q", tc.input, page.Title, err, tc.want)
		}
	}
}

func TestRetainedDOM(t *testing.T) {
	page, err := Parse([]byte(`<style>p { color: red }</style><p class="intro">Hello <em>world</em></p><aside hidden>extra</aside>`))
	if err != nil {
		t.Fatal(err)
	}
	if page.DOM == nil || page.DOM.Type != html.DocumentNode {
		t.Fatal("missing document root")
	}
	root := child(page.DOM, atom.Html)
	body := child(root, atom.Body)
	p := child(body, atom.P)
	if child(child(root, atom.Head), atom.Style) == nil || child(body, atom.Aside) == nil {
		t.Fatal("DOM lost non-rendered elements")
	}
	if p == nil || len(p.Attr) != 1 || p.Attr[0].Key != "class" || p.Attr[0].Val != "intro" {
		t.Fatal("missing paragraph class")
	}
	em := child(p, atom.Em)
	if em == nil || em.Parent != p || em.FirstChild == nil || em.FirstChild.Data != "world" {
		t.Fatal("missing inline structure")
	}
	if len(page.Body) != 1 || page.Body[0].Text != "Hello world" {
		t.Fatalf("unexpected blocks: %+v", page.Body)
	}
}

func TestLinkMetadata(t *testing.T) {
	page, err := Parse([]byte(`<p>é <a href="/one">one</a> and <a href="/two">two</a></p>`))
	if err != nil {
		t.Fatal(err)
	}
	b := page.Body[0]
	if b.Text != "é one and two" || len(b.Links) != 2 ||
		b.Links[0].Offset != len("é ") || b.Links[0].Href != "/one" ||
		b.Links[1].Offset != len("é one and ") || b.Links[1].Href != "/two" {
		t.Fatalf("unexpected link metadata: %+v", b)
	}
}

func TestDocumentBase(t *testing.T) {
	final, err := url.Parse("https://example.invalid/news/story")
	if err != nil {
		t.Fatal(err)
	}
	page, err := ParseAt([]byte(`<base href="http://invalid.example/"><base href="../static/"><base href="/ignored/"><ul><li><a href="photo?q=1&amp;size=2#top">Photo</a></li></ul>`), final)
	if err != nil {
		t.Fatal(err)
	}
	if page.URL.String() != "https://example.invalid/news/story" || page.BaseURL.String() != "https://example.invalid/static/" {
		t.Fatalf("URL %v, base %v", page.URL, page.BaseURL)
	}
	link := page.Body[0].Items[0].Blocks[0].Links[0]
	if link.Href != "photo?q=1&size=2#top" || link.URL == nil || link.URL.String() != "https://example.invalid/static/photo?q=1&size=2#top" {
		t.Fatalf("unexpected link: %+v", link)
	}
}

func TestImages(t *testing.T) {
	page, err := Parse([]byte(`<base href="https://example.invalid/a/"><img src="../photo" alt="A &amp; B"><img alt="" src=" "><img src="data:,x">`))
	if err != nil || len(page.Images) != 3 {
		t.Fatalf("images %v, error %v", page.Images, err)
	}
	a, b, c := page.Images[0], page.Images[1], page.Images[2]
	if a.Node.DataAtom != atom.Img || a.Src != "../photo" || a.URL.String() != "https://example.invalid/photo" || !a.HasAlt || a.Alt != "A & B" {
		t.Fatalf("%+v", a)
	}
	if b.URL != nil || !b.HasAlt || b.Alt != "" || c.HasAlt || c.URL != nil {
		t.Fatalf("%+v %+v", b, c)
	}
}

func TestInlineFormatting(t *testing.T) {
	page, err := Parse([]byte(`<p>é <strong>first <em>both</em></strong> <b><i>last</i></b> plain`))
	if err != nil {
		t.Fatal(err)
	}
	b := page.Body[0]
	if len(b.Spans) != 3 {
		t.Fatalf("%+v", b)
	}
	for i, want := range []string{"first", "both", "last"} {
		s := b.Spans[i]
		if b.Text[s.Start:s.End] != want {
			t.Fatalf("%+v", s)
		}
	}
	a, both, c := b.Spans[0], b.Spans[1], b.Spans[2]
	if !a.Strong || a.Emphasis || !both.Strong || !both.Emphasis || !c.Italic || !c.Bold || c.Strong {
		t.Fatalf("%+v", b.Spans)
	}
}

func TestQuotations(t *testing.T) {
	page, err := Parse([]byte(`<blockquote>one<blockquote><p>two</p></blockquote>three</blockquote>four <q>five</q>`))
	if err != nil || len(page.Body) != 4 {
		t.Fatalf("%+v %v", page.Body, err)
	}
	for i, want := range []int{1, 2, 1, 0} {
		if page.Body[i].QuoteDepth != want {
			t.Fatalf("%+v", page.Body[i])
		}
	}
	if !page.Body[3].Spans[0].Quoted {
		t.Fatal("missing inline quotation")
	}
}

func TestPreformattedCode(t *testing.T) {
	page, err := Parse([]byte("<pre>\n<code>  a\n\tb &lt; c\n</code></pre><p>See    <code>foo</code>  now"))
	if err != nil || len(page.Body) != 2 {
		t.Fatalf("%+v %v", page.Body, err)
	}
	pre, normal := page.Body[0], page.Body[1]
	if !pre.Preformatted || pre.Text != "  a\n\tb < c\n" || !pre.Spans[0].Code {
		t.Fatalf("%+v", pre)
	}
	if normal.Preformatted || normal.Text != "See foo now" || !normal.Spans[0].Code {
		t.Fatalf("%+v", normal)
	}
}

func TestHorizontalRule(t *testing.T) {
	page, err := Parse([]byte("before<hr>after<hr hidden>"))
	if err != nil || len(page.Body) != 3 || page.Body[0].Text != "before" || !page.Body[1].HorizontalRule || page.Body[2].Text != "after" {
		t.Fatalf("%+v %v", page.Body, err)
	}
}

func TestTables(t *testing.T) {
	page, err := Parse([]byte(`<table><caption>Data</caption><thead><tr><th>Name<th>Info<tbody><tr><td><b>A</b><td><tr hidden><td>ignored<tr><td>B<td><table><tr><td>Nested</table>After</table>`))
	if err != nil || len(page.Tables) != 2 {
		t.Fatalf("tables %v, err %v", page.Tables, err)
	}
	rows := page.Tables[0].Rows
	if len(rows) != 3 || len(rows[0].Cells) != 2 || !rows[0].Cells[1].Header {
		t.Fatalf("rows: %+v", rows)
	}
	if len(rows[1].Cells) != 2 || rows[1].Cells[0].Header || !rows[1].Cells[0].Blocks[0].Spans[0].Bold || len(rows[1].Cells[1].Blocks) != 0 {
		t.Fatalf("data row: %+v", rows[1])
	}
	if page.Tables[1].Rows[0].Cells[0].Blocks[0].Text != "Nested" || rows[2].Cells[1].Blocks[1].Text != "After" {
		t.Fatal("lost nested table or following text")
	}
	if len(page.Body) != 7 || page.Body[0].Text != "Data" || page.Body[6].Text != "After" {
		t.Fatalf("reading order: %+v", page.Body)
	}
}

func TestPagesHaveDoctypes(t *testing.T) {
	for _, body := range []string{"", "<p>One", "<!-- note --><p>One", "\ufeff<!doctype html><p>One"} {
		page, err := Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		var found int
		for n := range page.DOM.ChildNodes() {
			if n.Type == html.DoctypeNode {
				if _, implicit := state.Attr(n, state.ImplicitDoctype); implicit != (body != "\ufeff<!doctype html><p>One") {
					t.Errorf("implicit doctype for %q: %v", body, implicit)
				}
				found++
			}
		}
		if found != 1 {
			t.Errorf("%q has %d doctypes", body, found)
		}
	}
	// Quirks mode would leave the table in the paragraph.
	page, err := Parse([]byte("<p>One<table></table>"))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "table" && n.Parent.Data != "body" {
			t.Errorf("table is in %s", n.Parent.Data)
		}
	}
}

func TestMetaPolicies(t *testing.T) {
	page, err := ParseWithScripts([]byte(`<head>
	<meta http-equiv="Content-Security-Policy" content="sandbox;script-src 'nonce-Ab1';form-action 'none'">
	<meta http-equiv="content-security-policy" content="connect-src 'self'">
	<template><meta http-equiv="content-security-policy" content="script-src 'none'"></template>
	</head><body><meta http-equiv="content-security-policy" content="default-src 'none'">`), nil, func(doc *html.Node) error {
		fields := MetaPolicies(doc)
		if len(fields) != 2 || fields[0] != "script-src 'nonce-Ab1';form-action 'none'" || fields[1] != "connect-src 'self'" {
			t.Fatal(fields)
		}
		head := child(child(doc, atom.Html), atom.Head)
		head.RemoveChild(child(head, atom.Meta))
		return nil
	})
	if err != nil || len(page.FormActions) != 1 {
		t.Fatalf("lost original form policy: %v, %v", page.FormActions, err)
	}
}
