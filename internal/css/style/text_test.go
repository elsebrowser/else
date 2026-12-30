package style

import (
	"testing"

	"github.com/elsebrowser/else/internal/render/typography"
)

func TestNewlySupported(t *testing.T) {
	for _, c := range []struct {
		name, value string
		ok          bool
	}{
		{"text-box", "trim-both cap alphabetic", true}, {"text-box", "trim-start", true}, {"text-box", "normal", true},
		{"text-box", "none", true}, {"text-box", "text", true}, {"text-box", "trim-both auto", true}, {"text-box", "cap", true},
		{"text-box", "alphabetic", true}, {"text-box", "trim-both ideographic", true}, {"text-box", "cap trim-both", true},
		{"text-box-edge", "cap alphabetic", true}, {"text-box-edge", "leading", false}, {"text-box-edge", "text cap", false},
		{"mix-blend-mode", "multiply", true}, {"mix-blend-mode", "plus-lighter", true}, {"mix-blend-mode", "plus-darker", false},
		{"resize", "vertical", true}, {"resize", "none", true}, {"resize", "sideways", false},
	} {
		if got := supportsDeclaration(c.name, c.value); got != c.ok {
			t.Errorf("%s: %s supported %t", c.name, c.value, got)
		}
	}
}

func TestTextBox(t *testing.T) {
	for value, want := range map[string]Computed{
		"trim-both cap alphabetic": {TrimStart: true, TrimEnd: true, Inherited: Inherited{TextEdge: [2]string{"cap", "alphabetic"}}},
		"alphabetic":               {TrimStart: true, TrimEnd: true, Inherited: Inherited{TextEdge: [2]string{"", "alphabetic"}}},
		"ideographic":              {TrimStart: true, TrimEnd: true, Inherited: Inherited{TextEdge: [2]string{"ideographic", "ideographic"}}},
		"ex text":                  {TrimStart: true, TrimEnd: true, Inherited: Inherited{TextEdge: [2]string{"ex"}}},
		"trim-end":                 {TrimEnd: true},
		"none text":                {}, "normal": {},
	} {
		var c Computed
		apply(&c, "text-box", value, 16)
		if c.TrimStart != want.TrimStart || c.TrimEnd != want.TrimEnd || c.TextEdge != want.TextEdge {
			t.Errorf("%s: %t %t %q", value, c.TrimStart, c.TrimEnd, c.TextEdge)
		}
	}
}

func TestUnderlineSupport(t *testing.T) {
	for name, values := range map[string]map[string]bool{
		"text-underline-position":   {"auto": true, "under": true, "from-font": true, "under left": true, "right from-font": true, "inherit": true, "under from-font": false, "left right": false, "below": false},
		"text-underline-offset":     {"auto": true, "-2px": true, "20%": true, "under": false},
		"text-decoration-style":     {"solid": true, "double": true, "dotted": true, "dashed": true, "wavy": true, "inherit": true, "groove": false, "dotted dashed": false},
		"text-decoration-color":     {"red": true, "currentcolor": true, "rgb(1 2 3 / 50%)": true, "inherit": true, "reddish": false},
		"text-decoration-thickness": {"auto": true, "from-font": true, "10%": true, "2px": true, "-2px": true, "-10%": true},
	} {
		for value, want := range values {
			if got := supportsDeclaration(name, value); got != want {
				t.Errorf("%s: %s is supported %v, want %v", name, value, got, want)
			}
		}
	}
}

func TestVerticalAlignBelow(t *testing.T) {
	for value, want := range map[string]float64{"-3px": -3, "-.5em": -8, "3px": 3, "calc(1px - 4px)": -3, "auto": 0} {
		if got := styled(t, `<b id=x style="vertical-align:`+value+`">`).Raise; got != want {
			t.Errorf("%s = %v, want %v", value, got, want)
		}
	}
}

func TestSpacing(t *testing.T) {
	for _, c := range []struct {
		name, value string
		ok          bool
	}{
		{"text-spacing", "none", true}, {"text-spacing", "trim-start no-autospace", true}, {"text-spacing", "space-all ideograph-alpha", true},
		{"text-spacing", "auto trim-start", false}, {"text-spacing", "none normal", false}, {"text-autospace", "ideograph-alpha ideograph-numeric", true},
		{"text-autospace", "ideograph-alpha normal", false}, {"text-spacing-trim", "trim-both", true}, {"text-spacing-trim", "trim-end", false},
		{"word-space-transform", "space", true}, {"word-space-transform", "auto-phrase ideographic-space", true}, {"word-space-transform", "space ideographic-space", false},
	} {
		if got := supportsDeclaration(c.name, c.value); got != c.ok {
			t.Errorf("%s: %s supported %t", c.name, c.value, got)
		}
	}
	for _, c := range []struct{ name, value, space, trim, word string }{
		{"text-spacing", "none", "no-autospace", "space-all", ""},
		{"text-spacing", "trim-start", "", "trim-start", ""},
		{"text-spacing", "normal", "", "", ""},
		{"text-autospace", "initial", "no-autospace", "", ""}, {"text-autospace", "normal", "", "", ""},
		{"text-spacing-trim", "initial", "", "", ""},
		{"word-space-transform", "initial", "", "", ""},
		{"word-space-transform", "auto-phrase space", "", "", "space"},
		{"word-space-transform", "auto-phrase", "", "", ""},
	} {
		var got Computed
		apply(&got, c.name, c.value, 16)
		if got.Autospace != c.space || got.SpacingTrim != c.trim || got.WordSpace != c.word {
			t.Errorf("%s: %s is %q %q %q", c.name, c.value, got.Autospace, got.SpacingTrim, got.WordSpace)
		}
	}
	if got := ReadStyle("text-spacing-trim: space-all; text-autospace: no-autospace").String(); got != "text-spacing: none;" {
		t.Errorf("wrote %q", got)
	}
}

func TestPercentageSpacing(t *testing.T) {
	c := Computed{}
	c.Size = 40
	for _, name := range []string{"letter-spacing", "word-spacing"} {
		apply(&c, name, "calc(10px - (5% + 10%))", 16)
		if got := c.ResolvedValue(name); got != "calc(-15% + 10px)" {
			t.Errorf("%s: %s", name, got)
		}
	}
	if c.WordSpacing != 4 || c.LetterSpacing != 4 {
		t.Fatalf("spacing %v %v", c.WordSpacing, c.LetterSpacing)
	}
}

// A font without a hyphen has a hyphen-minus instead, unless the page picks one.
func TestHyphen(t *testing.T) {
	var s Inherited
	if got := s.Hyphen(); got != "\u2010" {
		t.Errorf("%q with no downloaded font", got)
	}
	s.Web = &typography.WebFont{}
	if got := s.Hyphen(); got != "-" {
		t.Errorf("%q with a font that lacks it", got)
	}
	s.HyphenMark = `"="`
	if got := s.Hyphen(); got != "=" {
		t.Errorf("%q with one that the page picks", got)
	}
}

func TestBaselineSource(t *testing.T) {
	for css, want := range map[string]string{
		"": "", "baseline-source: inherit": "first",
		"baseline-source:last;vertical-align:baseline":            "",
		"baseline-source:last;vertical-align:2px":                 "",
		"vertical-align:top;baseline-source:last":                 "last",
		"baseline-source:first;baseline-source:invalid":           "first",
		"baseline-source:first!important;vertical-align:baseline": "first",
	} {
		if got := styled(t, `<div style="baseline-source:first"><b id=x style="`+css+`">`).BaselineSource; got != want {
			t.Errorf("%s: got %q, want %q", css, got, want)
		}
	}
}

func TestBaselineShift(t *testing.T) {
	for _, tc := range []struct {
		css, shift, source string
		raise              float64
	}{
		{"baseline-shift:inherit", "sub", "", 0},
		{"baseline-shift:super;vertical-align:baseline", "", "", 0},
		{"baseline-source:first;baseline-shift:center", "center", "first", 0},
		{"vertical-align:super;baseline-shift:calc(10% - 5px)", "", "", -1},
		{"baseline-shift:sub;baseline-shift:initial", "", "", 0},
	} {
		c := styled(t, `<div style="baseline-shift:sub"><b id=x style="font:20px/2 serif;`+tc.css+`">`)
		if c.BaselineShift != tc.shift || c.Raise != tc.raise || c.BaselineSource != tc.source {
			t.Errorf("%s: shift %q, raise %v, source %q", tc.css, c.BaselineShift, c.Raise, c.BaselineSource)
		}
	}
}

func TestVerticalAlignParts(t *testing.T) {
	for in, want := range map[string]string{"0": "baseline", "baseline 0px": "baseline", "text-top first 10%": "first text-top 10%", "super middle last": "last middle super", "1em last": "last 1em"} {
		if got, ok := Specified("vertical-align", in); !ok || got != want {
			t.Errorf("%s gave %q, %t, want %q", in, got, ok, want)
		}
	}
	c := styled(t, `<b id=x style="vertical-align:super middle last;alignment-baseline:central">`)
	if c.BaselineSource != "last" || c.Vertical != "central" || c.BaselineShift != "super" {
		t.Errorf("got %s %s %s", c.BaselineSource, c.Vertical, c.BaselineShift)
	}
}

func TestInitialLetter(t *testing.T) {
	for input, want := range map[string][2]float64{"normal": {}, "2.5": {2.5, 2}, "raise 3": {3, 1}, "3 drop": {3, 3}, "1.5 4": {1.5, 4}, "1.23 calc(45.6)": {1.23, 46}} {
		c := styled(t, `<div id=x style="initial-letter:`+input+`">`)
		if c.InitialSize != want[0] || c.InitialSink != want[1] {
			t.Errorf("%s: size %v sink %v", input, c.InitialSize, c.InitialSink)
		}
	}
}
