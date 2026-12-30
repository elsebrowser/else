package text_test

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/text"
)

func TestRender(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"<title>Head</title><p>One</p><p>Two<br>three</p>", "Head\n\nOne\n\nTwo\nthree"},
		{"Hel<b>lo</b>, <a href='/'>world</a> &amp; friends!", "Hello, [1] world & friends!\n\n[1] /"},
		{"<body>A<script>x</script><style>x</style><template>x</template><span hidden>x</span><noscript>B</noscript>", "AB"},
		{"<body>one\n\t two\x1b", "one two"},
		{"<h1>One</h1><p>A <em>word</em>.</p><h6>Six</h6>", "# One\n\nA word.\n\n###### Six"},
		{"<p>A<br> B<br><br>C</p>", "A\nB\n\nC"},
		{"<ul><li>One<li>Two<br>more</ul><p>End</p>", "- One\n- Two\n  more\n\nEnd"},
		{"<ol start=3><li>Fruit<ul><li>Apple<li>Pear</ul><li value=10>Water<li>Tea</ol>", "3. Fruit\n   - Apple\n   - Pear\n10. Water\n11. Tea"},
		{"<ul><li><p>A</p><p>B</p></li><li hidden>skip</li></ul>", "- A\n\n  B"},
		{"<title>Only</title>", "Only"},
	} {
		page, err := html.Parse([]byte(tc.input))
		got := text.Render(page)
		if err != nil || got != tc.want {
			t.Errorf("Parse(%q) body = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}
}

func TestLinkReferences(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`<h2><a href="/a"><b>One</b></a></h2><ul><li>See <a href="#b">two</a><ul><li><a href="/c">three</a></ul></ul>`, "## [1] One\n\n- See [2] two\n  - [3] three\n\n[1] /a\n[2] #b\n[3] /c"},
		{`<a hidden href="/hidden">X</a><a href="/blank"> </a><a id="x">Here</a> <a href="/ok">OK</a>`, "Here [1] OK\n\n[1] /ok"},
		{`<a href="/a"><p>One</p><p>Two</p></a>`, "[1] One\n\nTwo\n\n[1] /a"},
		{`<p>café   <a href="?x=1&amp;y=2">  重<i>要</i> </a> now</p>`, "café [1] 重要 now\n\n[1] ?x=1&y=2"},
		{`<a href="a&#10;b&#x202e;">link</a>`, "[1] link\n\n[1] a<U+000A>b<U+202E>"},
	} {
		page, err := html.Parse([]byte(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		if got := text.Render(page); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestTerminal(t *testing.T) {
	page, err := html.Parse([]byte("<h1>Hi\x1b[2J</h1><p>one two three</p><table><caption>Prices</caption><tr><th>Item<th>Cost<tr><td>茶<td><a href='/'>2</a></table><pre>long     line</pre>"))
	if err != nil {
		t.Fatal(err)
	}
	got := text.Terminal(page, 12, true)
	want := "\033[1m# Hi[2J\033[0m\n\none two\nthree\n\nPrices\n\nItem | Cost\n茶   | [1] 2\n\nlong     line\n\n[1] /"
	if got != want {
		t.Fatalf("%q", got)
	}
	small := text.Terminal(page, 6, false)
	if !strings.Contains(small, "茶\n\n[1] 2") || strings.Contains(small, "[2]") || strings.Contains(small, "\033") {
		t.Fatalf("%q", small)
	}
}
