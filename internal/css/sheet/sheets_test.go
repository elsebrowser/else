package sheet

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"

	nethtml "golang.org/x/net/html"
)

// An imported sheet keeps the conditions and layer of its import.
func TestConditionalImports(t *testing.T) {
	const body = "p{color:green"
	for rule, want := range map[string]string{
		`@import "a.css";`:                                      body,
		`@import url(a.css) screen, print;`:                     "@media screen, print{" + body + "\n}",
		`@import "a.css" layer(x) supports(color: red) screen;`: "@media screen{@supports (color: red){@layer x{" + body + "\n}}}",
		`:unknownpseudo {} # {} @import "a.css" layer;`:         "@layer {" + body + "\n}",
		`@import "a.css" print;`:                                "",
		`p {} @import "a.css";`:                                 "",
	} {
		page, err := html.Parse([]byte("<style>" + rule + "</style>"))
		if err != nil {
			t.Fatal(err)
		}
		base, _ := url.Parse("https://example.com/")
		budget, got := 1000, ""
		for _, sheet := range Resolve(page.DOM, base, &budget, 5, func(u *url.URL) *content.Document {
			if u.Path != "/a.css" {
				t.Errorf("%s: loads %s", rule, u)
			}
			return &content.Document{URL: u, Body: []byte(body)}
		}) {
			if sheet.URL.Path == "/a.css" {
				got = string(sheet.Body)
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", rule, got, want)
		}
	}
}

func BenchmarkTitledSheets(b *testing.B) {
	for _, n := range []int{100, 400, 1600} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			page, err := html.Parse([]byte(strings.Repeat("<style title=a>p{color:red}</style>", n)))
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				budget := 1 << 20
				Resolve(page.DOM, nil, &budget, 0, nil)
			}
		})
	}
}

func TestPreferredSheetChangesBetweenPasses(t *testing.T) {
	page, err := html.Parse([]byte(`<link rel=stylesheet title=a href="a.css"><link rel=stylesheet title=b href="b.css">`))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://example.org/")
	var last *nethtml.Node
	for n := range page.DOM.Descendants() {
		if n.Data == "link" {
			last = n
		}
	}
	check := func(want string) {
		t.Helper()
		budget := 1024
		var paths []string
		Resolve(page.DOM, base, &budget, 0, func(u *url.URL) *content.Document {
			paths = append(paths, u.Path)
			return nil
		})
		if len(paths) != 1 || paths[0] != want {
			t.Fatalf("loaded %v, want %s", paths, want)
		}
	}
	check("/a.css")
	last.Attr = append(last.Attr, nethtml.Attribute{Key: state.StateMark, Val: "sheet-preferred"})
	check("/b.css")
}

func TestResolveCachedEdits(t *testing.T) {
	page, err := html.Parse([]byte(`<link rel="stylesheet" href="main.css">`))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://example.com/")
	main := &content.Document{URL: base, Body: []byte(`@import "a.css";`)}
	var cache parser.SheetCache
	for _, want := range []string{"a", "a", "b"} {
		main.Body[9] = want[0]
		budget := 1000
		var imported string
		sheets := ResolveCached(page.DOM, base, &budget, 1, func(u *url.URL) *content.Document {
			if u.Path == "/main.css" {
				return main
			}
			imported = u.Path
			return &content.Document{URL: u, Body: []byte("p{}")}
		}, &cache)
		if imported != "/"+want+".css" || len(sheets) != 2 || budget != 1000-len(main.Body)-3 {
			t.Fatalf("got import %q, %d sheets, %d bytes left", imported, len(sheets), budget)
		}
	}
}
