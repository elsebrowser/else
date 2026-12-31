package style

import (
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// TestAgain checks that edits which are styled again on their own leave the
// same styles as the whole page would have.
func TestAgain(t *testing.T) {
	const css = `
		div { color: red } .on { color: blue; font-size: 2em } .on b { width: 3em } b { width: 1px }
		[data-fit] b { height: 5px } .next + p { color: green } div:has(.inner) { color: teal }
		li { display: list-item }
		div:is(.missing, [data-present]) + p { width: 8px }
		p:nth-child(1 of [data-pick], p) { color: red }
		.late:is(.x + .late) { top: 1px } b:where([data-near] *) { left: 1px }`
	const body = `<s class="on inner late x"></s><main><div id=a><b id=b>x<i id=i>y</i></b></div><p id=p>z</p><ul><li>1</ul></main>`
	for _, test := range []struct {
		id, name, value string
		inside, again   bool
	}{
		{"a", "style", "width: 9px; font-size: 30px", true, true},
		{"a", "class", "on", true, true},
		{"a", "data-pick", "", false, false},
		{"a", "data-fit", "small", true, true},
		{"a", "data-near", "", true, true},
		{"a", "aria-expanded", "true", true, true},
		{"a", "class", "missing", false, false}, // discarded branch would now match
		{"a", "class", "next", false, false},    // styles a sibling
		{"i", "class", "inner", false, false},   // and an ancestor
		{"i", "class", "late", true, true},
		{"i", "class", "x", false, false},
		{"a", "dir", "rtl", false, false},
		{"i", "class", "unknown", true, true},
		{"b", "style", "display: none", true, true},
		{"a", "style", "counter-increment: n", true, false},
	} {
		root, err := html.Parse(strings.NewReader("<!doctype html><style>" + css + "</style>" + body))
		if err != nil {
			t.Fatal(err)
		}
		page := CompileViewport(root, nil, 800, 600)
		styles, _ := page.All()
		var n *html.Node
		for k := range root.Descendants() {
			if id, _ := state.Attr(k, "id"); id == test.id {
				n = k
			}
		}
		if got := page.Inside(n, test.name, "", test.value); got != test.inside {
			t.Errorf("%s %s=%q stays inside: %v", test.id, test.name, test.value, got)
		}
		if !test.inside {
			continue
		}
		n.Attr = append(n.Attr, html.Attribute{Key: test.name, Val: test.value})
		if got := page.Again(styles, nil, []*html.Node{n}); got != test.again {
			t.Errorf("%s %s=%q styled again: %v", test.id, test.name, test.value, got)
		}
		if !test.again {
			continue
		}
		want, _ := CompileViewport(root, nil, 800, 600).All()
		if len(styles) != len(want) {
			t.Errorf("%s=%q left %d styles, want %d", test.name, test.value, len(styles), len(want))
		}
		for k, c := range want {
			if !reflect.DeepEqual(styles[k], c) {
				t.Errorf("%s=%q left %s with other styles", test.name, test.value, k.Data)
			}
		}
	}
}

// TestAgainInShadowTree checks the same of elements in shadow trees, their
// hosts, and what is in their slots.
func TestAgainInShadowTree(t *testing.T) {
	const body = `<style>x-a { color: red; font-size: 20px } .on { color: blue; font-size: 2em } .on b { width: 3em } div { color: teal }</style>
		<div id=out><x-a id=host><template shadowrootmode=open>
			<style>:host { letter-spacing: 2px } .on { color: lime; font-size: 3em } .on slot { font-weight: 700 } ::slotted(.on) { width: 7px } i { height: 1em }</style>
			<p id=top><i>x</i></p>
			<div id=around><slot></slot></div>
			<x-b><template shadowrootmode=open><style>u { width: 1em }</style><u id=deep>y</u></template></x-b>
		</template><b id=slotted>z<i id=within>w</i></b></x-a></div>`
	for _, id := range []string{"out", "host", "top", "around", "slotted", "within", "deep"} {
		for _, attr := range []html.Attribute{{Key: "class", Val: "on"}, {Key: "style", Val: "font-size: 30px; color: navy"}, {Key: "inert"}} {
			root, err := html.Parse(strings.NewReader("<!doctype html>" + body))
			if err != nil {
				t.Fatal(err)
			}
			shadow.Compose(root)
			page := CompileViewport(root, nil, 800, 600)
			styles, _ := page.All()
			var n *html.Node
			for k := range root.Descendants() {
				if name, _ := state.Attr(k, "id"); name == id {
					n = k
				}
			}
			if n == nil {
				t.Fatalf("no %s", id)
			}
			inside := page.Inside(n, attr.Key, "", attr.Val)
			n.Attr = append(n.Attr, attr)
			if !inside {
				if attr.Key != "class" {
					t.Errorf("%s of %s changes other elements", attr.Key, id)
				}
				continue
			}
			if !page.Again(styles, nil, []*html.Node{n}) {
				t.Errorf("%s of %s styled the whole page", attr.Key, id)
				continue
			}
			want, _ := CompileViewport(root, nil, 800, 600).All()
			if len(styles) != len(want) {
				t.Errorf("%s of %s left %d styles, want %d", attr.Key, id, len(styles), len(want))
			}
			for k, c := range want {
				if !reflect.DeepEqual(styles[k], c) {
					t.Errorf("%s of %s left %s with other styles", attr.Key, id, k.Data)
				}
			}
		}
	}
}

// TestAgainFirstLetter checks that a block that is styled again on its own
// keeps its first letter.
func TestAgainFirstLetter(t *testing.T) {
	root, err := html.Parse(strings.NewReader("<!doctype html><style>p::first-letter { color: green } .on { color: blue } .on::first-letter { color: red }</style><s class=on></s><p id=p><b>word</b></p>"))
	if err != nil {
		t.Fatal(err)
	}
	page := CompileViewport(root, nil, 800, 600)
	styles, _ := page.All()
	var p *html.Node
	for n := range root.Descendants() {
		if id, _ := state.Attr(n, "id"); id == "p" {
			p = n
		}
	}
	for range 2 {
		p.Attr = append(p.Attr[:1], html.Attribute{Key: "class", Val: "on"})
		if !page.Again(styles, nil, []*html.Node{p}) {
			t.Fatal("not styled again")
		}
		c, ok := styles.Pseudo(p, "first-letter")
		if !ok || c.Colour.R != 255 || c.Colour.G != 0 {
			t.Fatalf("first letter is %v, %v", c.Colour, ok)
		}
		if text := p.FirstChild.FirstChild; styles[text].FirstLetter != styles[p].letter {
			t.Error("the text starts with another first letter")
		}
	}
}

func TestRestyleHas(t *testing.T) {
	for _, tc := range []struct{ sel, name, value, want string }{
		{".card:has(.error) b", "class", "error", "article"},
		{".card:has(> .error)", "class", "error", "section"},
		{"article:has(> .error)", "class", "error", "i"},
		{"#outer:has([data-open]) b", "data-open", "", "article"},
		{"section:has(> [aria-expanded=true])", "aria-expanded", "true", "section"},
		{"section:has([class~=error]), article:has(.error)", "class", "error", "article"},
		{"section:has(.error), article:has(.bad)", "class", "error bad", "article"},
		{"section:has(.error) + b", "class", "error", "article"},
		{"section:has(+ .error)", "class", "error", "section"},
		{"i:has(~ .error)", "class", "error", "section"},
		{".error + b", "class", "error", "section"},
		{"section:has(.error) ~ b, .error + b", "class", "error", "article"},
		{"article:has(> section > .error)", "class", "error", ""},
		{"article:not(:has(.error))", "class", "error", ""},
		{"section:has(.error), .error ~ b", "class", "error", "section"},
		{"section:has(.missing)", "class", "missing", ""},
		{"section:has(.error), :nth-child(1 of .error)", "class", "error", ""},
		{"body:has(.error)", "class", "error", ""},
		{"body:has([data-flag])", "data-flag", "yes", ""},
	} {
		t.Run(tc.sel, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(`<!doctype html><style>` + tc.sel + `{color:red}</style><s class="error bad"></s><article class=card id=outer><section class=card><i></i><b>x</b></section><b>y</b></article>`))
			if err != nil {
				t.Fatal(err)
			}
			n := doc.LastChild.LastChild.LastChild.FirstChild.FirstChild
			page := CompileViewport(doc, nil, 800, 600)
			styles, _ := page.All()
			from, to := "", tc.value
			for _, add := range []bool{true, false} {
				root := page.RestyleRoot(n, tc.name, from, to)
				if root == nil {
					if tc.want != "" {
						t.Fatalf("full pass, want %s", tc.want)
					}
					return
				}
				if root.Data != tc.want {
					t.Fatalf("root %s, want %q", root.Data, tc.want)
				}
				if add {
					n.Attr = []html.Attribute{{Key: tc.name, Val: to}}
				} else {
					n.Attr = nil
				}
				if !page.Again(styles, nil, []*html.Node{root}) {
					t.Fatal("failed incremental pass")
				}
				want, _ := CompileViewport(doc, nil, 800, 600).All()
				if !reflect.DeepEqual(styles, want) {
					t.Fatalf("incremental styles differ after add=%v", add)
				}
				from, to = to, from
			}
		})
	}
}

func TestHasEditedElement(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>article:has(.notice.error){color:red} .error{width:20px}</style><s class=error></s><article><i class=notice></i></article>`))
	n := doc.LastChild.LastChild.LastChild.FirstChild
	page := CompileViewport(doc, nil, 800, 600)
	styles, _ := page.All()
	for _, tc := range []struct {
		class string
		want  *html.Node
	}{
		{"error", n}, // Neither value matches both classes.
		{"notice error", n.Parent},
		{"notice", n.Parent},
		{"error", n},
	} {
		from := n.Attr[0].Val
		root := page.RestyleRoot(n, "class", from, tc.class)
		if root != tc.want {
			t.Fatalf("%q to %q: root %p, want %p", from, tc.class, root, tc.want)
		}
		n.Attr[0].Val = tc.class
		if !page.Again(styles, nil, []*html.Node{root}) {
			t.Fatal("failed incremental pass")
		}
		want, _ := CompileViewport(doc, nil, 800, 600).All()
		if !reflect.DeepEqual(styles, want) {
			t.Fatalf("incremental styles differ after %q to %q", from, tc.class)
		}
	}
}

func TestHasOtherMatch(t *testing.T) {
	for _, tc := range []struct{ sel, body string }{
		{".box:has(.error)", "<b class=error></b>"},
		{".box:has(> .error)", "<b class=error></b>"},
		{".box:has(> .error)", "<span><b class=error></b></span>"},
		{".box:has(.error), .box:has(i.error)", "<b class=error></b>"},
		{".box:has(.error)", "<b></b>"},
	} {
		doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>` + tc.sel + `{color:red} i.error{width:20px}</style><article class=box><i class=error></i>` + tc.body + `</article>`))
		n := doc.LastChild.LastChild.LastChild.FirstChild
		page := CompileViewport(doc, nil, 800, 600)
		styles, _ := page.All()
		root := page.RestyleRoot(n, "class", "error", "")
		if root != n.Parent {
			t.Fatalf("%s %s did not select the article", tc.sel, tc.body)
		}
		n.Attr = nil
		if !page.Again(styles, nil, []*html.Node{root}) {
			t.Fatal("full pass")
		}
		want, _ := CompileViewport(doc, nil, 800, 600).All()
		if !reflect.DeepEqual(styles, want) {
			t.Fatal("other match", tc.sel)
		}
	}
}

func TestChildRoot(t *testing.T) {
	for _, tc := range []struct{ sel, want string }{
		{"header:has(.flag)", "div"},
		{"article:not(:has(.flag))", "article"},
		{":where(article:has(.flag)) + b", "main"},
		{"div:not(:empty) ~ b", "article"},
		{"div:has(~ b .flag)", ""},
		{"div:empty + b", "article"},
		{"article:has(> div:empty)", "article"},
	} {
		t.Run(tc.sel, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>` + tc.sel + `{color:red}</style><header></header><main><article><div></div><b></b></article><b></b></main>`))
			parent := doc.LastChild.LastChild.LastChild.FirstChild.FirstChild
			styles, _ := CompileViewport(doc, nil, 800, 600).All()
			parent.AppendChild(&html.Node{Type: html.ElementNode, Data: "span", Attr: []html.Attribute{{Key: "class", Val: "flag"}}})
			p := CompileViewport(doc, nil, 800, 600)
			root := p.ChildRoot(parent)
			if root == nil {
				if tc.want != "" {
					t.Fatal("unexpected full pass")
				}
				return
			}
			if root.Data != tc.want {
				t.Fatalf("root %s want %q", root.Data, tc.want)
			}
			if !p.Again(styles, nil, []*html.Node{root}) {
				t.Fatal("failed incremental pass")
			}
			want, _ := CompileViewport(doc, nil, 800, 600).All()
			if !reflect.DeepEqual(styles, want) {
				t.Fatal("child edit differs from fresh pass")
			}
		})
	}
}
