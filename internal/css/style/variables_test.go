package style

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestTypedPropertyFontCycle(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<style>
@property --size { syntax: "<length>"; inherits: false; initial-value: 0px }
html { font-size: 30px }
p { --size: calc(10px * (2em / 1em)); font-size: var(--size); width: var(--size) }
</style><p>x`))
	if err != nil {
		t.Fatal(err)
	}
	styles, _ := ComputePage(root, sheet.Sheets{}, 800)
	for n, c := range styles {
		if n.Data == "p" && (c.Size != 30 || c.Width.CSS() != "20px") {
			t.Errorf("font size %v and width %s, want 30 and 20px", c.Size, c.Width.CSS())
		}
	}
}

func TestTypedPropertyColour(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<style>
@property --ink { syntax: "<color>"; inherits: true; initial-value: rgba(0,0,0,.88) }
p { color: var(--ink) } b { --ink: rgb(90 80 70 / 50%); color: var(--ink) }
</style><p>x<b>y`))
	if err != nil {
		t.Fatal(err)
	}
	styles, _ := ComputePage(root, sheet.Sheets{}, 800)
	want := map[string]color.NRGBA{"p": {A: 224}, "b": {R: 90, G: 80, B: 70, A: 128}}
	for n, c := range styles {
		if ink, ok := want[n.Data]; ok && c.writtenColour != ink {
			t.Errorf("%s is %v, want %v", n.Data, c.writtenColour, ink)
		}
	}
}

func TestComputedVariableEdges(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
		p { color: red; -\2d a: green; color: var(--a) }
		div { color: red; color-scheme: dark; background-color: light-dark(red, green) }
		b { border-inline: medium solid var(--a, blue); text-decoration: solid underline var(--a, blue) }
		i { color: red; color: { [ var(--a) ] } }
	</style><body style="color: green"><p>x</p><div>x</div><b>x</b><i>x</i>`))
	if err != nil {
		t.Fatal(err)
	}
	green, _ := Colour("green")
	for n, c := range Compute(page.DOM) {
		switch n.DataAtom {
		case atom.P, atom.I:
			if c.Colour != green {
				t.Errorf("%s colour is %v", n.Data, c.Colour)
			}
		case atom.Div:
			if c.Background != green {
				t.Errorf("dark scheme background is %v", c.Background)
			}
		case atom.B:
			if b := c.Borders; b[1].Style != "solid" || b[3].Style != "solid" || b[0].Style == "solid" || !c.Underline {
				t.Errorf("borders %v underline %v", b, c.Underline)
			}
		}
	}
}

func TestVariableRollback(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
        @layer base { p { --ink: green; padding-left: 6px } }
        @layer theme { p { --ink: red; padding-left: 10px }
            p { --ink: var(--missing, revert-layer); padding-left: var(--missing, revert-layer) } }
        p { --x: good }
        p { --x: var(--missing, revert-rule); color: var(--ink); --empty: ; --gone: var(--empty) initial }
    </style><p>text</p>`))
	if err != nil {
		t.Fatal(err)
	}
	green, _ := Colour("green")
	for n, c := range Compute(page.DOM) {
		if n.DataAtom != atom.P {
			continue
		}
		if c.Colour != green || c.Padding[3].Evaluate(0) != 6 || c.Variable("--x") != "good" || c.Variable("--gone") != "" || c.Variable("--empty") != " " {
			t.Errorf("colour %v padding %v variables %q %q %q", c.Colour, c.Padding, c.Variable("--x"), c.Variable("--gone"), c.Variable("--empty"))
		}
	}
}

func TestVariableStyleText(t *testing.T) {
	for _, bad := range []string{"var()", "var({}, 10px)", "var(--n {--x})", "var(--n, {1px} 2px)"} {
		if _, ok := Specified("width", bad); ok {
			t.Errorf("accepted %s", bad)
		}
	}
	for input, want := range map[string]string{
		"margin:var(--x) !important; margin-top:2px": "margin: var(--x) !important;",
		"margin:var(--x);margin-top:2px":             "margin-right: ; margin-bottom: ; margin-left: ; margin-top: 2px;",
		"color: /*a*/ var(--x) /*b*/ var(--y)":       "color: var(--x) /*b*/ var(--y);",
	} {
		if got := ReadStyle(input).CSSText(); got != want {
			t.Errorf("%s = %q, want %q", input, got, want)
		}
	}
}

func TestSVGVariablePresentation(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
        svg { --paint: url(#MyGradient) gold; --mode: rl-tb; --aspect: 8 }
        rect { writing-mode:var(--mode); font-size-adjust:var(--aspect); pointer-events:visibleStroke }
    </style><svg><rect fill="var(--paint)" stroke="currentColor" /></svg><p>text</p>`))
	if err != nil {
		t.Fatal(err)
	}
	styles, _ := CompileViewport(page.DOM, nil, 800, 600).All()
	found := false
	for n, c := range styles {
		if n.Data == "p" && (c.Families != "" || c.Declared("writing-mode") != "horizontal-tb" || c.Declared("pointer-events") != "auto") {
			t.Error("SVG defaults leaked into HTML")
		}
		if n.Data != "rect" {
			continue
		}
		found = true
		for name, want := range map[string]string{"fill": "url(#MyGradient) gold", "writing-mode": "rl-tb", "font-size-adjust": "8", "pointer-events": "visibleStroke"} {
			if got := c.Declared(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		if c.Adjust.Value > fontAspects.High || c.Sideways {
			t.Error("presentation serialization changed layout bounds or direction")
		}
	}
	if !found {
		t.Fatal("missing SVG shape")
	}
}

func TestPropertyStatement(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<style>
 @property --side <length>: 10vw;
 @property --ink type(<color> | auto): green;
 p{margin-left:var(--side);color:var(--ink)}
 </style><p>test`))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{400, 800} {
		styles, _ := ComputePage(root, sheet.Sheets{}, w)
		for n, c := range styles {
			if n.DataAtom == atom.P && (c.Margin[3].Pixels(0) != w/10 || c.Colour.G != 128) {
				t.Errorf("at %dpx, margin %v colour %v", w, c.Margin[3], c.Colour)
			}
		}
	}
}

func TestRegisteredCycleFallbacks(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<style>
 @property --x {syntax:"<length>";initial-value:3px;inherits:false}
 p{--x:2em;--y:var(--x);font-size:var(--y,42px);margin:var(--x) var(--y,5px);padding:env(unknown,calc(1px + 2px))}
 </style><p>test`))
	if err != nil {
		t.Fatal(err)
	}
	styles, _ := ComputePage(root, sheet.Sheets{}, 800)
	for n, c := range styles {
		if n.DataAtom == atom.P && (c.Size == 42 || c.Margin[0].Pixels(0) != 3 || c.Margin[1].Pixels(0) != 5 || c.Padding[0].Pixels(0) != 3) {
			t.Errorf("size %v margins %v padding %v", c.Size, c.Margin, c.Padding)
		}
	}
}

func TestSharedVariables(t *testing.T) {
	doc, err := nethtml.Parse(strings.NewReader(`<!doctype html><style>
		* { --a: 1px; --b: 2px !important; --c: attr(data-c); --d: 4px; --e: var(--a) }
		.x { --a: 10px; --b: 20px; --c: 30px }
		</style><p id=one data-c=first></p><p id=two data-c=second style="--d: 40px"><i id=in></i></p><p id=three class=x data-c=third></p>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(doc)
	want := map[string]string{
		"one":   `1px 2px "first" 4px 1px`,
		"two":   `1px 2px "second" 40px 1px`,
		"in":    `1px 2px  4px 1px`,
		"three": `10px 2px 30px 4px 10px`,
	}
	for n := range doc.Descendants() {
		id, _ := state.Attr(n, "id")
		if id == "" {
			continue
		}
		c := styles[n]
		var got []string
		for _, name := range []string{"--a", "--b", "--c", "--d", "--e"} {
			got = append(got, c.ExpandVariables("var("+name+")"))
		}
		if id == "in" {
			got[2] = strings.Trim(got[2], `"`)
		}
		if got := strings.Join(got, " "); got != want[id] {
			t.Errorf("#%s has %s, want %s", id, got, want[id])
		}
		if names := c.VariableNames(); len(names) != 5 {
			t.Errorf("#%s lists %v", id, names)
		}
	}
}

// Tailwind sets over a hundred variables on every element.
func BenchmarkVariablesOnEveryElement(b *testing.B) {
	var page strings.Builder
	page.WriteString("<!doctype html><style>*,::before,::after{")
	for i := range 128 {
		fmt.Fprintf(&page, "--tw-%d:0;", i)
	}
	page.WriteString("}</style>")
	for range 1000 {
		page.WriteString("<p>")
	}
	doc, err := nethtml.Parse(strings.NewReader(page.String()))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		Compute(doc)
	}
}
