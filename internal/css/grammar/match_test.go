package grammar

import (
	"testing"

	"github.com/elsebrowser/else/internal/css/syntax"
)

func TestSharedRule(t *testing.T) {
	plain := Keywords("left", "right")
	pair := Sequence(Omit(plain), plain)
	for _, tc := range []struct {
		rule        *Rule
		input, want string
		ok          bool
	}{
		{pair, "left RIGHT", "right", true},
		{plain, "LEFT", "left", true},
		{pair, "left", "", false},
		{plain, "left right", "", false},
	} {
		tokens, _ := syntax.Tokens(tc.input)
		got, ok, known := tc.rule.Match(tokens)
		if !known || ok != tc.ok || got != tc.want {
			t.Errorf("%q got %q, %v, %v", tc.input, got, ok, known)
		}
	}
}

func TestStepLimit(t *testing.T) {
	parts := make([]*Rule, maxGrammarSteps+1)
	for i := range parts {
		parts[i] = Keyword("no")
	}
	tokens, _ := syntax.Tokens("yes")
	if _, ok, known := Choice(parts...).Match(tokens); ok || known {
		t.Fatal("exhausted match should be unknown")
	}
}
