package style

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func paragraphStyle(t *testing.T, markup string) Computed {
	t.Helper()
	page, err := html.Parse([]byte(markup))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	for n := range page.DOM.Descendants() {
		if n.DataAtom == atom.P {
			c, ok := styles[n]
			if !ok {
				t.Fatalf("missing computed style for paragraph in %s", markup)
			}
			return c
		}
	}
	t.Fatalf("missing paragraph in %s", markup)
	return Computed{}
}

// styled computes the style of the element with the ID "x".
func styled(t *testing.T, page string) Computed {
	t.Helper()
	root, err := nethtml.Parse(strings.NewReader("<!DOCTYPE html>" + page))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(root) {
		if id, _ := state.Attr(n, "id"); id == "x" {
			return c
		}
	}
	t.Fatal("no element")
	return Computed{}
}

func TestCascade(t *testing.T) {
	for _, tc := range []struct{ sheet, inline, want string }{
		{`:where(#id){color:red}p{color:green}`, "", "green"},
		{`:is(#absent,.one){color:green}.one.two{color:red}`, "", "green"},
		{`:is(:unknown, p){color:green}`, "", "green"},
		{`p{color:green}p:not(.other,:unknown){color:red}`, "", "green"},
		{`article:has(> section > #id) p{color:green}.one{color:red}`, "", "green"},
		{`article:has(> #id) p{color:red}p{color:green}`, "", "green"},
		{`section:has([style=")"],.other) p{color:green}`, ")", "green"},
		{`[ID][class="one two"]{color:green}.one{color:red}`, "", "green"},
		{`p{color:red}section > p.one[id=id][style='']{color:green}`, "", "green"},
		{`p{color:green}[missing=""],[class=one],[id=ID]{color:red}`, "", "green"},
		{`[id]{color:red}.one{color:green}`, "", "green"},
		{`[id="a,b]"],[id='id']{color:green}p{color:red}`, "", "green"},
		{`p{color:green}p,[id^=]{color:red}p,[id=]{color:red}`, "", "green"},
		{"p{color:var(--missing,) green}", "", "green"},
		{":root{--Ink:green;--alias:var(--Ink)}article{--Ink:red}p{color:var(--alias)}", "", "green"},
		{"article{--x:red!important;--x:blue}p{color:var(--missing,var(--x))}", "", "red"},
		{"p{--x:var(--y);--y:var(--x);color:var(--x, teal)}", "", "teal"},
		{"p{--X:blue;--x:red;color:var(--X)}", "", "blue"},
		{"*{color:black}p, section > p{color:red} .one.two{color:blue}", "", "blue"},
		{"#id{color:navy} p.one{color:red}", "", "navy"},
		{"article > p{color:red} article p{color:green}", "", "green"},
		{"#id{color:red!important}", "color:blue", "red"},
		{"#id{color:red!important}", "color:blue!important", "blue"},
		{"p{color:red}p{color:teal;color:junk}", "", "teal"},
		{":root,:host .provider,.tokens{--ink:green}p{color:var(--ink,red)}:host p{color:red}", "", "green"},
		{"article{color:red} p:hover,p{color:navy}", "", "navy"},
		{"article{color:red} p:unsupported,p{color:navy}", "", "red"},
		{"p{display:block;display:unknown;color:red}", "color:purple", "purple"},
	} {
		t.Run(tc.sheet+" "+tc.inline, func(t *testing.T) {
			c := paragraphStyle(t, `<style>`+tc.sheet+`</style><article><section><p id="id" class="one two" style="`+tc.inline+`">text</p></section></article>`)
			want, _ := Colour(tc.want)
			if c.Colour != want || c.Display != Block {
				t.Errorf("%s: got colour %v display %v, want %s block", tc.sheet, c.Colour, c.Display, tc.want)
			}
		})
	}
}

func TestCheckedSidebar(t *testing.T) {
	page, err := html.Parse([]byte(`<style>input:not(:checked) + nav {display:none}input:checked + nav {margin-left:300px}</style><input type=checkbox><nav></nav><input type=checkbox checked><nav></nav>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	count := 0
	for n := range page.DOM.Descendants() {
		if n.DataAtom != atom.Nav {
			continue
		}
		count++
		c, ok := styles[n]
		if !ok {
			t.Fatal("missing computed style for nav")
		}
		_, checked := state.Attr(n.PrevSibling, "checked")
		if (c.Display == None) == checked || checked && c.Margin[3].Pixels(600) != 300 {
			t.Errorf("checked=%v got display %v, left margin %d", checked, c.Display, c.Margin[3].Pixels(600))
		}
	}
	if count != 2 {
		t.Fatalf("got %d nav elements, want 2", count)
	}
}

func TestClassRulesLateInDocument(t *testing.T) {
	// A full scan would exhaust the matching budget before reaching the list.
	markup := "<style>" + strings.Repeat(".unrelated{color:red}", 4096) + `</style><style>
 .swatch{width:20px} [style]{width:18px} .small{width:12px}
 LI.swatch.small{block-size:12px} #sample{border-radius:50%}
 </style>` + strings.Repeat("<div></div>", 2000) + `<ul><li id="sample" class="small swatch small" style="background-color:red"></li></ul>`
	page, err := html.Parse([]byte(markup))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.Li {
			if c.Width.Pixels(320) != 12 || c.Height.Pixels(320) != 12 || c.Corners == nil || c.Background.R != 255 {
				t.Fatal(c.CSS())
			}
			return
		}
	}
	t.Fatal("missing swatch")
}

func TestLargeInlineStylesheet(t *testing.T) {
	// Keep late layout rules after a large bundle of matching selectors.
	rule := ".item{padding:0;margin:0;border:0;color:red;top:0;left:0;right:0;bottom:0;display:block;/*" + strings.Repeat("x", 400) + "*/}"
	page, err := html.Parse([]byte("<style>" + strings.Repeat(rule, 5000) + ".item{display:grid}</style><main class=item></main>"))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.Main && c.Display == Grid {
			return
		}
	}
	t.Fatal("late grid rule was dropped")
}

func TestMatchedCSS(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
 @media (min-width:500px) {
 /* note */
 p, #target {color: red !important; padding: 5px}
 }
 .other {color: yellow}
 p {color: blue; width: 10px}
 </style><p id="target" style="color: green; padding-left: 1px; width: 20px; width: bad"></p>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.DataAtom != atom.P {
			continue
		}
		got := MatchedCSS(page.DOM, n, nil, 600)
		for _, want := range []string{"<style> #1:4", "color: red !important; /* winner */", "padding: 5px; /* wins padding-top, padding-right, padding-bottom */", "element.style", "width: 20px; /* winner */"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %s", want, got)
			}
		}
		if strings.Count(got, "p, #target") != 1 || strings.Contains(got, ".other") || strings.Contains(got, "green; /* winner") {
			t.Fatal(got)
		}
		return
	}
	t.Fatal("no paragraph")
}

func TestLayerPriorities(t *testing.T) {
	for _, tc := range []struct{ sheet, inline, want string }{
		{`@layer base{#item{color:red}}p{color:green}`, "", "green"},
		{`@layer base, theme; @layer theme{p{color:green}} @layer base{#item{color:red}}`, "", "green"},
		{`@layer base{p{color:green!important}} @layer theme{#item{color:red!important}}p{color:blue!important}`, "", "green"},
		{`p{color:green}@layer {#item{color:red}}`, "", "green"},
		{`@layer base{p{color:red!important}}`, "color:green!important", "green"},
	} {
		t.Run(tc.sheet+" "+tc.inline, func(t *testing.T) {
			c := paragraphStyle(t, `<style>`+tc.sheet+`</style><p id=item style="`+tc.inline+`">Test</p>`)
			want, _ := Colour(tc.want)
			if c.Colour != want {
				t.Errorf("%s: got %v want %v", tc.sheet, c.Colour, want)
			}
		})
	}
}

func TestViewportRepeatedInlineStyles(t *testing.T) {
	doc, _ := nethtml.Parse(strings.NewReader(`<!doctype html><style>*::before{box-sizing:border-box} p[style]::after{content:"x"}</style><p></p>`))
	p := doc.LastChild.LastChild.FirstChild
	measure := CompileViewport(doc, nil, 400, 400).All
	p.Attr = []nethtml.Attribute{{Key: "style", Val: strings.Repeat(" ", parser.MaxBytes/2) + "display:inline"}}
	for range 2 {
		styles, _ := measure()
		if c := styles[p]; c.Display != Inline || c.Before != nil || c.After == nil {
			t.Fatalf("display %v, before %v, after %v", c.Display, c.Before, c.After)
		}
	}
	p.Attr = nil
	styles, _ := measure()
	if c := styles[p]; c.Display != Block || c.After != nil {
		t.Fatal("stale inline or generated style")
	}
}

func TestSiblingStylesStayIndependent(t *testing.T) {
	doc, _ := nethtml.Parse(strings.NewReader(`<!doctype html><style>html {font-size:20px} div {font-size:2rem} i {font-size:50%} div::before {content:attr(id);color:inherit}</style><div id="a" style="color:red"><i></i></div><div id="b" style="color:blue"><i></i></div>`))
	a := doc.LastChild.LastChild.FirstChild
	b := a.NextSibling
	measure := CompileViewport(doc, nil, 400, 400).All
	styles, _ := measure()
	x, y := styles[a], styles[b]
	if x.Size != 40 || y.Size != 40 || x.Colour == y.Colour || styles[a.FirstChild].Size != 20 || styles[b.FirstChild].Size != 20 || x.Before == nil || y.Before == nil || x.Before == y.Before {
		t.Fatal("sibling inheritance or generated content changed")
	}
	a.Attr = nil
	measure()
	if styles[a].Colour != x.Colour || x.Before.FirstChild.Data != "a" || y.Before.FirstChild.Data != "b" {
		t.Fatal("measurement mutated old styles")
	}
}

func TestAttributeCandidatesAfterCompilation(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<!doctype html><style>
		:root {font-size:20px}
		[data-ACTIVE][title] {width:2rem}
		[viewBox] {width:70px}
	</style><p title="test"></p><svg viewBox="0 0 10 10"></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	var para, svg *nethtml.Node
	for n := range root.Descendants() {
		switch n.DataAtom {
		case atom.P:
			para = n
		case atom.Svg:
			svg = n
		}
	}
	page := CompileViewport(root, nil, 800, 600)
	for _, want := range []int{0, 40, 0} {
		if want != 0 {
			para.Attr = append(para.Attr, nethtml.Attribute{Key: "data-active"})
		} else {
			para.Attr = para.Attr[:1]
		}
		m, _ := page.All()
		if got := m[para].Width.Pixels(800); got != want {
			t.Fatalf("width %d, want %d", got, want)
		}
		if got := m[svg].Width.Pixels(800); got != 70 {
			t.Fatalf("SVG width %d, want 70", got)
		}
	}
}

// A theme can set hundreds of properties on every ::backdrop, which must not
// use up the work allowed for matching the elements that have none.
func TestBackdropRulesDoNotSpendTheBudget(t *testing.T) {
	theme := "::backdrop{" + strings.Repeat("--a:b;", 1000) + "}"
	doc, _ := nethtml.Parse(strings.NewReader(`<!doctype html><style>` + strings.Repeat(theme, 20) + `#last{color:#f00}</style>` + strings.Repeat("<p></p>", 300) + `<p id="last"></p>`))
	styles, _ := CompileViewport(doc, nil, 400, 400).All()
	if c := styles[doc.LastChild.LastChild.LastChild]; c.Colour != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("the last paragraph is %v", c.Colour)
	}
}

func TestSiblingNumbers(t *testing.T) {
	c := styled(t, `<style>i {width:calc(10px * sibling-index() + 1px * sibling-count())}</style>
		<div><b hidden></b>text<!-- comment --><i id=x></i><em></em> </div>`)
	if !c.Width.Set || c.Width.Value != 23 {
		t.Fatalf("width = %+v, want 23px", c.Width)
	}
}

func BenchmarkSiblingNumbers(b *testing.B) {
	for _, size := range []int{1000, 4000, 16000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			parent := new(nethtml.Node)
			for range size {
				parent.AppendChild(&nethtml.Node{Type: nethtml.ElementNode})
			}
			var a resolver
			for b.Loop() {
				a.resetMatches()
				sum := 0
				for n := range parent.ChildNodes() {
					sum += a.siblings(n, false) + a.siblings(n, true)
				}
				if sum != size*(size+1)/2+size*size {
					b.Fatal(sum)
				}
			}
		})
	}
}

func TestSiblingNumbersAfterInsertion(t *testing.T) {
	parent := new(nethtml.Node)
	last := &nethtml.Node{Type: nethtml.ElementNode}
	parent.AppendChild(last)
	var a resolver
	if a.siblings(last, false) != 1 {
		t.Fatal("expected first child")
	}
	parent.InsertBefore(&nethtml.Node{Type: nethtml.ElementNode}, last)
	a.resetMatches()
	if a.siblings(last, false) != 2 || a.siblings(last, true) != 2 {
		t.Fatal("sibling numbers were stale after insertion")
	}
}
