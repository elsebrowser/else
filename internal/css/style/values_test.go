package style

import (
	"image/color"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSpecifiedCalculations(t *testing.T) {
	for _, test := range []struct{ name, value, want string }{
		{"text-indent", "min(1%, 2%, 3%)", "min(1%, 2%, 3%)"},
		{"text-indent", "calc(min(1%, 2%) + 10%)", "calc(10% + min(1%, 2%))"},
		{"opacity", "min(50%, 0%)", "calc(0%)"},
		{"rotate", "calc(sibling-index() * 2rad * pi)", "calc(360deg * sibling-index())"},
		{"rotate", "calc(sign(50%) * 1deg)", ""},
		{"color", "rgb(from red calc(r + 1) g b)", "rgb(from red calc(1 + r) g b)"},
		{"color", "rgb(from red clamp(r, 30, none) g b)", "rgb(from red max(r, 30) g b)"},
		{"color", "rgb(from red calc(q + 1) g b)", ""},
		{"color", "rgb(calc(r + 1) 0 0)", ""},
	} {
		got, ok := Specified(test.name, test.value)
		if ok != (test.want != "") || ok && got != test.want {
			t.Errorf("%s: %s = %q, %v, want %q", test.name, test.value, got, ok, test.want)
		}
	}
}

func TestPositionsWithCalculations(t *testing.T) {
	c := Computed{Inherited: Initial()}
	for value, want := range map[string]string{
		"calc(50% + 50px) -12px": "calc(50% + 50px) -12px",
		"-20% bottom":            "-20% 100%",
	} {
		if got, ok := c.parsePosition(value, 16); !ok || got.CSS() != want {
			t.Errorf("%s = %q, %v, want %q", value, got.CSS(), ok, want)
		}
	}
}

func TestAllShorthand(t *testing.T) {
	for _, test := range []struct{ text, want, all, width, margin string }{
		{"width: 1px; all: revert; --a: 1; direction: rtl", "all: revert; --a: 1; direction: rtl;", "revert", "revert", "revert"},
		{"all: revert; width: 50px", "all: revert; width: 50px;", "", "50px", "revert"},
		{"all: revert; margin-top: 1px", "all: revert; margin-top: 1px;", "", "revert", ""},
		{"width: 1px !important; all: unset", "width: 1px !important; all: unset;", "", "1px", "unset"},
		{"all: unset !important; width: 1px", "all: unset !important;", "unset", "unset", "unset"},
	} {
		s := ReadStyle(test.text)
		all, _ := s.Get("all")
		width, _ := s.Get("width")
		margin, _ := s.Get("margin")
		if s.String() != test.want || all != test.all || width != test.width || margin != test.margin {
			t.Errorf("%s = %q, all %q, width %q, margin %q", test.text, s, all, width, margin)
		}
	}
	if s, _ := ReadStyle("width: 1px; direction: rtl").Set("", "all", "", false); s.String() != "direction: rtl;" {
		t.Errorf("removing all leaves %q", s)
	}
}

func TestStyleTextWithoutPercentagesOrEscapes(t *testing.T) {
	for text, want := range map[string]string{
		"color: oklch(76% .23 150)":        "color: oklch(0.76 0.23 150);",
		"color: lab(none 20 -30 / 50%)":    "color: lab(none 20 -30 / 0.5);",
		"color: color(xyz 50% 0 0 / 200%)": "color: color(xyz-d65 0.5 0 0);",
		"--\\61 b: 1":                      "--ab: 1;",
		"@foo { a: b; } z-index: 1":        "z-index: 1;",
	} {
		if got := ReadStyle(text).String(); got != want {
			t.Errorf("%s = %q, want %q", text, got, want)
		}
	}
	if got := PlainName(`--a\;b`); got != "--a;b" {
		t.Errorf("plain name is %q", got)
	}
}

func TestStyleSheetTitles(t *testing.T) {
	const red, green = `<style title=b>p{color:red}</style>`, `<style title=a>p{color:green}</style>`
	for _, test := range []struct {
		page string
		want color.RGBA
	}{
		{green + red, color.RGBA{0, 128, 0, 255}},
		{red + green, color.RGBA{255, 0, 0, 255}},
		{`<style>p{color:blue}</style>` + green + red, color.RGBA{0, 128, 0, 255}},
		{green + `<style>p{color:blue}</style>`, color.RGBA{0, 0, 255, 255}},
		{`<link rel="alternate stylesheet" title=c href=x>` + green + red, color.RGBA{0, 128, 0, 255}},
	} {
		root, err := html.Parse(strings.NewReader(test.page + "<p>x"))
		if err != nil {
			t.Fatal(err)
		}
		styles := Compute(root)
		for n := range root.Descendants() {
			if n.Data == "p" {
				if got := styles[n].Colour; got != test.want {
					t.Errorf("%s: %v, want %v", test.page, got, test.want)
				}
			}
		}
	}
}
