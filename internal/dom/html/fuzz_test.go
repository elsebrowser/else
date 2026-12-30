package html_test

import (
	"net/url"
	"testing"
	"unicode/utf8"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/html"
)

func FuzzHTML(f *testing.F) {
	for _, s := range []string{
		"<!doctype html><title>T</title><p>hello &amp; goodbye",
		"<base href='/a/'><a href='../next'>link<img src='test.png'>",
		"<table><tr><td rowspan=2>one<td>two<tr><td>three",
		"<form method=post><select name=x><option selected>test</select><input type=password>",
		"<svg><path d='M0 0'/></svg>\xff<noscript><b>test",
	} {
		f.Add([]byte(s))
	}
	base, _ := url.Parse("https://example.invalid/docs/")
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 64<<10 {
			return
		}
		page, err := html.ParseAt(body, base)
		if err != nil {
			if page.DOM != nil {
				t.Fatal("partial DOM returned on error")
			}
			return
		}
		if page.DOM == nil || !utf8.ValidString(page.Title) {
			t.Fatal("invalid parsed page")
		}
		nodes := 0
		for n := range page.DOM.Descendants() {
			nodes++
			if n.Parent == nil || nodes > html.MaxNodes {
				t.Fatal("invalid tree")
			}
		}
		doc, err := forms.Parse(&page)
		if err == nil && (len(doc.Forms) > forms.MaxForms || len(doc.Controls) > forms.MaxControls) {
			t.Fatal("form limits exceeded")
		}
	})
}
