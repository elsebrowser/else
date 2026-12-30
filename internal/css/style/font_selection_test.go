package style

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/typography"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestFontWeightPreference(t *testing.T) {
	for _, tc := range []struct{ want, first, second, chosen int }{
		{350, 200, 400, 200}, {400, 300, 500, 500}, {450, 400, 500, 500}, {500, 400, 550, 400}, {550, 500, 700, 700}, {700, 700, 900, 700},
	} {
		c := Computed{Inherited: Inherited{Families: "test", Weight: tc.want}}
		styles := Map{nil: c}
		key := FontKey{Family: "test"}
		fonts := Fonts{}
		for _, weight := range []int{tc.first, tc.second} {
			fonts[key] = append(fonts[key], FaceRange{Min: weight, Max: weight, Font: &typography.WebFont{}})
		}
		styles.BindFonts(fonts)
		if got := styles[nil].WebWeight; got != tc.chosen {
			t.Errorf("request %d from %d and %d: got %d want %d", tc.want, tc.first, tc.second, got, tc.chosen)
		}
	}
}

func TestRebindLateFontAfterMissingFamily(t *testing.T) {
	styles := Map{nil: Computed{Inherited: Inherited{Families: "missing,late,initial", Weight: 400}}}
	initial, late := &typography.WebFont{}, &typography.WebFont{}
	fonts := Fonts{FontKey{Family: "initial"}: {{Min: 400, Max: 400, Font: initial}}}
	styles.BindFonts(fonts)
	if styles[nil].Web != initial {
		t.Fatal("fallback missing")
	}
	fonts[FontKey{Family: "late"}] = []FaceRange{{Min: 400, Max: 400, Font: late}}
	styles.BindFonts(fonts)
	if styles[nil].Web != late {
		t.Fatal("stale fallback prevented late face selection")
	}
}

func TestFontSubsets(t *testing.T) {
	latin, cyrillic := &typography.WebFont{}, &typography.WebFont{}
	fonts := Fonts{FontKey{Family: "sample"}: {
		{Min: 400, Max: 400, Font: latin, Coverage: ParseUnicodeRanges("U+00??, U+131")},
		{Min: 400, Max: 400, Font: cyrillic, Coverage: ParseUnicodeRanges("u+0400-045f")},
	}}
	styles := Map{}
	expected := map[*nethtml.Node]*typography.WebFont{}
	for text, want := range map[string]*typography.WebFont{"Resources": latin, "ı": latin, " «Привет»": cyrillic, "日本": nil} {
		n := &nethtml.Node{Type: nethtml.ElementNode}
		n.AppendChild(&nethtml.Node{Type: nethtml.TextNode, Data: text})
		c := Computed{Inherited: Initial()}
		c.Families = "sample"
		styles[n] = c
		expected[n] = want
	}
	styles.BindFonts(fonts)
	for n, want := range expected {
		if styles[n].Web != want {
			t.Errorf("wrong subset for %q", n.FirstChild.Data)
		}
	}
	if !ParseUnicodeRanges("U+10FFFF").Contains('\U0010FFFF') {
		t.Error("rejected maximum Unicode code point")
	}
	for _, bad := range []string{"U+110000-110001", "U+1?0", "U+110000", "U+FF-00", "U+", "U+00, invalid"} {
		if ParseUnicodeRanges(bad) != nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestFontSmoothing(t *testing.T) {
	for decl, want := range map[string]string{
		"": "antialiased", "bad-value": "antialiased", "inherit": "antialiased", "unset": "antialiased",
		"initial": "auto", "auto": "auto", "subpixel-antialiased": "subpixel-antialiased",
	} {
		c := paragraphStyle(t, `<style>@supports (-webkit-font-smoothing: antialiased) {body{-webkit-font-smoothing:antialiased}}p{-webkit-font-smoothing:`+decl+`}</style><p>Testing</p>`)
		if !strings.Contains(c.CSS(), "-webkit-font-smoothing: "+want+";") {
			t.Errorf("%q got %q want %s", decl, c.Smoothing, want)
		}
	}
}

func TestSharedFaceSelection(t *testing.T) {
	normal, other, fallback := &typography.WebFont{}, &typography.WebFont{}, &typography.WebFont{System: true}
	fonts := Fonts{
		{Family: "sample", Italic: true}: {
			{Min: 400, Max: 700, Font: normal, Upright: true},
			{Min: 400, Max: 700, Font: other, Stretch: [2]float64{75, 75}},
		},
		{Family: "system", Italic: true}: {{Min: 400, Max: 400, Font: fallback}},
	}
	var cache font.Choices
	bind := func(size, stretch float64, plain bool) Computed {
		c := Computed{Inherited: Initial()}
		c.Families, c.Italic, c.Weight, c.Stretch, c.Size = "sample, system", true, 500, stretch, size
		c.plainOptical = plain
		if plain {
			c.synthesisStyle = "none"
		}
		if !fonts.bind(&cache, &c, func(UnicodeRanges, bool) rune { t.Fatal("unrestricted face sampled text"); return 0 }) {
			t.Fatal("no match")
		}
		return c
	}
	a, b := bind(12, 100, false), bind(18, 100, true)
	if len(cache) != 1 || a.Web != normal || b.Web != normal || a.Next != fallback || b.Next != fallback || a.WebWeight != 500 || !a.Slant || b.Slant || a.OpticalSize != 12 || b.OpticalSize != 0 {
		t.Fatal("shared choice lost local font properties")
	}
	if bind(12, 75, false).Web != other || len(cache) != 2 {
		t.Fatal("stretch did not select a different face")
	}
}

// Elements whose look is in every browser's own style sheet.
func TestRelativeKeywordSteps(t *testing.T) {
	page, err := html.Parse([]byte(`<div style="font-size:x-small"><span style="font-size:larger"><span style="font-size:smaller">x</span></span></div>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	var got []float64
	for n := range page.DOM.Descendants() {
		if n.DataAtom == atom.Span {
			got = append(got, styles[n].Size)
		}
	}
	if !slices.Equal(got, []float64{13, 10}) {
		t.Errorf("relative sizes %v, want [13 10]", got)
	}
}

func TestSmallAndBig(t *testing.T) {
	page, err := html.Parse([]byte(`<small>a<small>b</small></small><big>c</big><abbr title=x>d</abbr><font face=Courier>e</font>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	var got []string
	for n := range page.DOM.Descendants() {
		if c := styles[n]; n.FirstChild != nil {
			switch n.DataAtom {
			case atom.Small, atom.Big, atom.Abbr, atom.Font:
				got = append(got, fmt.Sprintf("%.2f %s %v", c.Size, c.Families, c.Underline))
			}
		}
	}
	want := []string{"13.33  false", "11.11  false", "19.20  false", "16.00  true", "16.00 Courier false"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// Text that the first file's rule leaves out goes to the file of the same
// family that has it, or else to the next family.
func TestSecondFont(t *testing.T) {
	latin, cyrillic, other := new(typography.WebFont), new(typography.WebFont), new(typography.WebFont)
	fonts := Fonts{
		FontKey{Family: "split"}: {
			{Min: 400, Max: 400, Font: latin, Coverage: ParseUnicodeRanges("U+00??")},
			{Min: 400, Max: 400, Font: cyrillic, Coverage: ParseUnicodeRanges("U+0400-045f")},
		},
		FontKey{Family: "other"}: {{Min: 400, Max: 400, Font: other}},
	}
	for _, test := range []struct {
		text      string
		web, then *typography.WebFont
	}{
		{"Hello мир", latin, cyrillic},
		{"мир", cyrillic, latin}, // for the spaces
		{"Hello", latin, other},
		{"Hello 漢", latin, other},
	} {
		n := &nethtml.Node{Type: nethtml.ElementNode}
		n.AppendChild(&nethtml.Node{Type: nethtml.TextNode, Data: test.text})
		c := Computed{}
		c.Families, c.Weight = "split, other", 400
		styles := Map{n: c}
		styles.BindFonts(fonts)
		if got := styles[n]; got.Web != test.web || got.Then != test.then {
			t.Errorf("%q: wrong fonts", test.text)
		}
	}
}

func TestDescriptorMath(t *testing.T) {
	if n, ok := wholeNumber("calc(-5 / 2)"); !ok || n != -2 {
		t.Errorf("integer descriptor: %v, valid %t", n, ok)
	}
	if _, ok := wholeNumber("1.5"); ok {
		t.Error("accepted a fractional literal")
	}
	if n, ok := font.Weight("calc(500 * sign(25%))"); !ok || n != 500 {
		t.Errorf("weight: %v, valid %t", n, ok)
	}
	if _, ok := font.Weight("min(400px, 500px)"); ok {
		t.Error("accepted a length as a weight")
	}
}
