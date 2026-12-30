package style

import (
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"

	"golang.org/x/net/html"
)

func TestShorthands(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want map[string]string
	}{
		{"position-try: most-height flip-x --Foo, top left", map[string]string{"position-try-order": "most-height", "position-try-fallbacks": "--Foo flip-x, left top"}},
		{"position-try: most-height, flip-x", map[string]string{"position-try": ""}},
		{"flex-flow: balance wrap-reverse column", map[string]string{"flex-wrap": "wrap-reverse balance", "flex-flow": "column wrap-reverse balance"}},
		{"flex-flow: row wrap balance", map[string]string{"flex-flow": "balance"}},
		{"border-image: fill 10% 20% / / 2px round", map[string]string{"border-image-slice": "10% 20% fill", "border-image-width": "1", "border-image-outset": "2px", "border-image-repeat": "round"}},
		{"margin: 1px 2px", map[string]string{"margin-top": "1px", "margin-left": "2px"}},
		{"margin: 1px 2px; margin-left: 3px", map[string]string{"margin": "1px 2px 1px 3px"}},
		{"margin-top: 1px; margin-right: 1px; margin-bottom: 1px", map[string]string{"margin": ""}},
		{"margin: 1px; margin-left: 2px !important", map[string]string{"margin": ""}},
		{"margin: inherit", map[string]string{"margin-top": "inherit"}},
		{"margin: inherit; margin-top: 1px", map[string]string{"margin": ""}},
		{"margin: var(--x)", map[string]string{"margin-top": "", "margin": "var(--x)"}},
		{"margin: var(--x); margin-top: 1px", map[string]string{"margin": ""}},
		{"border: 1px solid red", map[string]string{"border-left-color": "red", "border-image-source": "none"}},
		{"border: 1px solid red; border-top-width: 2px", map[string]string{"border": "", "border-width": "2px 1px 1px"}},
		{"offset: ray(45deg) 20px auto / 10px 30px", map[string]string{"offset-anchor": "10px 30px", "offset-position": "normal", "offset-path": "ray(45deg)", "offset-distance": "20px", "offset-rotate": "auto"}},
		{"offset: auto; offset-distance: 3px", map[string]string{"offset": "auto none 3px"}},
		{"marker: none; marker-mid: url(#m)", map[string]string{"marker": "", "marker-start": "none", "marker-end": "none"}},
		{"border: none", map[string]string{"border": "none"}},
		{"border-radius: 1px 2px / 3px", map[string]string{"border-top-right-radius": "2px 3px", "border-radius": "1px 2px / 3px"}},
		{"background: url(a) center / cover no-repeat, red", map[string]string{"background-size": "cover, auto", "background-color": "red"}},
		{`background: url("support/green.png") 40% / 10em gray round fixed border-box`, map[string]string{"background-image": `url("support/green.png")`, "background-repeat": "round", "background-attachment": "fixed", "background-origin": "border-box"}},
		{"background: red", map[string]string{"background": "red"}},
		{"background: red; background-image: none, none", map[string]string{"background": ""}},
		{"font: italic bold 12px/2 Arial, serif", map[string]string{"line-height": "2", "font-family": "Arial, serif", "font": "italic bold 12px / 2 Arial, serif"}},
		{"font: 12px a; font-kerning: none", map[string]string{"font": ""}},
		{"font: small-caps 20%/1.2 a", map[string]string{"font": "small-caps 20% / 1.2 a"}},
		{"font: 12px a; font-stretch: 50%", map[string]string{"font": "ultra-condensed 12px a", "font-width": "50%"}},
		{"font: 12px a; font-stretch: calc(50%)", map[string]string{"font": "ultra-condensed 12px a", "font-width": "calc(50%)"}},
		{"font: 12px a; font-stretch: calc(50% + 1% * sign(1em - 1px))", map[string]string{"font": ""}},
		{"font: caption", map[string]string{"font-size": ""}},
		{"transition: opacity 1s 2s, color 3s", map[string]string{"transition-delay": "2s, 0s", "transition": "opacity 1s 2s, color 3s"}},
		{"view-timeline: --card x 10% 20%", map[string]string{"view-timeline-name": "--card", "view-timeline-axis": "x", "view-timeline-inset": "10% 20%"}},
		{"scroll-timeline: --page, --rail inline", map[string]string{"scroll-timeline-name": "--page, --rail", "scroll-timeline-axis": "block, inline"}},
		{"animation-range: entry 10%, 25% 75%", map[string]string{"animation-range-start": "entry 10%, 25%", "animation-range-end": "entry, 75%"}},
		{"animation: spin 1s infinite", map[string]string{"animation-name": "spin"}},
		{"animation: '0a' 1s", map[string]string{"animation-name": `\30 a`}},
		{`animation: \30 a 1s`, map[string]string{"animation-name": `\30 a`}},
		{"flex: 1", map[string]string{"flex-basis": "0%"}},
		{"flex-grow: 1; flex-shrink: 1; flex-basis: auto", map[string]string{"flex": "1 1 auto"}},
		{"list-style: none", map[string]string{"list-style-type": "none", "list-style-image": "none"}},
		{"list-style: square", map[string]string{"list-style": "square"}},
		{"grid-area: a", map[string]string{"grid-column-end": "a", "grid-area": "a"}},
		{"grid-row: 1 / span 2", map[string]string{"grid-row-end": "span 2"}},
		{"place-content: center", map[string]string{"justify-content": "center"}},
		{"grid-gap: 1px 2px", map[string]string{"column-gap": "2px"}},
		{"overflow: hidden", map[string]string{"overflow-y": "hidden"}},
		{"text-decoration: underline dotted", map[string]string{"text-decoration-style": "dotted"}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			style := ReadStyle(tc.src)
			for name, want := range tc.want {
				if got, _ := style.Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestStyleText(t *testing.T) {
	for src, want := range map[string]string{
		"MARGIN:0;color:red": "margin: 0px; color: red;",
		"margin-top:1px;margin-right:1px;color:red;margin-bottom:1px;margin-left:1px": "margin: 1px; color: red;",
		"margin:1px;margin-left:2px!important":                                        "margin-top: 1px; margin-right: 1px; margin-bottom: 1px; margin-left: 2px !important;",
		"border:1px solid red;border-top-color:blue":                                  "border-width: 1px; border-style: solid; border-color: blue red red; border-image: none;",
		"color:red;width:1px;color:blue":                                              "width: 1px; color: blue;",
		"color:red!important;color:blue":                                              "color: red !important;",
		"margin:var(--x);margin-top:1px":                                              "margin: var(--x); margin-top: 1px;",
		// Which of these wins depends on their order.
		"margin-top:1px;margin-block-start:2px;margin-right:1px;margin-bottom:1px;margin-left:1px": "margin-top: 1px; margin-block-start: 2px; margin-right: 1px; margin-bottom: 1px; margin-left: 1px;",
	} {
		got := ReadStyle(src).String()
		if got != want {
			t.Errorf("%q is written %q, not %q", src, got, want)
		}
		if again := ReadStyle(got).String(); again != got {
			t.Errorf("%q is written %q the second time", got, again)
		}
	}
	s, _ := ReadStyle("margin-left: 1px; margin-inline-start: 2px").Set("", "margin-left", "3px", false)
	if got, want := s.String(), "margin-inline-start: 2px; margin-left: 3px;"; got != want {
		t.Errorf("got %q, not %q", got, want)
	}
	if s, ok := s.Set("", "margin", "red", false); ok || len(s) != 2 {
		t.Error("an invalid value was taken")
	}
	if s, _ := ReadStyle("margin: 1px; color: red").Set("", "margin", "", false); s.String() != "color: red;" {
		t.Error("the shorthand was not removed:", s)
	}
}

func TestLogicalShorthandOrder(t *testing.T) {
	const text = "margin-inline-start: 1px; margin-block: 2px; margin-inline-end: 1px;"
	if got := ReadStyle(text).CSSText(); got != text {
		t.Errorf("serialized %q as %q", text, got)
	}
}

// Writing a style again must not change how it is painted.
func TestShorthandsPaintTheSame(t *testing.T) {
	painted := func(declarations []parser.Declaration) Computed {
		c := defaults(&html.Node{Type: html.ElementNode, Data: "p"}, Initial())
		parent := Computed{Inherited: Initial()}
		a := resolver{width: 800, height: 600, budget: 1000, bytes: 1 << 16}
		before := parser.Declarations("list-style: none; border: 3px dotted; background: url(b)")
		a.applyRules(&c, &parent, 16, []cascade.Rule{{Declarations: append(before, declarations...)}}, false)
		return c
	}
	for _, src := range []string{
		"margin: 1px 2px; margin-left: 3px", "border: none", "border: 1px solid red; border-top-width: 2px", "border-radius: 1px 2px / 3px",
		"background: red", "background: url(a) center / cover no-repeat", "font: italic bold 12px/2 Arial, serif", "flex: 2 3 10px", "flex: none",
		"border-top: thin", "border-top: green", "list-style: disc", "list-style: none", "grid-area: 1 / 2 / 3 / 4", "grid-area: a", "gap: 1px 2px", "overflow: hidden", "outline: 1px solid red",
		"text-decoration: underline",
		"align-self: center; justify-self: end", "align-items: center; justify-items: center", "align-content: center; justify-content: end",
		"flex-direction: column; flex-wrap: wrap", "row-gap: 1px; column-gap: normal", "text-wrap-mode: nowrap; text-wrap-style: balance",
		"border-block-start-width: 1px; border-block-end-width: 2px", "border-inline-start-color: red; border-inline-end-color: blue",
	} {
		if whole, again := painted(parser.Declarations(src)), painted(parser.Declarations(ReadStyle(src).String())); !reflect.DeepEqual(whole, again) {
			t.Errorf("%q is painted differently as %q", src, ReadStyle(src).String())
		}
	}
}

func FuzzStyle(f *testing.F) {
	f.Add("margin: 1px 2px; margin-left: 3px !important")
	f.Add("border: 1px solid red; border-block: var(--x); font: 12px/2 a")
	f.Add("background: url(a) 1px 2px / cover, red; animation: a 1s, b 2s")
	f.Fuzz(func(t *testing.T, src string) {
		style := ReadStyle(src)
		for _, d := range style {
			// The values of other properties are kept as they were written.
			if _, _, known := standardValue(d.Name, d.Value); !known || undetermined(d.Value) {
				t.Skip()
			}
		}
		once := style.String()
		again := ReadStyle(once).String()
		// The space that ends an escape is not needed at the end of a value.
		if strings.ReplaceAll(again, " ;", ";") != strings.ReplaceAll(once, " ;", ";") {
			t.Errorf("%q is written %q, and then %q", src, once, again)
		}
	})
}
