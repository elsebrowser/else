package fontface

import (
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/lib/content"

	"golang.org/x/net/html"
)

func TestReadVariationSettings(t *testing.T) {
	base, _ := url.Parse("https://example.com/")
	for value, want := range map[string]string{`"opsz" 10.5`: `"opsz" 10.5`, "normal": "", `"opsz"`: ""} {
		r := Read(font.Rule{Descriptors: []parser.Declaration{
			{Name: "font-family", Value: "A"}, {Name: "src", Value: "url(a.woff2)"}, {Name: "font-variation-settings", Value: value},
		}})
		if ok := len(r.Sources(base, nil)) > 0; !ok || r.described.Settings != want {
			t.Errorf("%s gives %q %v, want %q", value, r.described.Settings, ok, want)
		}
	}
}

// A descriptor that is not valid is ignored, and its font is still used.
func TestReadInvalidDescriptors(t *testing.T) {
	base, _ := url.Parse("https://example.com/")
	for _, c := range []struct {
		slant, weight string
		italic        bool
		low, high     int
	}{
		{"medium", "500", false, 500, 500},
		{"bold", "heavy", false, 400, 400},
		{"italic", "900 100", true, 100, 900},
	} {
		r := Read(font.Rule{Descriptors: []parser.Declaration{
			{Name: "font-family", Value: "A"}, {Name: "src", Value: "url(a.woff2)"}, {Name: "font-style", Value: c.slant}, {Name: "font-weight", Value: c.weight},
		}})
		if ok := len(r.Sources(base, nil)) > 0; !ok || r.Key.Italic != c.italic || r.Range.Min != c.low || r.Range.Max != c.high {
			t.Errorf("%s and %s give italic %v, weights %d to %d, %v", c.slant, c.weight, r.Key.Italic, r.Range.Min, r.Range.Max, ok)
		}
	}
}

// A rule that a later one replaces is left out, so its font is not fetched.
func TestCurrent(t *testing.T) {
	face := func(src, slant, weight string) font.Rule {
		return font.Rule{Descriptors: []parser.Declaration{
			{Name: "font-family", Value: "A"}, {Name: "src", Value: src}, {Name: "font-style", Value: slant}, {Name: "font-weight", Value: weight},
		}}
	}
	got := ""
	for _, r := range Current([]font.Rule{
		face("url(a)", "cursive", "700"), face("url(b)", "italic", "700"), face("url(c)", "normal", "400"), face("url(d)", "normal", "700"), face("local(e)", "normal", "400"),
	}, false) {
		got += r.src
	}
	if got != "url(b)url(c)url(d)" {
		t.Errorf("rules left: %s", got)
	}
}

func TestImportedSources(t *testing.T) {
	page, _ := url.Parse("https://example.org/")
	base, _ := url.Parse("https://example.org/fonts/sheet.css")
	node := new(html.Node)
	sheets := sheet.Sheets{node: {Document: &content.Document{URL: base}}}
	rules := Current([]font.Rule{{Node: node, Descriptors: []parser.Declaration{
		{Name: "font-family", Value: "First"}, {Name: "font-family", Value: "Last"},
		{Name: "font-style", Value: "oblique"}, {Name: "src", Value: "url(file.woff2)"},
	}}}, false)
	if len(rules) != 1 || rules[0].Key.Family != "last" || !rules[0].Key.Italic {
		t.Fatalf("faces %v", rules)
	}
	if src := rules[0].Sources(page, sheets); len(src) != 1 || src[0].String() != "https://example.org/fonts/file.woff2" {
		t.Fatalf("sources %v", src)
	}
}

func TestWidthRange(t *testing.T) {
	for input, want := range map[string][2]float64{
		"normal": {100, 100}, "expanded condensed": {75, 125},
		"SEMI-EXPANDED 87%": {87, 112.5}, "0%": {0.001, 0.001},
		"auto": {}, "-3%": {}, "90px": {}, "100% bad": {},
		"calc(75%)": {75, 75}, "max(25%, 50%)": {50, 50}, "calc(10% + 5%) 80%": {15, 80},
	} {
		r := Read(font.Rule{Descriptors: []parser.Declaration{{Name: "font-width", Value: input}}})
		if r.Range.Stretch != want {
			t.Errorf("%q: got %v, want %v", input, r.Range.Stretch, want)
		}
	}
}

func TestSourceAddresses(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	for src, want := range map[string]string{
		`url(a.woff2)`:                           "https://example.org/a.woff2",
		`url( 'a.ttf' )`:                         "https://example.org/a.ttf",
		`url("a.ttf?x=y(1)") format("truetype")`: "https://example.org/a.ttf?x=y(1)",
		`url("a(1).ttf")`:                        "https://example.org/a(1).ttf",
		`url(a.svg) format("svg")`:               "",
		`url("a.ttf`:                             "",
		`url(a.ttf`:                              "",
		`url(`:                                   "",
	} {
		got := ""
		if list := Sources(src, base, false); len(list) > 0 {
			got = list[0].String()
		}
		if got != want {
			t.Errorf("%s: %q, want %q", src, got, want)
		}
	}
}
