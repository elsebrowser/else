package style

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/variable"

	nethtml "golang.org/x/net/html"
)

func TestKeywordsUndoAlignment(t *testing.T) {
	for _, test := range []struct{ set, undo string }{
		{"align-items: center", "align-items: normal"},
		{"align-items: center", "align-items: unset"},
		{"align-content: center", "align-content: initial"},
		{"justify-content: center", "justify-content: normal"},
		{"justify-content: center", "justify-content: stretch"},
		{"gap: 1px 2px", "gap: normal"},
		{"column-gap: 1px", "column-gap: normal"},
		{"flex-direction: column", "flex-direction: initial"},
		{"float: left", "float: unset"},
		{"visibility: collapse", "visibility: initial"},
		{"container-name: x", "container-name: none"},
	} {
		read := func(src string) string {
			c := defaults(&nethtml.Node{Type: nethtml.ElementNode, Data: "div"}, Initial())
			a := resolver{width: 800, height: 600}
			a.applyRules(&c, &Computed{Inherited: Initial()}, 16, []cascade.Rule{{Declarations: parser.Declarations(src)}}, false)
			rows := strings.Split(c.Resolved(), "\n")
			slices.Sort(rows) // some come from a map
			return strings.Join(append(rows, strings.TrimSuffix(c.Float, "none"), c.Justify, c.AlignItems, c.AlignContent), "\n")
		}
		initial := read("")
		if got := read(test.set + ";" + test.undo); got != initial {
			t.Errorf("%s does not undo %s:\n%s\n%s", test.undo, test.set, got, initial)
		}
	}
}

func TestDeclaredOnlyForScripts(t *testing.T) {
	doc, err := nethtml.Parse(strings.NewReader(`<style>p { float: left }</style><p>`))
	if err != nil {
		t.Fatal(err)
	}
	styles, _ := ComputePage(doc, nil, 800)
	for n, c := range styles {
		if c.declared != nil {
			t.Errorf("%s keeps its declarations", n.Data)
		}
	}
}

// Styles from two cascades of the same page are alike, whatever nodes they
// name, and a difference anywhere in one is found.
func TestAlike(t *testing.T) {
	const page = `<style>.q::before{content:"> "} li{list-style-image:url(a.png)} p{margin:1em 0;font-family:Georgia,serif;transition:color 1s;box-shadow:0 0 2px red;grid-template-areas:"a b"}</style>
<body><ul><li>one</ul><p class=q style="background:url(b.png);transform:rotate(3deg)">two</p>`
	cascade := func(markup string) map[string]Computed {
		doc, err := nethtml.Parse(strings.NewReader(markup))
		if err != nil {
			t.Fatal(err)
		}
		styles, _ := ComputeViewport(doc, nil, 600, 400, nil, nil)
		named := map[string]Computed{}
		for n, c := range styles {
			if n.Type == nethtml.ElementNode {
				named[n.Data] = c
			}
		}
		return named
	}
	a, b := cascade(page), cascade(page)
	if len(a) < 8 || len(a) != len(b) {
		t.Fatalf("%d and %d styles", len(a), len(b))
	}
	for name, c := range a {
		other := b[name]
		if !c.Alike(&other, nil) {
			t.Errorf("%s is unlike itself", name)
		}
	}
	for _, edit := range [][3]string{
		{"p", "margin:1em 0", "margin:2em 0"}, {"p", "Georgia", "Verdana"}, {"p", "2px red", "5px red"}, {"p", `"a b"`, `"c d"`},
		{"p", "rotate(3deg)", "rotate(6deg)"}, {"p", "url(b.png)", "url(c.png)"}, {"::before", `"> "`, `"< "`}, {"li", "url(a.png)", "url(z.png)"},
	} {
		c, other := a[edit[0]], cascade(strings.Replace(page, edit[1], edit[2], 1))[edit[0]]
		if c.Alike(&other, nil) {
			t.Errorf("no difference found in %s with %s for %s", edit[0], edit[2], edit[1])
		}
	}
	// One that is copied is alike, though its slices are the same ones.
	c := a["p"]
	if d := c; !c.Alike(&d, Likeness{}) {
		t.Error("a copy is unlike what it is of")
	}
}

func TestAlikeSliceViews(t *testing.T) {
	checkSliceViews[byte](t)
	checkSliceViews[uint16](t)
}

func checkSliceViews[T byte | uint16](t *testing.T) {
	t.Helper()
	a, b := make([]T, 301), make([]T, 301)
	b[300] = 1
	for _, lengths := range [][2]int{{300, 301}, {301, 300}} {
		known := Likeness{}
		for _, n := range lengths {
			if sameValue(reflect.ValueOf(a[:n]), reflect.ValueOf(b[:n]), known) != (n == 300) {
				t.Fatalf("comparison reused a result for a different slice length in %v", lengths)
			}
		}
	}
}

func TestAlikePageReferences(t *testing.T) {
	a, b := Computed{}, Computed{}
	a.Marker = &nethtml.Node{Data: "old"}
	b.Marker = &nethtml.Node{Data: "new"}
	a.vars = &variable.Scope{}
	if !a.Alike(&b, Likeness{}) {
		t.Fatal("page-specific nodes or custom properties prevented reuse")
	}
	b.Marker = nil
	if a.Alike(&b, Likeness{}) {
		t.Fatal("missing marker ignored")
	}
}

func BenchmarkAlike(b *testing.B) {
	a, c := Computed{}, Computed{}
	known := Likeness{}
	for b.Loop() {
		if !a.Alike(&c, known) {
			b.Fatal("identical styles differ")
		}
	}
}

// A property read on its own has the value it has among all of them.
func TestResolvedValue(t *testing.T) {
	for _, src := range []string{
		"",
		"color: oklch(0.5 0.1 20); background: color(srgb 1 0 0 / .5) no-repeat 3px 20% / cover; content: 'a;b: c'",
		"margin: 1px 2% auto; padding: 1em; border: 2px dotted red; border-radius: 4px 5%; outline: 2.5px solid",
		"display: grid; gap: 3px; min-width: 10px; flex-basis: 20%; top: 5px; transform: rotate(3deg); order: 2",
		"font: italic 700 20px/1.5 serif; text-shadow: 1px 1px red; text-decoration: underline; letter-spacing: 2px; tab-size: 3",
		"mask-image: none; appearance: none; -webkit-font-smoothing: antialiased; user-select: none; container: a / size",
	} {
		c := defaults(&nethtml.Node{Type: nethtml.ElementNode, Data: "div"}, Initial())
		a := resolver{width: 800, height: 600}
		a.applyRules(&c, &Computed{Inherited: Initial()}, 16, []cascade.Rule{{Declarations: parser.Declarations(src)}}, false)
		all := map[string]string{}
		for _, row := range parser.Declarations(c.Resolved()) {
			all[row.Name] = row.Value
		}
		if len(all) < 50 {
			t.Fatalf("%q has only %d properties", src, len(all))
		}
		for name, want := range all {
			if got := c.ResolvedValue(name); got != want {
				t.Errorf("%q: %s is %q alone and %q among the rest", src, name, got, want)
			}
		}
		if got := c.ResolvedValue("no-such-property"); got != "" {
			t.Errorf("an unknown property is %q", got)
		}
	}
}
