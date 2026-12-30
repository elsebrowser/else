package selector

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	xhtml "golang.org/x/net/html"
)

func TestRelativeSelectors(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><main><div id="start"></div> text <div class="mid"><b></b></div><footer></footer></main>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if id, _ := state.Attr(n, "id"); id == "start" {
			for input, want := range map[string]bool{
				":has(+ .mid > b)": true, ":has(~ footer)": true, ":has(+ footer)": false, ":has(> b)": false, ":has(footer, + div)": true, ":first-child:nth-child(2)": false,
			} {
				sel, ok := parseSelector(input, nil)
				budget := 100
				if !ok || matches(sel.parts, n, &budget) != want {
					t.Error(input)
				}
			}
			return
		}
	}
	t.Fatal("missing fixture")
}

func TestSelectorLimits(t *testing.T) {
	for _, input := range []string{":has(:has(b))", ":not()", ":has(> )", ":is(" + strings.Repeat(".x,", 80) + "p)", strings.Repeat(":not(", 100) + "p" + strings.Repeat(")", 100)} {
		if _, ok := parseSelector(input, nil); ok {
			t.Error(input)
		}
	}
}

func TestStructuralSelectors(t *testing.T) {
	page, err := html.Parse([]byte(`<article><b>Label</b><p>One</p> text <p id="target">Two</p><i>More</i></article>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if id, _ := state.Attr(n, "id"); id != "target" {
			continue
		}
		for query, want := range map[string]bool{
			":is(article p):not(:last-child)": true, "p:last-of-type": true, "p:first-of-type": false, ":nth-last-child(-n+2)": true, ":nth-child(2n+1)": true, ":nth-child(even)": false, "p:only-child": false, ":nth-of-type(2)": true,
		} {
			sel, ok := parseSelector(query, nil)
			budget := 100
			if !ok || matches(sel.parts, n, &budget) != want {
				t.Error(query)
			}
		}
		return
	}
	t.Fatal("missing target")
}

func TestAttributeOperators(t *testing.T) {
	page, err := html.Parse([]byte(`<a href="/Guide.HTML" lang="en-GB" data-tags="go web" data-letters="Ä"></a>`))
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]bool{
		`[href^="/"]`: true, `[href$=".html" i]`: true, `[href$=".html" s]`: false,
		`[href*="uid"]`: true, `[href*=""]`: false, `[href^=""]`: false, `[href$=""]`: false,
		`[lang|=en]`: true, `[lang|=e]`: false, `[data-tags~=web]`: true, `[data-tags~=we]`: false,
		`[data-letters="ä" i]`: false, `[data-tags="go WEB" i]`: true,
	} {
		if got := len(QueryAll(page.DOM, query)) == 1; got != want {
			t.Errorf("%s = %v", query, got)
		}
	}
}

func TestStateAndFilteredPosition(t *testing.T) {
	page, err := html.Parse([]byte(`<fieldset disabled><legend><input id=a required></legend><legend><input id=b></legend><button id=c></button></fieldset><select><optgroup disabled><option id=d></option></optgroup></select><main><i id=e><!--x--></i><i hidden> </i><i id=f></i><a id=g href="/"></a></main>`))
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"input:enabled:required": "a", "input:disabled:optional": "b", "button:disabled": "c", "option:disabled": "d", "main:enabled": "", "i:empty": "ef", ":any-link": "g",
		"i:nth-child(2 of :not([hidden]))": "f", "main > :nth-last-child(odd of #e, #f, a)": "eg", "i:nth-child(1 of [hidden])#e": "", "i[id='e": "e",
	} {
		var got string
		for _, n := range QueryAll(page.DOM, query) {
			id, _ := state.Attr(n, "id")
			got += id
		}
		if got != want {
			t.Errorf("%s = %q, want %q", query, got, want)
		}
	}
	for _, bad := range []string{"i:nth-of-type(1 of b)", "i:nth-child(2 of )", "i:nth-child(1 of a, )", "a >", "a,,b", "#-4"} {
		if _, ok := Query(page.DOM, bad, page.DOM.Descendants(), false); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestIndexedSelectors(t *testing.T) {
	p, err := html.Parse([]byte(`<div class="news ad"><a href="https://example.org/banner">Ad</a></div><div id="sponsor"></div><section data-component="ad-slot"></section><a href="https://example.org/other">Story</a>`))
	if err != nil {
		t.Fatal(err)
	}
	rules := []string{".ad", "#sponsor", `[data-component="ad-slot"]`, `a[href^="https://example.org/banner"]`, `div:has(a)`}
	idx, site := NewIndex(rules[:2]), NewIndex(rules[2:])
	want := QueryAll(p.DOM, strings.Join(rules, ","))
	query := func(except map[string]bool) []*xhtml.Node {
		match := idx.Matcher(site, except)
		var result []*xhtml.Node
		for n := range p.DOM.Descendants() {
			if match(n) {
				result = append(result, n)
			}
		}
		return result
	}
	got := query(nil)
	if len(got) != 4 || len(got) != len(want) {
		t.Fatal(got, want)
	}
	for i, n := range want {
		if got[i] != n {
			t.Fatal(i)
		}
	}
	if got := query(map[string]bool{".ad": true, "div:has(a)": true, "#sponsor": true}); len(got) != 2 {
		t.Fatal(got)
	}
}

func TestLanguageSelectors(t *testing.T) {
	for _, c := range []struct {
		want, tag string
		match     bool
	}{
		{"fr", "FR", true}, {"fr", "fr-CH", true}, {"fr", "frr", false}, {"fr-FR", "fr-Latn-FR", true}, {"fr-FR", "fr", false},
		{"*-CH", "fr-CH", true}, {"*-CH", "fr", false}, {"*", "fr", true}, {"*", "", false}, {"", "", true}, {"", "fr", false},
		{"fr-foobar", "fr-x-foobar", false}, {"fr-x-foobar", "fr-Latn-FR-x-foobar", true}, {"de-*-DE", "de-DE", true},
	} {
		if languageMatches(c.want, c.tag) != c.match {
			t.Errorf("%q against %q should be %v", c.want, c.tag, c.match)
		}
	}
}

// Each query lists the IDs it should select, in document order.
func queryIDs(t *testing.T, source string, queries map[string]string) {
	t.Helper()
	page, err := html.Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range queries {
		nodes, ok := Query(page.DOM, query, page.DOM.Descendants(), false)
		var got string
		for _, n := range nodes {
			got += state.ElementID(n)
		}
		if !ok || got != want {
			t.Errorf("%s = %q (%v), want %q", query, got, ok, want)
		}
	}
}

func TestInheritedStateSelectors(t *testing.T) {
	queryIDs(t, `<!doctype html><main lang=en-GB><p id=a></p><p id=b lang=fr><i id=c></i></p><p id=d lang=""></p></main>
<section dir=rtl><p id=e></p><p id=f dir=LTR></p><p id=g dir=wrong></p><p id=h dir=auto><bdi>א</bdi>1 a</p><bdi id=i>א</bdi><input id=j type=tel></section>
<details id=k open></details><details id=l></details><dialog id=m open></dialog>`, map[string]string{
		`p:lang(en)`: "a", `:lang("fr", de)`: "bc", `p:lang("")`: "defgh", `main :lang(\*-gb)`: "a",
		`section > :dir(rtl)`: "egi", `section > :dir( ltr )`: "fhj", `p:dir(other)`: "",
		`:open`: "km",
	})
}

func TestSelectorSyntax(t *testing.T) {
	queryIDs(t, `<b id=a class=x></b><b id=b></b><b id=c class=x></b><svg id=d xlink:href="#a"><a id=e href="#a"></a></svg><a id=f href=""></a>`, map[string]string{
		`b:nth-child(2 of.x)`: "c", `b:nth-child( 2N + 1 )`: "ac", `b:nth-child(n +2)`: "bc", `b:nth-child(odd of b)`: "ac", `[ |class]`: "ac", `[ class = x ]`: "ac",
		`*|svg`: "d", `[*|href]`: "def", `[href]`: "ef", `|b`: "", `a:link`: "ef", `a:visited`: "",
	})
	for _, bad := range []string{
		":nth-child(1 of)", ":nth-child(1 n)", ":nth-child(+ n)", ":nth-child(n + 1of b)", ":nth-child(n-1of b)", ":nth-child(n 1)", ":nth-child(1 + of b)",
		"[ | class]", "x|b", "[x|class]", "*|.x", "*|", ":lang()", ":lang(*-gb)", ":dir()", ":dir('ltr')",
		"[a=b ii]", "[a=b j]", `[a=b \\i]`, "[a=b 'i']", "[a=b i i]",
	} {
		if _, ok := parseSelector(bad, nil); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

// A flag for case can be written with escapes, and only HTML's own attributes
// ignore case without one.
func TestAttributeCase(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><p lang=A class=A></p>`))
	if err != nil {
		t.Fatal(err)
	}
	p := QueryAll(page.DOM, "p")[0]
	p.Attr = append(p.Attr, xhtml.Attribute{Namespace: "xml", Key: "lang", Val: "B"})
	for selector, want := range map[string]bool{
		`[lang=a]`: true, `[lang=a s]`: false, `[*|lang=b]`: false, `[*|lang=B]`: true, `[*|lang=b i]`: true, `[class=a]`: false,
		`[class=a \i]`: true, `[class=a \69]`: true, `[class=a \49 ]`: true, `[class="a"\i]`: true, `[lang=a \s]`: false, `[lang=A \53]`: true,
	} {
		if got := len(QueryAll(page.DOM, selector)) == 1; got != want {
			t.Errorf("%s: matched is %v", selector, got)
		}
	}
}

func TestSelectorBufferRetention(t *testing.T) {
	buffer := newSelectorBuffer()
	for _, count := range []int{1, len(buffer.parts), len(buffer.parts) + 1} {
		text := strings.Repeat("div > ", count-1) + "p:is(.a, .b)"
		sel, ok := buffer.parse(text, nil)
		if !ok {
			t.Fatalf("could not parse %q", text)
		}
		kept := buffer.retain(sel)
		if _, ok := buffer.parse(strings.Repeat("main ", count)+"a", nil); !ok {
			t.Fatal("second parse failed")
		}
		if got := kept.Keys(); len(got) != count || got[0] != "p" || (count > 1 && got[count-1] != "div") {
			t.Errorf("retained %q has keys %v", text, got)
		}
	}
}

// A sheet can style the markers and buttons of a scroller, but as none show, a
// page that asks for them is told no.
func TestSupportsScrollMarkers(t *testing.T) {
	for _, text := range []string{"::scroll-marker", "li::scroll-marker", "::scroll-marker-group", "::scroll-button(right)", "::slotted(li)::scroll-marker"} {
		if !ValidList(text) || Supports(text, nil) {
			t.Errorf("%s: valid %v, supported %v", text, ValidList(text), Supports(text, nil))
		}
	}
}

func TestSupportsNestedMarker(t *testing.T) {
	for text, want := range map[string]bool{"::before::marker": true, "li::after::marker": true, "::marker::before": false, "::before::after": false} {
		if got := Supports(text, nil); got != want {
			t.Errorf("%s: got %v", text, got)
		}
	}
}

func TestViewTransitionSelectors(t *testing.T) {
	for _, s := range []string{`::view-transition-new(\*.card)`, "::view-transition-old(.card)", "::view-transition-group(*.a.b):only-child"} {
		if !ValidList(s) || PseudoElement(s) {
			t.Errorf("expected stylesheet-only selector %s", s)
		}
	}
	for _, s := range []string{"::view-transition:only-child", "::view-transition:hover", "::view-transition-old(foo):active", "::view-transition-group(foo.)", "::view-transition-new(foo .bar)"} {
		if ValidList(s) {
			t.Errorf("accepted %s", s)
		}
	}
}
