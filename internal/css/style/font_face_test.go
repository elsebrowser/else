package style

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	nethtml "golang.org/x/net/html"
)

func TestFaceStyleMatching(t *testing.T) {
	face := func(value string) FaceRange {
		return FaceRange{Min: 400, Max: 400, Font: &typography.WebFont{}, Style: font.FaceStyleOf(value)}
	}
	normal, italic, oblique := face("normal"), face("italic"), face("oblique")
	both := Fonts{{Family: "a"}: {normal}, {Family: "a", Italic: true}: {italic}}
	leaning := Fonts{{Family: "a"}: {normal}, {Family: "a", Italic: true}: {oblique}}
	only := Fonts{{Family: "a", Italic: true}: {italic}}
	for _, test := range []struct {
		fonts     Fonts
		style     string
		synthesis string
		want      FaceRange
		slant     bool
	}{
		{both, "normal", "", normal, false},
		{both, "italic", "", italic, false},
		{both, "oblique", "", normal, true},
		{both, "oblique", "none", normal, false},
		{leaning, "italic", "", oblique, false},
		{leaning, "italic", "oblique-only", normal, false},
		{only, "normal", "", italic, false},
		{only, "oblique", "", italic, false},
	} {
		c := Computed{Inherited: Initial()}
		c.Families, c.Weight, c.synthesisStyle = "a", 400, test.synthesis
		c.slope, c.oblique = font.Slope(test.style)
		c.Italic = c.slope != 0
		if !test.fonts.bind(nil, &c, font.SpaceSample) || c.Web != test.want.Font || c.Slant != test.slant {
			t.Errorf("%s with synthesis %q: wrong face, or slant %v", test.style, test.synthesis, c.Slant)
		}
	}
}

func TestFontDescriptors(t *testing.T) {
	for _, test := range [][3]string{
		{"@font-face", "src: local(two idents)", `src: local("two idents");`},
		{"@font-face", "src: local(a), url(b)", `src: local("a"), url("b");`},
		{"@font-palette-values", "font-family: a, serif", ""},
		{"@font-palette-values", "font-family: a, b", "font-family: a, b;"},
		{"@font-palette-values", "base-palette: sibling-index()", ""},
		{"@font-palette-values", "override-colors: 0 canvas", ""},
		{"@font-palette-values", "override-colors: 0 color-mix(in lch, red, currentcolor)", ""},
		{"@font-palette-values", "override-colors: 0 red", "override-colors: 0 red;"},
	} {
		if got := ReadRule(test[0], test[1]).String(); got != test[2] {
			t.Errorf("%s { %s } = %q", test[0], test[1], got)
		}
	}
}

func TestFontMetricsChanged(t *testing.T) {
	f, err := opentype.Parse(gomono.TTF)
	if err != nil {
		t.Fatal(err)
	}
	fonts := Fonts{FontKey{Family: "test"}: {{Font: typography.NewStaticFont(f, gomono.TTF, 0), Min: 400, Max: 400}}}
	a := resolver{}
	defer func() { a.faces.Close() }()
	parent := Computed{Inherited: Initial()}
	parent.Families = "Test"
	c := Computed{Inherited: Initial()}
	a.relative("ch", &c, &parent, &parent, 16)
	m := Map{nil: c}
	if m.FontMetricsChanged(Fonts{FontKey{Family: "other"}: nil}) {
		t.Fatal("unrelated font changed lengths")
	}
	if !m.FontMetricsChanged(fonts) {
		t.Fatal("missed change to parent's zero width")
	}
	a.bound = fonts
	c.fontMeasure = nil
	a.relative("ch", &c, &parent, &parent, 16)
	if (Map{nil: c}).FontMetricsChanged(fonts) {
		t.Fatal("same advance triggered cascade")
	}
	parent.Line.Set = true
	a.relative("lh", &c, &parent, &parent, 16)
	if c.fontMeasure == remeasureAll {
		t.Fatal("explicit line height depends on font")
	}
	a.relative("ex", &c, &parent, &parent, 16)
	if !(Map{nil: c}).FontMetricsChanged(fonts) {
		t.Fatal("missing multi-unit fallback")
	}
}

func TestInitialSystemMetrics(t *testing.T) {
	key := FontKey{Family: "system-ui"}
	faces := key.SystemFace()
	if faces == nil {
		t.Skip("platform has no system UI face")
	}
	root, err := nethtml.Parse(strings.NewReader(`<!doctype html><p style="font-family:Example, system-ui;font-size:14px;width:calc(10ch + 1px)">text</p>`))
	if err != nil {
		t.Fatal(err)
	}
	cache := RenderCache{Initial: true}
	run, _ := cache.Compile(root, nil, 800, 600, nil, nil, false)
	m, _ := run(nil)
	fonts := Fonts{key: faces}
	if m.FontMetricsChanged(fonts) {
		t.Fatal("binding the same system fallback would repeat the cascade")
	}
	f, err := opentype.Parse(gomono.TTF)
	if err != nil {
		t.Fatal(err)
	}
	fonts[FontKey{Family: "example"}] = []FaceRange{{Font: typography.NewStaticFont(f, gomono.TTF, 0), Min: 400, Max: 400}}
	if !m.FontMetricsChanged(fonts) {
		t.Fatal("missed replacement of the system fallback by the author font")
	}
	updated, _ := run(fonts)
	if updated.FontMetricsChanged(fonts) {
		t.Fatal("the new cascade did not use the author font")
	}
}
