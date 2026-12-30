package style

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestGeneratedContent(t *testing.T) {
	for markup, want := range map[string]string{
		`<style>b::before:not(:is()){content:"x"} b::after:where(){content:"y"}</style><b>a</b>`: "xa",
		`<q>a<q>b</q></q>`:                                        "“a‘b’”",
		`<body lang=fr-CH><q>a<q>b</q></q>`:                       "«a‹b›»",
		`<body lang=zh-Hant><q>a<q>b</q></q>`:                     "「a『b』」",
		`<body lang=he><q>a<q>b</q></q>`:                          "”a’b’”",
		`<body lang=fr><q>a</q>`:                                  "«a»",
		`<style>q{quotes:"<" ">"}</style><q>a<q>b</q></q>`:        "<a<b>>",
		`<style>q::after{content:no-close-quote}</style><q>a</q>`: "“a",
		`<style>b{counter-increment:Tab 2}b::before{content:counter(Tab) counter(tab) "." / "alt"}</style><b>a</b>`: "20.a",
		`<style>b::before{content:"x" url(a.png) "y"}</style><b>a</b>`:                                              "x[a.png]ya",
		`<style>body::before{content:"x"}</style>a`:                                                                 "xa",
		`<ol><li>a<li value=7>b<li>c</ol>`:                                                                          "1. a7. b8. c",
		`<ol start=5 type=A><li>a<li>b</ol>`:                                                                        "E. aF. b",
		`<ol type=a><li>a<ul style="list-style:inherit"><li>b</ul></ol>`:                                            "a. aa. b",
		`<ol reversed><li>a<li>b<li>c</ol>`:                                                                         "3. a2. b1. c",
		`<style>li{counter-increment:list-item 2}</style><ol><li>a<li>b</ol>`:                                       "2. a4. b",
		`<style>li{counter-set:list-item 9}</style><ol><li>a</ol>`:                                                  "9. a",
		`<div style="display:contents;counter-reset:x 5"><p style="counter-increment:x"></p></div><style>p::before{content:counter(x)}</style>`:                         "1",
		`<ol style="list-style-type:hebrew"><li value=15>a</ol>`:                                                                                                        "טו. a",
		`<ol style="list-style-type:cjk-decimal"><li value=20>a</ol>`:                                                                                                   "二〇、a",
		`<ol style="list-style-type:ethiopic-numeric"><li value=100>a</ol>`:                                                                                             "፻/ a",
		`<ol style="list-style-type:'- '"><li>a</ol>`:                                                                                                                   "- a",
		`<style>@counter-style x{system:fixed;symbols:"\28" ")";suffix:" "}ol{list-style-type:x}</style><ol><li>a<li>b<li>c</ol>`:                                       "( a) b3 c",
		`<style>@counter-style x{system:extends decimal;negative:"(" ")";pad:4 "0";range:-3 1}ol{list-style-type:x}</style><ol start=-3><li>a<li value=1>b<li>c</ol>`:   "(03). a0001. b2. c",
		`<style>@counter-style x{system:extends y;prefix:"p"}@counter-style y{system:extends x;suffix:")"}ol{list-style-type:x}</style><ol><li>a</ol>`:                  "p1. a",
		`<style>li::marker{content:"[" counter(list-item, lower-roman) "]"}</style><ol><li>a<li>b</ol>`:                                                                 "[i]a[ii]b",
		`<style>@counter-style x{system:additive;additive-symbols:calc(2 + sign(100em - 1px)) c, 2 b, 1 a;suffix:""}ol{list-style-type:x}</style><ol start=4><li></ol>`: "ca",
	} {
		page, err := nethtml.Parse(strings.NewReader(markup))
		if err != nil {
			t.Fatal(err)
		}
		styles, _ := CompileViewport(page, nil, 800, 600).All()
		var out strings.Builder
		var walk func(n *nethtml.Node)
		walk = func(n *nethtml.Node) {
			if n == nil || n.DataAtom == atom.Style {
				return
			}
			if n.Type == nethtml.TextNode {
				out.WriteString(n.Data)
			}
			c := styles[n]
			if n.DataAtom == atom.Img {
				out.WriteString("[" + c.Picture.Src + "]")
			}
			walk(c.Marker)
			walk(c.Before)
			for k := range n.ChildNodes() {
				walk(k)
			}
			walk(c.After)
		}
		walk(page)
		if out.String() != want {
			t.Errorf("%s: %q, want %q", markup, out.String(), want)
		}
	}
}

func TestRenderClosedDetails(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
	details:has(.closed) summary::before {content:"label"}
	.closed {counter-increment:item}
	p::after {content:counter(item)}
	</style><details><div class=closed></div><summary><b>first</b></summary>
	<summary id=second>second</summary></details><p>count</p>`))
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]*nethtml.Node{}
	for n := range page.DOM.Descendants() {
		if n.Type == nethtml.ElementNode {
			nodes[n.Data] = n
		}
	}
	run := CompileRenderViewport(page.DOM, nil, 400, 600, nil)
	m, _ := run(nil)
	if _, ok := m[nodes["div"]]; ok {
		t.Fatal("styled closed child")
	}
	if _, ok := m[nodes["summary"]]; ok {
		t.Fatal("styled second summary")
	}
	if m[nodes["b"].Parent].Before == nil {
		t.Fatal("missing generated summary label")
	}
	if after := m[nodes["p"]].After; after == nil || after.FirstChild == nil || after.FirstChild.Data != "0" {
		t.Fatal("closed content affected counter")
	}
	if _, ok := Compute(page.DOM)[nodes["div"]]; !ok {
		t.Fatal("missing full style")
	}
	n := nodes["details"]
	n.Attr = append(n.Attr, nethtml.Attribute{Key: "open"})
	m, _ = run(nil)
	if _, ok := m[nodes["div"]]; !ok {
		t.Fatal("missing opened child")
	}
}

func TestUnboxedPseudoAttributeInheritance(t *testing.T) {
	root, err := nethtml.Parse(strings.NewReader(`<div data-size="150%" style="font-size:attr(data-size type(<percentage>))"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range root.Descendants() {
		if n.DataAtom != atom.Div {
			continue
		}
		for i, value := range []string{"150%", "300%"} {
			n.Attr[0].Val = value
			styles := Compute(root)
			for _, name := range []string{"before", "after", "backdrop"} {
				c, ok := styles.Pseudo(n, name)
				if !ok || c.Size != float64(24*(i+1)) || styles.Generated(n, name) != nil {
					t.Errorf("%s at %s: size %v, styled %v", name, value, c.Size, ok)
				}
			}
		}
	}
}
