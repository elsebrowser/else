package style

import (
	"reflect"
	"testing"
)

func TestSpecifiedValues(t *testing.T) {
	for _, test := range []struct{ name, value, want string }{
		{"left", "calc(anchor(--a left, 0))", "anchor(--a left, 0px)"},
		{"width", "anchor-size(--a, anchor-size(--b height))", "anchor-size(--a, anchor-size(--b height))"},
		{"width", "calc(2 * anchor(--a left))", ""},
		{"left", "anchor(--a left, anchor(invalid))", ""},
		{"animation-timeline", "scroll(block nearest), scroll(inline nearest), view(auto block), view(y auto auto)", "scroll(), scroll(inline), view(), view(y)"},
		{"view-timeline-inset", "1px 1px, auto auto, 2px 3px", "1px, auto, 2px 3px"},
		{"color", "#000000", "rgb(0, 0, 0)"},
		{"color", "RED", "red"},
		{"color", "currentColor", "currentcolor"},
		{"color", "#0008", "rgba(0, 0, 0, 0.533)"},
		{"color", "#00", ""},
		{"color", "red blue", ""},
		{"width", "0", "0px"},
		{"width", ".50EM", "0.5em"},
		{"width", "-1px", ""},
		{"width", "10", ""},
		{"width", "calc(1px + 2px)", "calc(3px)"},
		{"width", "var(--x)", "var(--x)"},
		{"width", "INHERIT", "inherit"},
		{"max-width", "auto", ""},
		{"max-width", "none", "none"},
		{"margin", "1px 2px 1px 2px", "1px 2px"},
		{"margin", "1px inherit", ""},
		{"border", "green double thin", "thin double green"},
		{"border", "none", "none"},
		{"border", "1px 2px", ""},
		{"box-shadow", "inset 1px 2px red, 0 0 0 3px #fff", "red 1px 2px inset, rgb(255, 255, 255) 0px 0px 0px 3px"},
		{"text-shadow", "10px 20px 30px lime", "lime 10px 20px 30px"},
		{"flex", "none", "0 0 auto"},
		{"flex", "1", "1 1 0%"},
		{"flex", "1 2 0", "1 2 0px"},
		{"flex", "0px 0", "0 1 0px"},
		{"flex-flow", "nowrap", "row"},
		{"flex-flow", "wrap row", "wrap"},
		{"font-family", "\"A B\", Serif", "A B, serif"},
		{"font-family", "A 5-0, serif", ""},
		{"font-family", "\"Serif\", '3 D'", "\"Serif\", \"3 D\""},
		{"font-family", "a, default b", "a, default b"},
		{"font-family", "a, default", ""},
		{"font", "normal medium/normal sans-serif", "medium sans-serif"},
		{"font", "italic bold 12px/1.5 Arial, sans-serif", "italic bold 12px / 1.5 Arial, sans-serif"},
		{"box-sizing", "BORDER-BOX", "border-box"},
		{"box-sizing", "padding-box", ""},
		{"border-radius", "2px 3px 4px 5px / 6% 7%", "2px 3px 4px 5px / 6% 7%"},
		{"border-radius", "1px /", ""},
		{"background", "none, none, red", "none, none, red"},
		{"background", "red, none", ""},
		{"background", "url(x) center / cover no-repeat fixed border-box padding-box red", `url("x") center center / cover no-repeat fixed border-box padding-box red`},
		{"background", "repeat no-repeat", "repeat-x"},
		{"background-size", "auto auto", "auto"},
		{"mask", "url(x) center / cover no-repeat border-box no-clip exclude alpha", `url("x") center center / cover no-repeat border-box no-clip exclude alpha`},
		{"mask", "none, red", ""},
		{"mask-repeat", "no-repeat repeat, round round", "repeat-y, round"},
		{"background-position", "center left", "left center"},
		{"background-position", "right 7% 50%", ""},
		{"background-size", "1px", "1px auto"},
		{"background-image", "linear-gradient(red 0, blue)", "linear-gradient(red 0px, blue)"},
		{"background-image", "linear-gradient(to bottom, red, blue)", "linear-gradient(red, blue)"},
		{"background-image", "url(a.png)", "url(\"a.png\")"},
		{"content", "\"a\\\nb\"", "\"ab\""},
		{"background-image", "linear-gradient(10deg red, blue)", ""},
		{"grid-row", "span 2", "span 2"},
		{"grid-template-columns", "repeat(auto-fill, minmax(10px, 1fr)) [end]", "repeat(auto-fill, minmax(10px, 1fr)) [end]"},
		{"flex", "0 2 3", ""},
		{"width", "calc(min(1em, 21px) * 2", "calc(2 * min(1em, 21px))"},
		{"width", "calc(1px))", ""},
		{"grid-template-rows", "subgrid", "subgrid"},
		{"grid-template-rows", "subgrid [a]", "subgrid [a]"},
		{"filter", "grayscale(300%) blur(0)", "grayscale(100%) blur(0px)"},
		{"background", "url(a.png) no-repeat, red", "url(\"a.png\") no-repeat, red"},
		{"background", "red, blue", ""},
		{"display", "inline flow-root", "inline-block"},
		{"display", "-webkit-box", "-webkit-box"},
		{"display", "inline none", ""},
		{"transform", "scale(250%) rotate(0)", "scale(2.5) rotate(0deg)"},
		{"transform", "translate(1px 2px)", ""},
		{"translate", "100px 0px", "100px"},
		{"rotate", "0 -1 0 400grad", "y -400grad"},
		{"scale", "100% 100% 1", "1"},
		{"opacity", "-100%", "-1"},
		{"aspect-ratio", "16", "16 / 1"},
		{"contain-intrinsic-size", "1px auto 1px", "1px auto 1px"},
		{"contain-intrinsic-size", "auto 1px auto 1px", "auto 1px"},
		{"border-radius", "1px 1px / 1px", "1px"},
		{"grid-area", "i / auto / i / auto", "i / auto"},
		{"place-items", "stretch stretch", "stretch"},
		{"justify-content", "first baseline", ""},
		{"transition", "opacity .3s ease, all 1s", "opacity 0.3s, 1s"},
		{"transition", "ease 1s", "1s"},
		{"animation", "none", "none"},
		{"animation", "spin 1s infinite linear", "1s linear infinite spin"},
		{"animation", "none forwards", "none forwards"},
		{"animation", "ease 1s ease", "1s ease ease"},
		{"animation", "normal 1s", "1s"},
		{"content", "counter(a, dECiMaL)", "counter(a)"},
		{"counter-reset", "chapter", "chapter 0"},
		{"list-style", "disc outside none", "outside"},
		{"white-space", "collapse", "normal"},
		{"text-decoration", "solid", "none"},
		{"z-index", "1.5", ""},
		{"z-index", "+3", "3"},
		{"--x", "A  b", "A  b"},
		{"not-checked", "ANY thing", "ANY thing"},
	} {
		got, ok := Specified(test.name, test.value)
		if ok != (test.want != "") || ok && got != test.want {
			t.Errorf("%s: %s = %q, %v; want %q", test.name, test.value, got, ok, test.want)
		}
	}
}

func TestCombinedDigitCount(t *testing.T) {
	for _, v := range []string{"calc(3 * 1.0)", "calc(2e0 + 1)", "calc(4 / 2.0)", "calc(2*(1.0 + 1))"} {
		if got, ok := Specified("text-combine-upright", "digits "+v); ok {
			t.Errorf("accepted %s as %s", v, got)
		}
	}
	for _, v := range []string{"calc(2 * 2)", "calc(6 / 2)", "calc(1 + 1)"} {
		if _, ok := Specified("text-combine-upright", "digits "+v); !ok {
			t.Errorf("rejected %s", v)
		}
	}
}

func FuzzSpecified(f *testing.F) {
	f.Add("font", "italic bold 12px/1.5 \"A\", serif")
	f.Add("background", "url(a) 1px / 2px, red")
	f.Fuzz(func(t *testing.T, name, value string) {
		text, ok, known := standardValue(name, value)
		if !ok || !known {
			return
		}
		again, ok, _ := standardValue(name, text)
		if !ok || again != text {
			t.Fatalf("%s: %q gives %q, which gives %q, %v", name, value, text, again, ok)
		}
	})
}

func TestFlowSides(t *testing.T) {
	for _, name := range []string{"justify-content", "align-content", "align-items", "align-self", "justify-self"} {
		for _, side := range []string{"start", "end"} {
			var flow, flex Computed
			apply(&flow, name, "flow-"+side, 16)
			apply(&flex, name, "flex-"+side, 16)
			if !reflect.DeepEqual(flow, flex) || reflect.DeepEqual(flow, Computed{}) {
				t.Errorf("%s: flow-%s is not flex-%s", name, side, side)
			}
		}
	}
}

// Walk each shared or recursive rule once, checking that every reference
// was initialized and that each property has a matcher.
func TestGrammarDefinitions(t *testing.T) {
	for name, p := range properties {
		switch name {
		case "all", "grid-lanes", "border-image":
			continue // handled by Specified
		}
		if !p.Rule.Complete() {
			t.Errorf("%s has an incomplete rule", name)
		}
	}
	for name, g := range descriptorGrammars {
		if !g.Complete() {
			t.Errorf("%s has an incomplete rule", name)
		}
	}
}
