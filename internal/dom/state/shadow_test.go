package state_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
)

func TestComposedParents(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<div id=host lang=en dir=ltr><template shadowrootmode=open><section id=inner lang=fr dir=rtl><slot id=slot></slot><slot id=fallback name=unused><i id=alt>fallback</i></slot></section></template><b id=light>one</b><em id=other slot=missing>two</em></div>`))
	if err != nil {
		t.Fatal(err)
	}
	shadow.Compose(doc)
	nodes := map[string]*html.Node{}
	for n := range doc.Descendants() {
		if id, ok := state.Attr(n, "id"); ok {
			nodes[id] = n
		}
	}
	for _, tt := range []struct{ id, parent, lang, dir string }{
		{"inner", "host", "fr", "rtl"},
		{"light", "host", "en", "ltr"},
		{"other", "host", "en", "ltr"},
		{"alt", "fallback", "fr", "rtl"},
	} {
		n := nodes[tt.id]
		if n == nil || state.TreeParent(n) != nodes[tt.parent] {
			t.Fatalf("expected %s to have parent %s", tt.id, tt.parent)
		}
		budget := 100
		if state.Language(n, &budget) != tt.lang || state.Direction(n, &budget) != tt.dir {
			t.Errorf("expected %s to inherit %s and %s", tt.id, tt.lang, tt.dir)
		}
	}
	if nodes["inner"].Parent != state.ShadowRootOf(nodes["host"]) || nodes["light"].Parent != nodes["slot"] || !state.IsUnassignedContainer(nodes["other"].Parent) {
		t.Fatal("unexpected composed tree")
	}
	if got := slices.Collect(shadow.FlattenedNodes(nodes["slot"])); !slices.Equal(got, []*html.Node{nodes["light"]}) {
		t.Fatal("expected only the assigned node")
	}
	if len(slices.Collect(shadow.FlattenedNodes(nodes["fallback"]))) != 0 {
		t.Fatal("fallback is not assigned")
	}
}

// An id in a style means the element of the same tree, before any other.
func TestSVGByID(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	add := func(parent *html.Node, name, space, id string) *html.Node {
		n := &html.Node{Type: html.ElementNode, Data: name, Namespace: space, Attr: []html.Attribute{{Key: "id", Val: id}}}
		parent.AppendChild(n)
		return n
	}
	outer := add(doc, "mask", "svg", "m")
	host := add(doc, "div", "", "host")
	root := add(host, state.ShadowRoot, "", "")
	inner := add(root, "mask", "svg", "m")
	only := add(root, "mask", "svg", "only")
	in := add(root, "p", "", "")
	ids := state.SVGByID(doc, "mask")
	for _, test := range []struct {
		from *html.Node
		id   string
		want *html.Node
	}{{host, "m", outer}, {in, "m", inner}, {host, "only", only}, {in, "none", nil}} {
		if got := ids.For(test.from, test.id, doc); got != test.want {
			t.Errorf("%s from %s: %v", test.id, test.from.Data, got)
		}
	}
}
