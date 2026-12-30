package shadow

import (
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

func TestHostEligibility(t *testing.T) {
	for _, tt := range []struct {
		name, namespace string
		want            bool
	}{
		{"section", "", true}, {"x-card", "", true}, {"input", "", false}, {"title", "", false}, {"x-card", "svg", false},
	} {
		n := &html.Node{Type: html.ElementNode, Data: tt.name, Namespace: tt.namespace}
		if CanHost(n) != tt.want {
			t.Errorf("CanHost(%q in %q) = %v", tt.name, tt.namespace, !tt.want)
		}
	}
}

func TestNestedScopes(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<div id=outer><template shadowrootmode=open>
 <x-card id=card exportparts="label:title"><template shadowrootmode=closed>
 <b id=part part=label></b><slot id=first></slot><slot id=second>fallback</slot>
 </template><slot id=forward></slot></x-card>
 </template><i id=light></i></div>`))
	if err != nil {
		t.Fatal(err)
	}
	Compose(doc)
	nodes := map[string]*html.Node{}
	for n := range doc.Descendants() {
		if id, ok := state.Attr(n, "id"); ok {
			nodes[id] = n
		}
	}
	outer, inner := state.ShadowRootOf(nodes["outer"]), state.ShadowRootOf(nodes["card"])
	if outer == nil || inner == nil {
		t.Fatal("missing shadow root")
	}
	of := Index(doc)
	if of[nodes["part"]] != inner || of[nodes["forward"]] != outer || of[nodes["light"]] != nil {
		t.Fatal("slot assignment changed tree membership")
	}
	if got := slices.Collect(FlattenedNodes(nodes["first"])); !slices.Equal(got, []*html.Node{nodes["light"]}) {
		t.Fatal("first slot did not forward the light child")
	}
	if slot := nodes["second"]; state.HasAssignedNodes(slot) || slot.FirstChild == nil || slot.FirstChild.Data != "fallback" {
		t.Fatal("duplicate slot lost fallback content")
	}
	if got := PartNames(nodes["card"], []string{"label", "private"}); !slices.Equal(got, []string{"title"}) {
		t.Errorf("exported names = %v", got)
	}
	if got := Within(of, nodes["part"]); !slices.Equal(got, []*html.Node{inner, outer, nil}) {
		t.Fatal("exported part must be visible in both shadow trees and the document")
	}
}
