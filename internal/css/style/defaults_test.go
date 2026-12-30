package style

import (
	"image/color"
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html/atom"
)

func TestDocumentColorScheme(t *testing.T) {
	page, err := html.Parse([]byte(`<meta name="color-scheme" content="dark only"><body><p style="color-scheme:light">text</p>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.Body && !c.Dark || n.DataAtom == atom.P && c.Dark {
			t.Errorf("%s dark = %t", n.Data, c.Dark)
		}
	}
}

// A page that names only the dark scheme prefers it wherever it asks.
func TestPreferredColorScheme(t *testing.T) {
	for meta, want := range map[string]string{"dark": "dark", "only dark": "dark", "light": "light", "light dark": "light", "": "light"} {
		page, err := html.Parse([]byte(`<meta name="color-scheme" content="` + meta + `"><style>
			p { color: rgb(1, 1, 1); background-color: if(media(prefers-color-scheme: dark): rgb(2, 2, 2); else: rgb(1, 1, 1)) }
			@media (prefers-color-scheme: dark) { p { color: rgb(2, 2, 2) } }
		</style><style media="(prefers-color-scheme: dark)">p { border-top: 2px solid }</style>
		<body><p style="color-scheme: light dark">text</p>`))
		if err != nil {
			t.Fatal(err)
		}
		for n, c := range Compute(page.DOM) {
			if n.DataAtom != atom.P {
				continue
			}
			dark := want == "dark"
			if c.Dark != dark || (c.Colour.R == 2) != dark || (c.Background.R == 2) != dark || (c.Borders.Widths()[0] == 2) != dark {
				t.Errorf("%q: dark %t, colour %v, background %v, borders %v", meta, c.Dark, c.Colour, c.Background, c.Borders.Widths())
			}
		}
	}
}

func TestDefaultMargins(t *testing.T) {
	page, err := html.Parse([]byte(`<body><h1></h1><h3 style="font-size:10px"></h3><p style="margin-top:0"></p><blockquote></blockquote><ul><li><ol></ol></li></ul><dl><dd></dl><figure></figure>`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[atom.Atom][4]int{
		atom.Body:       {8, 8, 8, 8},
		atom.H1:         {21, 0, 21, 0},
		atom.H3:         {10, 0, 10, 0},
		atom.P:          {0, 0, 16, 0},
		atom.Blockquote: {16, 40, 16, 40},
		atom.Figure:     {16, 40, 16, 40},
		atom.Dl:         {16, 0, 16, 0},
		atom.Dd:         {0, 0, 0, 40},
		atom.Ul:         {16, 0, 16, 0},
		atom.Ol:         {},
	}
	styles := Compute(page.DOM)
	for n := range page.DOM.Descendants() {
		edges, ok := want[n.DataAtom]
		if !ok {
			continue
		}
		c := styles[n]
		for i, d := range c.Margin {
			if got := d.Pixels(100); got != edges[i] {
				t.Errorf("%s margin %d: got %d, want %d", n.Data, i, got, edges[i])
			}
		}
		if n.DataAtom == atom.Ul && c.Padding[3].Pixels(100) != 40 {
			t.Error("list indent", c.Padding[3])
		}
	}
}

func TestLinkAndTableHints(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
 a {color:red} a:link {color:green;text-decoration:none} a:visited {color:blue}
 table {width:60%;background:white} td {font-size:8.5pt;line-height:12pt}
 </style><table width="85%" bgcolor="#000"><tr><td><a>plain</a><a href="/">linked</a></td></tr></table>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		switch n.DataAtom {
		case atom.A:
			_, linked := state.Attr(n, "href")
			want, _ := Colour("red")
			if linked {
				want, _ = Colour("green")
			}
			if c.Colour != want || c.Underline {
				t.Error(n.FirstChild.Data, c)
			}
		case atom.Table:
			white, _ := Colour("white")
			if c.Width.Pixels(200) != 120 || c.Background != white {
				t.Error(c)
			}
		case atom.Td:
			if math.Abs(c.Size-34./3) > 1e-9 || c.Line.CSSPixels(c.Size) != 16 {
				t.Error(c)
			}
		}
	}
}

func TestDimensionHints(t *testing.T) {
	page, err := html.Parse([]byte(`<img width="30.5%a" height=".5" hspace="10" border="+4.2" align="absbottom"><input type=image width="40" style="width:12px"><input type=text width="40"><table width="0"><tr height="7"><td width="0"></td></tr></table>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	for n := range page.DOM.Descendants() {
		c := styles[n]
		switch n.DataAtom {
		case atom.Img:
			if !c.Width.Percent || c.Width.Value != 30.5 || c.Height.Set || c.Margin[1].Value != 10 || c.Borders[0].Width() != 4 || c.Vertical != "bottom" {
				t.Error("image hints")
			}
		case atom.Input:
			kind, _ := state.Attr(n, "type")
			if kind == "image" && c.Width.Value != 12 || kind == "text" && c.Width.Set {
				t.Errorf("%s input width: %v", kind, c.Width)
			}
		case atom.Table, atom.Td:
			if c.Width.Set {
				t.Errorf("zero width on %s", n.Data)
			}
		case atom.Tr:
			if c.Height.Value != 7 {
				t.Error("row height")
			}
		}
	}
}

func TestElementRenderingDefaults(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><input type=hidden style="display:block!important"><ol dir=rtl><li dir=ltr>test</li></ol><table><tbody hidden><tr><td></td></tr></tbody></table><hr size=10 noshade>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	for n := range page.DOM.Descendants() {
		c := styles[n]
		switch n.DataAtom {
		case atom.Input:
			if c.Display != None {
				t.Error("hidden input acquired a box")
			}
		case atom.Li:
			if c.Align != "right" || c.Bidi != "isolate" {
				t.Errorf("list item alignment %q, bidi %q", c.Align, c.Bidi)
			}
		case atom.Tbody:
			if !c.Collapsed || c.Display == None {
				t.Error("hidden row group lost its table role")
			}
		case atom.Hr:
			if c.Borders.Vertical() != 10 {
				t.Errorf("rule size %d", c.Borders.Vertical())
			}
		}
	}
}

func TestAlignAttribute(t *testing.T) {
	page, err := html.Parse([]byte(`<p id="center" align="CENTER"></p><div id="center" align="middle"></div><h2 id="right" align="right"></h2>
<p id="justify" align="justify"></p><p id="left" align="center" style="text-align:left"></p>
<table><tr><th id="center"></th></tr><tr align="right"><th id="right"></th><td id="right"></td></tr><tr align="right"><td id="left" align="left"></td></tr></table>`))
	if err != nil {
		t.Fatal(err)
	}
	styles, checked := Compute(page.DOM), 0
	for n := range page.DOM.Descendants() {
		if want, ok := state.Attr(n, "id"); ok {
			checked++
			if got := styles[n].Align; got != want {
				t.Errorf("%s: got %q, want %q", n.Data, got, want)
			}
		}
	}
	if checked != 9 {
		t.Errorf("checked %d elements", checked)
	}
}

func TestInheritedHeadingCode(t *testing.T) {
	page, err := html.Parse([]byte(`<style>h1{font:italic 24px/2 sans-serif;color:hsl(0,0%,0%)}a{color:inherit}code{font:inherit;font-size:12px;font-size:unset}</style><h1><a href="/"><code>Hello</code></a></h1>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.Code {
			black, _ := Colour("black")
			if c.Mono || c.Size != 24 || c.Bold || !c.Italic || c.Line.Pixels(24) != 48 || c.Colour != black {
				t.Fatal(c.Inherited)
			}
			return
		}
	}
	t.Fatal("no code")
}

func TestAll(t *testing.T) {
	const page = `<style>div{color:red;padding:3px} #x{--a:1px;margin:4px;border:1px solid} `
	c := styled(t, page+`#x{all:unset;width:var(--a)}</style><div><button id=x>`)
	if c.DisplayText() != "inline" || c.Borders.Widths() != [4]int{} || c.Background.A != 0 || c.Padding[0].Value+c.Padding[1].Value != 0 || !c.NoAppearance {
		t.Errorf("unset keeps the look of a button: %+v", c.Box)
	}
	if c.Colour.R != 255 || c.Width.Value != 1 || c.Cursor != "" {
		t.Error("unset must inherit, and keep custom properties and what follows it", c.Colour, c.Width, c.Cursor)
	}
	if c := styled(t, page+`#x{all:initial}</style><div><p id=x>`); c.Colour.R != 0 || c.Display != Inline || c.Margin[0].Value != 0 || !c.Margin[0].Set {
		t.Error("initial", c.Colour, c.Display, c.Margin)
	}
	if c := styled(t, page+`#x{all:revert}</style><div><h1 id=x>`); c.Display != Block || !c.Bold || c.Margin[3].Value != 0 || c.Borders.Widths() != [4]int{} {
		t.Error("revert", c.Display, c.Bold, c.Margin)
	}
	// What is important, or more specific, still wins.
	if c := styled(t, page+`p#x{all:unset} #x{height:5px!important;width:6px}</style><p id=x>`); c.Height.Value != 5 || c.Width.Set {
		t.Error("order", c.Height, c.Width)
	}
	if c := styled(t, `<p id=x style="width:6px;all:nonsense">`); c.Width.Value != 6 || c.Display != Block {
		t.Error("an invalid value counts")
	}
	if c := styled(t, `<div id=x style="direction:rtl;all:initial;margin-inline-start:4px">`); !c.RTL || c.Margin[1].Value != 4 {
		t.Error("all reset the direction", c.RTL, c.Margin)
	}
	if !supportsDeclaration("all", "unset") || supportsDeclaration("all", "red") {
		t.Error("@supports")
	}
}

func TestOverflowAxes(t *testing.T) {
	type axes struct{ clipX, clipY, scrollX, scrollY bool }
	for style, want := range map[string]axes{
		"overflow-x:hidden":                    {true, true, false, true},
		"overflow-x:auto":                      {true, true, true, true},
		"overflow-y:hidden":                    {true, true, true, false},
		"overflow-y:scroll;overflow-x:visible": {true, true, true, true},
		"overflow:hidden visible":              {true, true, false, true},
		"overflow-x:clip":                      {true, false, false, false},
		"overflow-y:clip":                      {false, true, false, false},
		"overflow-x:hidden;overflow-x:clip":    {true, false, false, false},
		"overflow-x:clip;overflow-y:hidden":    {true, true, false, false},
		"overflow-x:hidden;overflow:visible":   {},

		"overflow-inline:clip":                           {true, false, false, false},
		"overflow-block:clip;direction:rtl":              {false, true, false, false},
		"overflow-inline:scroll;overflow-block:hidden":   {true, true, true, false},
		"overflow-inline:clip;writing-mode:vertical-rl":  {false, true, false, false},
		"writing-mode:sideways-lr;overflow-inline:clip":  {false, true, false, false},
		"overflow-inline:hidden;overflow-x:visible":      {},
		"overflow:hidden;overflow-inline:scroll":         {true, true, true, false},
		"overflow-block:clip!important;overflow:visible": {false, true, false, false},
	} {
		c := styled(t, `<div id=x style="`+style+`">`)
		if got := (axes{c.ClipX, c.ClipY, c.ScrollX, c.ScrollY}); got != want {
			t.Errorf("%s = %v, want %v", style, got, want)
		}
	}
	for style, want := range map[string]axes{
		"overflow:hidden;overflow:unset":   {},
		"overflow:hidden;overflow:initial": {},
		"overflow:hidden;overflow:revert":  {},
		"overflow:hidden;overflow-x:unset": {true, true, true, false},
		"overflow:inherit":                 {true, true, false, false},
		"overflow-x:inherit":               {true, false, false, false},
		"overflow:auto;overflow-x:inherit": {true, true, false, true},

		"overflow-inline:inherit":                {true, false, false, false},
		"overflow:hidden;overflow-block:initial": {true, true, false, true},
	} {
		c := styled(t, `<div style="overflow-x:clip;overflow-y:hidden"><div id=x style="`+style+`">`)
		if got := (axes{c.ClipX, c.ClipY, c.ScrollX, c.ScrollY}); got != want {
			t.Errorf("%s = %v, want %v", style, got, want)
		}
	}
	for _, name := range []string{"overflow", "overflow-x", "overflow-y", "overflow-inline", "overflow-block"} {
		if !supportsDeclaration(name, "visible") {
			t.Errorf("%s: visible is not supported", name)
		}
	}
	// The page can always scroll down.
	if c := styled(t, `<body id=x style="overflow-x:hidden">`); c.ClipY {
		t.Error("the body is clipped")
	}
}

func TestInitialFont(t *testing.T) {
	page, err := html.Parse([]byte(`<style>h1{font:italic 600 30px Arial;font-size:initial;font-weight:initial;font-style:initial}</style><h1>a</h1>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.H1 && (c.Size != 16 || c.Weight != 400 || c.Bold || c.Italic) {
			t.Error(c.Size, c.Weight, c.Bold, c.Italic)
		}
	}
}

func TestInputSizing(t *testing.T) {
	page, err := html.Parse([]byte(`<input><input type=email><input type=SEARCH><input type=checkbox><input type=radio><input type=color>`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom != atom.Input {
			continue
		}
		kind := ""
		if len(n.Attr) > 0 {
			kind = n.Attr[0].Val
		}
		if want := kind != "" && kind != "email"; c.BorderBox != want {
			t.Errorf("%q: border-box is %v", kind, c.BorderBox)
		}
	}
}

func TestDefaultItalics(t *testing.T) {
	page, err := html.Parse([]byte(`<i></i><em></em><var></var><cite></cite><dfn></dfn><address></address>`))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for n, c := range Compute(page.DOM) {
		switch n.DataAtom {
		case atom.I, atom.Em, atom.Var, atom.Cite, atom.Dfn, atom.Address:
			seen++
			if !c.Italic || n.DataAtom == atom.Address && c.Display != Block {
				t.Errorf("%s: italic is %v, display %v", n.Data, c.Italic, c.Display)
			}
		}
	}
	if seen != 6 {
		t.Errorf("%d elements", seen)
	}
}

// The browser's own style of a control is what revert goes back to.
func TestGaugeAppearance(t *testing.T) {
	for _, tag := range []string{"progress", "meter"} {
		for css, want := range map[string]bool{"width:50px": false, "background-color:transparent": true, "border:0": true, "border-top-color:red;border-top-color:revert": false, "appearance:auto;border-radius:0": true} {
			c := styled(t, `<style>#x{`+css+`}</style><`+tag+` id=x></`+tag+`>`)
			if c.NoAppearance != want {
				t.Errorf("%s %s: NoAppearance = %v, want %v", tag, css, c.NoAppearance, want)
			}
		}
	}
}

func TestRevertControl(t *testing.T) {
	for _, css := range []string{"all:revert", "appearance:none;appearance:revert;overflow:visible;overflow:revert"} {
		c := styled(t, `<style>#x{`+css+`}</style><input id=x>`)
		if c.NoAppearance || !c.ClipX || !c.ClipY {
			t.Errorf("%s: no appearance %v, clips %v %v", css, c.NoAppearance, c.ClipX, c.ClipY)
		}
	}
}

func TestHTMLColours(t *testing.T) {
	for raw, want := range map[string]color.RGBA{
		"0000ff": {0, 0, 255, 255}, "00f": {0, 0, 15, 255}, "#00f": {0, 0, 255, 255}, "chucknorris": {192, 0, 0, 255}, "lime": {0, 255, 0, 255},
	} {
		if got, ok := htmlColour(raw); !ok || got != want {
			t.Errorf("%q: got %v, want %v", raw, got, want)
		}
	}
}
