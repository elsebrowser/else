package typography

import (
	"slices"
	"testing"
)

func TestScriptLanguage(t *testing.T) {
	// Latin has feature 0 as usual and feature 1 in Turkish.
	g := table16(1, 0, 10, 44, 0)
	g = append(g, table16(1)...)
	g = append(g, "latn"...)
	g = append(g, table16(8, 10, 1)...)
	g = append(g, "TRK "...)
	g = append(g, table16(18, 0, 0xffff, 1, 0, 0, 0xffff, 1, 1)...)
	g = append(g, make([]byte, 44-len(g))...)
	g = append(g, table16(2)...)
	for tag, want := range map[string][]bool{"": {true, false}, "TRK ": {false, true}, "ROM ": {true, false}} {
		if got := g.Script("latn", tag); !slices.Equal(got, want) {
			t.Errorf("%q: %v", tag, got)
		}
	}
	if TextLanguage("tr-TR") != "tr" || TextLanguage("ja") != "ja" || TextLanguage("en") != "" {
		t.Error("wrong languages")
	}
}
