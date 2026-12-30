package parser

import (
	"slices"
	"strings"
	"testing"
)

func TestLayerRanks(t *testing.T) {
	var s SheetState
	a := s.layer(0, "a")
	b := s.layer(0, "b")
	inner := s.layer(a, "x.y")
	unnamed := s.layer(b, "")
	if s.layer(0, "a.x.y") != inner || s.layer(b, "") == unnamed {
		t.Error("wrong layers found by name")
	}
	want := []int{s.layer(0, "a.x.y"), s.layer(0, "a.x"), a, unnamed, unnamed + 1, b}
	ranks := s.LayerRanks()
	for i, id := range want {
		if ranks[id] != i+1 {
			t.Errorf("layer %d ranks %d, want %d", id, ranks[id], i+1)
		}
	}
	if order := append([]int{0}, want...); !slices.IsSortedFunc(append(want, 0), s.CompareLayers) || slices.IsSortedFunc(order, s.CompareLayers) {
		t.Error("layers compare in another order than they rank")
	}
}

func TestLayersTooDeep(t *testing.T) {
	var s SheetState
	s.layer(0, strings.Repeat("a.", 1000)+"a")
	if len(s.layers) > 64 {
		t.Error("kept", len(s.layers))
	}
}

func TestLayeredAtRules(t *testing.T) {
	for _, src := range []string{
		"@layer a,b; @layer b{ RULE1 } @layer a{ RULE0 }",
		"RULE1 @layer a{ RULE0 }",
		"@layer a{ RULE1 @layer b{ RULE0 } }",
	} {
		rule := func(n string) string {
			return "@keyframes k{from{--x:" + n + "}} @property --p{syntax:'*';inherits:false;initial-value:" + n + "}"
		}
		var s SheetState
		ParseSheet(strings.NewReplacer("RULE0", rule("0"), "RULE1", rule("1")).Replace(src), 800, &s)
		if got := s.Frames["k"][0].Declarations[0].Value + s.Registered["--p"].Initial; got != "11" {
			t.Errorf("%s: got %s", src, got)
		}
	}
}

func TestViewTransitionCascade(t *testing.T) {
	var cache SheetCache
	for range 2 {
		var state SheetState
		parse := func(css string) { cache.Parse(NewSource(css), 800, &state) }
		parse("@view-transition { navigation: auto }")
		if state.ViewTransition == nil || len(state.ViewTransition.Declarations) != 1 {
			t.Fatal("missing unlayered rule")
		}
		parse("@layer low { @view-transition { navigation: none } }")
		if state.ViewTransition.Declarations[0].Value != "auto" {
			t.Fatal("layer displaced unlayered rule")
		}
		parse("@view-transition {}")
		if state.ViewTransition == nil || len(state.ViewTransition.Declarations) != 0 {
			t.Fatal("empty rule did not replace earlier descriptors")
		}
	}
}
