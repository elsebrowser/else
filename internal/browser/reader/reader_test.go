package reader

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/text"
)

func TestMarkdown(t *testing.T) {
	body := []byte("---\r\nagent: hidden\r\n---\r\n# Heading\n\n**Text**\n\n<script>alert(1)</script>\n\n<style>body{color:red}</style>\n\n| A | B |\n|---|---|\n|1|2|")
	p, err := Parse(content.Document{MediaType: "text/markdown", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if p.Body[0].Heading != 1 || p.Body[0].Text != "Heading" || len(p.Tables) != 1 || !bytes.Equal(body, p.Source) {
		t.Fatal(p.Body)
	}
	styles := 0
	for n := range p.DOM.Descendants() {
		switch n.Data {
		case "script":
			t.Error("raw HTML")
		case "style":
			styles++
		}
	}
	if styles != 1 {
		t.Fatal(styles)
	}
}

func TestMarkdownStylesheet(t *testing.T) {
	for _, css := range []string{"", "p {color: red} /* </style><button> */"} {
		p, err := ParseWithCSS(content.Document{MediaType: "text/markdown", Body: []byte("# Title")}, &css)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for n := range p.DOM.Descendants() {
			if n.Data == "button" {
				t.Fatal("parsed CSS as markup")
			}
			if n.Data == "style" && n.FirstChild != nil && n.FirstChild.Data == css {
				found = true
			}
		}
		if !found {
			t.Fatal("missing stylesheet")
		}
	}
}

func TestJSON(t *testing.T) {
	body := []byte(`{"z":"</span><script>\"","z":12345678901234567890,"a":[false,null,{},[]]}`)
	p, err := Parse(content.Document{MediaType: "application/json", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Indent(&want, body, "", "  "); err != nil {
		t.Fatal(err)
	}
	if len(p.Body) != 1 || p.Body[0].Text != want.String() {
		t.Fatal(p.Body)
	}
	var classes []string
	for n := range p.DOM.Descendants() {
		if n.Data == "span" {
			classes = append(classes, n.Attr[0].Val)
		}
	}
	if strings.Join(classes, ",") != "key,string,key,literal,key,literal,literal" {
		t.Fatal(classes)
	}
	if _, err := Parse(content.Document{MediaType: "application/json", Body: []byte("{")}); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}

func TestPlainLinks(t *testing.T) {
	base, _ := url.Parse("https://example.org/article")
	original, err := markup.ParseAt([]byte(`<title>&lt;title&gt;</title><base href="/docs/"><p>[1] &lt;/pre&gt;&lt;img src=x&gt;</p><ol><li>café <a href="next?a=1&amp;b=2">Next</a><li><a href="javascript:void(0)">Unsupported</a></ol>`), base)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Plain(original)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(p.Source), text.Render(original); got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	if len(p.Images) != 0 || len(p.Body) != 1 || len(p.Body[0].Links) != 2 {
		t.Fatal(p.Body)
	}
	for _, link := range p.Body[0].Links {
		if link.URL == nil || link.URL.String() != "https://example.org/docs/next?a=1&b=2" || !strings.HasPrefix(p.Body[0].Text[link.Offset:], "[1]") {
			t.Fatal(link)
		}
	}
}

func TestPlainAtLinkLimit(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	original, err := markup.ParseAt([]byte(strings.Repeat(`<a href="next">Go</a> `, markup.MaxLinks)), base)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Plain(original)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(p.Body[0].Links); got != markup.MaxLinks {
		t.Fatalf("got %d inline links", got)
	}
}

func TestRankedLinkTable(t *testing.T) {
	u, _ := url.Parse("https://example.org/news")
	body := []byte(`<table><tr><td><b><a href="/">News</a></b><a href="/new">New</a></td></tr>
 <tr><td><table>
 <tr><td><span>9.</span></td><td><a href="/vote"><div></div></a></td>
 <td><a href="/story">Café</a> (<a href="/site">site</a>)</td></tr>
 <tr><td colspan="2"></td><td>329 points by <a href="/author">Kim</a> | <a href="/item">comments</a></td></tr>
 <tr></tr><tr><td>12.</td><td><a href="/next">Next</a></td></tr>
 <tr><td>Price</td><td><a href="/price">$10</a></td></tr>
 </table></td></tr></table>`)
	original, err := markup.ParseAt(body, u)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Plain(original)
	if err != nil {
		t.Fatal(err)
	}
	want := "[1] News [2] New\n\n9. [3] Café ([4] site)\n   329 points by [5] Kim | [6] comments\n\n12. [7] Next\n\nPrice\n\n[8] $10\n\n"
	if !strings.HasPrefix(string(plain.Source), want) {
		t.Fatalf("TXT = %q", plain.Source)
	}
	md, err := Markdown(body, u)
	if err != nil {
		t.Fatal(err)
	}
	page, err := Parse(content.Document{URL: u, MediaType: "text/markdown", Body: md})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Body) != 4 || page.Body[0].Text != "News New" || page.Body[1].Text != "9. Café (site)\n329 points by Kim | comments" || page.Body[2].Text != "12. Next" || page.Body[3].Text != "Price $10" {
		t.Fatalf("MD = %s", md)
	}
	for i, path := range []string{"/story", "/site", "/author", "/item"} {
		if page.Body[1].Links[i].URL.Path != path || plain.Body[0].Links[i+2].URL.Path != path {
			t.Fatalf("wrong destination for %s", path)
		}
	}
}
