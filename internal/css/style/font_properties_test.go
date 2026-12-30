package style

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/dom/html"

	nethtml "golang.org/x/net/html"
)

func TestFontKerningCascade(t *testing.T) {
	for decl, want := range map[string]string{
		"": "none", "font-kerning:wrong": "none", "font-kerning:normal": "normal",
		"font-kerning:auto": "auto", "font-kerning:initial": "auto",
		"font-kerning:normal;font-kerning:unset": "none",
		"font-kerning:normal;font:inherit":       "none",
		"font:16px Helvetica":                    "auto", "font:16px Helvetica;font-kerning:NONE": "none",
	} {
		c := paragraphStyle(t, `<style>article{font-kerning:none}p{`+decl+`}</style><article><p>AV</p></article>`)
		if !strings.Contains(c.CSS(), "font-kerning: "+want+";") {
			t.Errorf("%q got %q want %s", decl, c.Kerning, want)
		}
	}
}

func TestComputedFontValues(t *testing.T) {
	for _, test := range []struct{ css, want string }{
		{"font-weight: 150.25", "font-weight: 150.25;"},
		{"font-weight: calc(2000)", "font-weight: 1000;"},
		{"font-weight: 2000", "font-weight: 400;"},
		{"font-style: oblique calc(100deg)", "font-style: oblique 90deg;"},
		{"font-size: 30px; font-size: initial", "font-size: 16px;"},
	} {
		c := defaults(&nethtml.Node{Type: nethtml.ElementNode, Data: "x"}, Initial())
		parent := Computed{Inherited: Initial()}
		a := resolver{width: 800, height: 600, budget: 1000, bytes: 1 << 16}
		list, _ := Style{}.Set("", "color", "red", false)
		for _, d := range strings.Split(test.css, "; ") {
			name, value, _ := strings.Cut(d, ": ")
			list = append(list, split(name, value, false)...)
		}
		a.applyRules(&c, &parent, 16, []cascade.Rule{{Declarations: list}}, false)
		if got := c.CSS(); !strings.Contains(got, test.want) {
			t.Errorf("%s: want %s in\n%s", test.css, test.want, got)
		}
	}
}

func TestGlyphProperties(t *testing.T) {
	for _, tc := range []struct{ css, features, caps string }{
		{"font-variant-numeric: tabular-nums", `"tnum" 1`, ""},
		{"font: 12px serif; font-variant: small-caps no-common-ligatures", `"clig" 0,"liga" 0`, "small-caps"},
		{"font-variant-numeric: tabular-nums; font-feature-settings: 'tnum' off", `"tnum" 0`, ""},
		{"letter-spacing: 1px", `"clig" 0,"liga" 0`, ""},
		{"font-variant-ligatures: contextual", `"calt" 1`, ""},
		{"font-variant-ligatures: no-contextual", `"calt" 0`, ""},
		{"font-variant-ligatures: none", `"calt" 0,"clig" 0,"dlig" 0,"hlig" 0,"liga" 0`, ""},
		{"font-variant: all-small-caps; font: 12px serif", "", ""},
		{"font-variant-caps: initial", "", ""},
	} {
		page, err := html.Parse([]byte(`<p style="` + tc.css + `">a</p>`))
		if err != nil {
			t.Fatal(err)
		}
		for n, c := range Compute(page.DOM) {
			if n.Data == "p" && (c.Features != tc.features || c.Caps != tc.caps) {
				t.Errorf("%s: %q %q", tc.css, c.Features, c.Caps)
			}
		}
	}
}

func TestInheritedGlyphFeatures(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	@font-feature-values Foo { @styleset { sample: 1 } }
	@font-feature-values Bar { @styleset { sample: 2 } }
	div { font-family: Foo; font-variant-alternates: styleset(sample) }
	b { font-family: Bar }
	i { letter-spacing: 1px }
	</style><div><span>a</span><b>b</b><i>c</i></div>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	for tag, want := range map[string]string{
		"span": `"ss01" 1`, "b": `"ss02" 1`, "i": `"clig" 0,"liga" 0,"ss01" 1`,
	} {
		if got := styles[selector.QueryAll(page.DOM, tag)[0]].Features; got != want {
			t.Errorf("%s features = %q, want %q", tag, got, want)
		}
	}
}

func TestFontPalette(t *testing.T) {
	doc, err := nethtml.Parse(strings.NewReader(`<!DOCTYPE html><style>
@font-palette-values --mine { font-family: One; base-palette: 2; override-colors: 3 #f00, calc(1 + 3) rgb(0 255 0 / 50%) }
@font-palette-values --mine { font-family: "Two"; base-palette: dark }
p { font-family: One, Two; font-palette: --mine }
b { font-palette: light }
</style><p>a<b>b</b>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(doc) {
		switch n.Data {
		case "p":
			c.bindPalettes("one", "two")
			if c.Palette != "2 3:ff0000ff 4:00ff0080" || c.ThenPalette != "dark" {
				t.Errorf("palettes %q and %q", c.Palette, c.ThenPalette)
			}
		case "b":
			if c.Palette != "light" {
				t.Errorf("palette %q", c.Palette)
			}
		}
	}
}

func TestMixedPalette(t *testing.T) {
	for _, tc := range []struct{ name, mix, want string }{
		{"single", "palette-mix(in lch, --First 20%, --Second 80%)", "in lch;0.8;1;1;2"},
		{"nested", "palette-mix(in srgb, palette-mix(in srgb, --First 50%, --Second 50%) 20%, --Second 80%)", "in srgb;0.8;1;in srgb;0.5;1;1;2;2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mix := tc.mix
			if got, ok := Specified("font-palette", mix); !ok || got != mix {
				t.Fatalf("specified %q, %t", got, ok)
			}
			doc, err := nethtml.Parse(strings.NewReader(`<!doctype html><style>@font-palette-values --First{font-family:One;base-palette:1} @font-palette-values --Second{font-family:One;base-palette:2}p{font-family:One;font-palette:` + mix + `}</style><p>x</p>`))
			if err != nil {
				t.Fatal(err)
			}
			for n, c := range Compute(doc) {
				if n.Data == "p" {
					c.bindPalettes("one", "")
					if c.Palette != tc.want || c.paletteName != mix {
						t.Fatalf("bound %q, computed %q", c.Palette, c.paletteName)
					}
					return
				}
			}
			t.Fatal("missing p")
		})
	}
}
