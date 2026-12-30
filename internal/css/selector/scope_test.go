package selector

import "testing"

func TestScopeText(t *testing.T) {
	for prelude, want := range map[string][2]string{
		"@scope":                 {"", ""},
		"@scope (.a)to(  >.b )":  {".a", "> .b"},
		"@scope to (.a, div  p)": {"", ".a, div p"},
	} {
		if start, end, ok := ScopeText(prelude); !ok || start != want[0] || end != want[1] {
			t.Errorf("%s: %q %q %v", prelude, start, end, ok)
		}
	}
	for _, prelude := range []string{"@scope ()", "@scope to", "@scope (> .a)", "@scope (.a) to (.b::before)", "@scoped (.a)"} {
		if _, _, ok := ScopeText(prelude); ok {
			t.Errorf("%s is valid", prelude)
		}
	}
}
