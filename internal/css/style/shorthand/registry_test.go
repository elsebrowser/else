package shorthand

import (
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/css/syntax"
)

func TestMarginSides(t *testing.T) {
	_, names := New(Readers{})
	margin := names["margin"]
	if !slices.Equal(margin.Sets, []string{"margin-top", "margin-right", "margin-bottom", "margin-left"}) {
		t.Fatalf("margin sets %v", margin.Sets)
	}
	tokens, ok := syntax.Tokens("1px 2px 3px")
	if !ok {
		t.Fatal("invalid test input")
	}
	if got, ok := margin.Split(tokens); !ok || !slices.Equal(got, []string{"1px", "2px", "3px", "2px"}) {
		t.Errorf("margin split into %v, ok = %t", got, ok)
	}
}
