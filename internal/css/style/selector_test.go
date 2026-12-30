package style

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"

	nethtml "golang.org/x/net/html"
)

func TestNamespaces(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
@charset "utf-8";@namespace url("http://www.w3.org/2000/svg");
@namespace h "http://www.w3.org/1999/xhtml";@namespace o url(urn:other);
i{color:red} h|i{color:#010101} *|*:is(i){color:red} *|b:not(.x){color:#020202} .y{color:red} o|u,x|u{color:red}
</style><style>u{color:#030303}</style><i></i><b></b><s class=y></s><u></u>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	want := map[string]uint8{"i": 1, "b": 2, "s": 0, "u": 3}
	for n := range page.DOM.Descendants() {
		if red, ok := want[n.Data]; ok && styles[n].Colour.R != red {
			t.Errorf("%s has colour %v", n.Data, styles[n].Colour)
		}
	}
}

// Only a link to the page itself counts as visited.
func TestVisitedLinks(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>:link{color:#010101}:visited{color:#020202}p:has(:link){color:#030303}p:has(:visited){color:red}</style><a href="/other"></a><p><a href=""></a></p>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(selector.QueryAll(page.DOM, "a:is(:visited)")) != 0 || len(selector.QueryAll(page.DOM, "a:not(:visited)")) != 2 {
		t.Fatal("nested selectors exposed visited status to a query")
	}
	styles := Compute(page.DOM)
	var got []uint8
	for n := range page.DOM.Descendants() {
		if n.Data == "a" || n.Data == "p" {
			got = append(got, styles[n].Colour.R)
		}
	}
	if !slices.Equal(got, []uint8{1, 3, 2}) {
		t.Fatal(got)
	}
}

func TestNestedCascade(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
body{color:red}p{color:initial}& p{color:#040404} .a{color:#010101;b{color:#020202}&:lang(fr) b{color:#030303}}& > p{color:red}div::before{&{color:red}}</style>
<p>x</p><i style="color:initial"></i><div class=a><b></b></div><div class=a lang=fr><b></b></div>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	var got []uint8
	for n := range page.DOM.Descendants() {
		if n.Data == "p" || n.Data == "i" || n.Data == "div" || n.Data == "b" {
			got = append(got, styles[n].Colour.R)
		}
	}
	if !slices.Equal(got, []uint8{4, 0, 1, 2, 1, 3}) {
		t.Fatal(got)
	}
}

func TestAbsentSelectorBranchesKeepSpecificity(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	:is(#absent, .item):not(.missing b) {color:#010101}
	body .item {color:#020202}
	.item:has(.missing) {color:#030303}
	</style><p class=item>text</p>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	if got := styles[selector.QueryAll(page.DOM, "p")[0]].Colour.R; got != 1 {
		t.Fatalf("red = %d, want 1", got)
	}
}

func TestRepeatedAncestorAndLanguageSelectors(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	main:is([data-open], [hidden]) p { width: 20px }
	main:where([data-open], [hidden]) p { height: 30px }
	p:lang(fr) { margin-top: 10px }
	p:lang(en) { margin-top: 15px }
	</style><main><p>one</p><p>two</p></main>`))
	if err != nil {
		t.Fatal(err)
	}
	var main *nethtml.Node
	for n := range page.DOM.Descendants() {
		if n.Data == "main" {
			main = n
		}
	}
	run := CompileRenderViewport(page.DOM, nil, 800, 600, nil)
	for _, open := range []bool{false, true, false} {
		main.Attr = []nethtml.Attribute{{Key: "lang", Val: "en-GB"}}
		width, height, margin := 0, 0, 15
		if open {
			main.Attr = []nethtml.Attribute{{Key: "lang", Val: "fr-CH"}, {Key: "data-open"}}
			width, height, margin = 20, 30, 10
		}
		m, _ := run(nil)
		for n := range main.ChildNodes() {
			c := m[n]
			if c.Width.Pixels(800) != width || c.Height.Pixels(600) != height || c.Margin[0].Pixels(800) != margin {
				t.Fatalf("open=%t got width %v, height %v, margin %v", open, c.Width, c.Height, c.Margin[0])
			}
		}
	}
}

// Later selectors, including rejected ones, must not overwrite any of the
// retained rule's compounds or its nested selector arguments.
func TestRetainedSelectorParts(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	main > p:is(.a, .b) { width: 11px }
	main > p.b { height: 22px }
	main > p.a, a:unsupported { height: 33px }
	main > p.a { margin-top: 44px }
	.absent > p.a { width: 55px }
	</style><main><p class=a></p><p class=b></p></main>`))
	if err != nil {
		t.Fatal(err)
	}
	run := CompileRenderViewport(page.DOM, nil, 800, 600, nil)
	items := selector.QueryAll(page.DOM, "p")
	if len(items) != 2 {
		t.Fatalf("got %d paragraphs", len(items))
	}
	for range 2 {
		styles, _ := run(nil)
		for _, n := range items {
			class, _ := state.Attr(n, "class")
			c := styles[n]
			if c.Width.Pixels(800) != 11 || class == "a" && (c.Height.Pixels(600) != 0 || c.Margin[0].Pixels(800) != 44) || class == "b" && c.Height.Pixels(600) != 22 {
				t.Errorf("p.%s got width %v, height %v, margin %v", class, c.Width, c.Height, c.Margin[0])
			}
		}
	}
}

// Several rules read the same ancestor and previous sibling. A subsequent
// cascade must see edits to either node, including a previously absent class.
func TestClassListCacheAcrossPasses(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<!doctype html><style>
		.card.active p {width: 31px}
		.active > p {height: 19px}
		.lead + p {position: relative}
	</style><section class="card active"><i class="lead"></i><p></p></section>`))
	if err != nil {
		t.Fatal(err)
	}
	section := selector.QueryAll(root, "section")[0]
	lead := selector.QueryAll(root, "i")[0]
	target := selector.QueryAll(root, "p")[0]
	compiled := CompileViewport(root, nil, 800, 600)
	styles, _ := compiled.All()
	check := func(want bool) {
		t.Helper()
		c := styles[target]
		if (c.Width.Pixels(800) == 31) != want || (c.Height.Pixels(600) == 19) != want || (c.Position == "relative") != want {
			t.Fatalf("class match should be %v, got width %v, height %v, position %q", want, c.Width, c.Height, c.Position)
		}
	}
	check(true)
	section.Attr[0].Val = "inactive card"
	lead.Attr = nil
	if !compiled.Again(styles, nil, []*nethtml.Node{section}) {
		t.Fatal("expected subtree restyle")
	}
	check(false)
	section.Attr[0].Val = "active\tcard\nactive"
	lead.Attr = []nethtml.Attribute{{Key: "class", Val: "lead"}}
	styles, _ = compiled.All()
	check(true)
}

func TestClassListCacheCaseAndTokens(t *testing.T) {
	for _, doctype := range []string{"<!doctype html>", ""} {
		root, err := nethtml.Parse(strings.NewReader(doctype + `<style>
			.a.b > i:is(.item) {width: 31px}
		</style>
		<div class="a b"><i class="item"></i></div>
		<div class="A B"><i class="ITEM"></i></div>
		<div class="aa b"><i class="item"></i></div>
		<div class="a b"><i class="items"></i></div>`))
		if err != nil {
			t.Fatal(err)
		}
		styles := Compute(root)
		for i, n := range selector.QueryAll(root, "i") {
			want := i == 0
			if got := styles[n].Width.Pixels(800) == 31; got != want {
				t.Errorf("doctype %q, element %d matched %v, want %v", doctype, i, got, want)
			}
		}
	}
}

// revert-rule leaves a property as the rules before this one had it: an
// earlier rule, the declarations before a nested rule, or nothing at all.
func TestRevertRule(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
p{color:#010101} p{color:red;color:revert-rule}
i{color:#020202;b{} color:red;color:revert-rule}
u{color:#030303;&{color:red;color:revert-rule}}
s{color:revert-rule;color:#040404}
em{color:red;color:revert-rule!important}
body{color:#050505}</style>
<p></p><i></i><u></u><s></s><em></em>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	var got []uint8
	for n := range page.DOM.Descendants() {
		if slices.Contains([]string{"p", "i", "u", "s", "em"}, n.Data) {
			got = append(got, styles[n].Colour.R)
		}
	}
	// The last takes the body's colour, with no rule left to give it one.
	if !slices.Equal(got, []uint8{1, 2, 3, 4, 5}) {
		t.Fatal(got)
	}
}

// A link goes back to the colour that the browser gives it, not to that of the
// text around it.
func TestRevertedLinkColour(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
body{color:red} .own{color:red;background-color:red;color:revert;background-color:revert} a:visited{color:red;all:revert}
</style><a href="/x">x</a><a class=own href="/x">x</a><a href="">x</a>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	var links []Computed
	for n := range page.DOM.Descendants() {
		if n.Data == "a" {
			links = append(links, styles[n])
		}
	}
	for _, c := range links[1:] {
		if c.Colour != links[0].Colour || c.Background != links[0].Background {
			t.Errorf("a link is %v on %v, want %v on %v", c.Colour, c.Background, links[0].Colour, links[0].Background)
		}
	}
}

// Recounting from the start of this list for each child exhausts both the
// query and cascade budgets, even losing an unrelated rule after the list.
func TestLongSiblingPositions(t *testing.T) {
	const count = 4000
	for _, tc := range []struct {
		selector string
		offset   int // zero-based index of the first match
	}{
		{"i:nth-child(odd)", 0},
		{"i:nth-child(odd of .x)", 0},
		{"i:nth-last-child(odd)", 1},
		{"i:nth-last-child(odd of .x)", 1},
		{"i:nth-of-type(2n)", 1},
		{"i:nth-last-of-type(2n)", 0},
	} {
		t.Run(tc.selector, func(t *testing.T) {
			body := "<!doctype html><style>" + tc.selector + "{color:red} footer{color:red}</style>" +
				"<main>" + strings.Repeat("<i class=x></i>", count) + "</main><footer></footer>"
			root, err := nethtml.Parse(strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			items := selector.QueryAll(root, "i")
			var want []*nethtml.Node
			for i := tc.offset; i < count; i += 2 {
				want = append(want, items[i])
			}
			if got := selector.QueryAll(root, tc.selector); !slices.Equal(got, want) {
				t.Errorf("wrong query results (got %d, want %d)", len(got), len(want))
			}
			styles := Compute(root)
			red, _ := Colour("red")
			if styles[selector.QueryAll(root, "footer")[0]].Colour != red {
				t.Error("lost unrelated footer rule")
			}
			for i, n := range items {
				if (styles[n].Colour == red) != (i%2 == tc.offset) {
					t.Fatalf("wrong style on child %d", i+1)
				}
			}
		})
	}
}

func TestSiblingPositionAfterHover(t *testing.T) {
	m := movingPage(t, "i:nth-child(odd of :not(:hover)){background:red}", "<main><i id=first></i>"+strings.Repeat("<i></i>", 31)+"<i id=last></i></main>")
	m.red("last", 255)
	first := m.node("first")
	for _, move := range []struct {
		from, to *nethtml.Node
		red      int
	}{{nil, first, 0}, {first, nil, 255}} {
		list := m.again.Point(state.HoverMark, move.from, move.to)
		if _, ok := m.again.Advance(m.styles, nil, list); !ok {
			t.Fatal("unexpected full restyle")
		}
		m.red("last", move.red)
	}
}

func TestScope(t *testing.T) {
	const page = `<!doctype html><body><section class="a"><p class="b" id="in"></p><div class="limit"><p class="b" id="below"></p></div>
	<div class="inner"><p class="b" id="near"></p></div></section><p class="b" id="out"></p><style>`
	for _, tt := range []struct{ rules, green string }{
		{`@scope (.a) { .b { color: green } }`, "in below near"},
		{`@scope (.a) to (.limit) { .b { color: green } }`, "in near"},
		{`@scope (.a) to (> .limit) { .b { color: green } }`, "in near"},
		{`@scope (.a) { :scope > .b { color: green } }`, "in"},
		{`@scope (.a) { > .b { color: green } }`, "in"},
		{`@scope (.a) { & > .b { color: green } }`, "in"},
		{`@scope (.b) { .b { color: green } }`, ""}, // the root is not its own descendant
		{`@scope (.b) { :scope { color: green } }`, "in below near out"},
		{`@scope (.b) { color: green }`, "in below near out"},
		{`@scope { .b { color: green } }`, "in below near out"}, // from the sheet's parent
		{`@scope (.a) { @scope (.inner) { .b { color: green } } }`, "near"},
		{`@scope (.a) { @scope (:scope > .inner) { .b { color: green } } }`, "near"},
		{`section { @scope (.inner) { .b { color: green } } }`, "near"},
		{`@media all { @scope (.inner) { .b { color: green } } }`, "near"},
		// The nearer root wins in either order, but only over equal specificity.
		{`@scope (.inner) { .b { color: green } } @scope (.a) { .b { color: red } }`, "near"},
		{`@scope (.inner) { .b { color: green } } @scope (.a) { p.b { color: red } }`, ""},
		{`@scope (.a) { .b { color: green } } .b { color: red }`, "in below near"},
		{`@scope (.a, <) { .b { color: green } }`, ""},
		{`@scope (.a) from (.b) { .b { color: green } }`, ""},
		{`@scope .a { .b { color: green } }`, ""},
	} {
		doc, styles := composed(t, page+tt.rules+`</style>`)
		got := ""
		for n := range doc.Descendants() {
			if id := state.ElementID(n); id != "" && styles[n].Colour.G == 128 {
				if got != "" {
					got += " "
				}
				got += id
			}
		}
		if got != tt.green {
			t.Errorf("%s: green %q, want %q", tt.rules, got, tt.green)
		}
	}
}

func TestDeepScope(t *testing.T) {
	var rules, elements strings.Builder
	for i := 0; i < 90; i++ {
		fmt.Fprintf(&rules, "@scope (.s%d){", i)
		fmt.Fprintf(&elements, "<div class=s%d>", i)
	}
	doc, styles := composed(t, "<!doctype html><style>"+rules.String()+"span{color:green}"+strings.Repeat("}", 90)+"</style>"+elements.String()+"<span>target</span>")
	for n := range doc.Descendants() {
		if n.Data == "span" && styles[n].Colour.G == 128 {
			return
		}
	}
	t.Fatal("nested scope failed to match")
}

func TestHasOnLargePage(t *testing.T) {
	doc, styles := composed(t, `<!doctype html><style>main:has(b + i) p { color: green } main:has(u) p { color: red }</style><main>`+strings.Repeat("<p></p>", 5000)+`<b></b><i></i></main>`)
	count := 0
	for n := range doc.Descendants() {
		if n.Data == "p" && styles[n].Colour.G == 128 {
			count++
		}
	}
	if count != 5000 {
		t.Fatal(count)
	}
}
