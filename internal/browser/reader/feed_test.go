package reader

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAtom(t *testing.T) {
	base, _ := url.Parse("https://example.org/blog/")
	f, err := ParseFeed([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><title>News</title>
	<entry><id>a</id><title type="html">&lt;b&gt;One&lt;/b&gt;</title><updated>2026-01-01T00:00:00Z</updated>
	<link rel="self" href="self"/><link href="article"/><content type="xhtml"><div xmlns="http://www.w3.org/1999/xhtml"><p>Hello</p><p>world</p></div></content></entry>
	<entry><id>a</id></entry><entry><title>Two</title><link href="javascript:bad()"/><summary>&lt;literal&gt;</summary></entry></feed>`), base)
	if err != nil || len(f.Items) != 2 {
		t.Fatalf("%+v %v", f, err)
	}
	a, b := f.Items[0], f.Items[1]
	if a.Title != "One" || a.Link != "https://example.org/blog/article" || a.Text != "Hello world" || a.Date == 0 || b.Link != "" || b.Text != "<literal>" {
		t.Fatal(a, b)
	}
	for _, s := range []string{"<rss/>", "<other/>", "<feed>"} {
		if _, err := ParseFeed([]byte(s), base); err == nil {
			t.Fatal(s)
		}
	}
}

func TestLargeRSSFeed(t *testing.T) {
	base, _ := url.Parse("https://example.org/news")
	var body strings.Builder
	body.WriteString("<rss><channel>")
	for i := range 110 {
		fmt.Fprintf(&body, "<item><guid>%d</guid><title>Post</title><description>", i)
		if i == 0 {
			body.WriteString(strings.Repeat("日", 50000))
		}
		body.WriteString("</description></item>")
	}
	body.WriteString("</channel></rss>")
	f, err := ParseFeed([]byte(body.String()), base)
	if err != nil || len(f.Items) != 100 {
		t.Fatalf("large feed: %v %v", f == nil, err)
	}
	if text := f.Items[0].Text; !utf8.ValidString(text) || !strings.HasSuffix(text, "…") {
		t.Fatal("expected a valid truncated article")
	}
}
