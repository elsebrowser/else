package syntax

import "testing"

func TestIdentifierEscapes(t *testing.T) {
	for _, tc := range []struct{ raw, name, rest string }{
		{"\\41\r\nbc!", "Abc", "!"},
		{"\\000041b", "Ab", ""},
		{"\\0 \\d800 \\110000", "���", ""},
		{"a\\", "a�", ""},
		{"a\\\nb", "", "a\\\nb"},
		{"\\é\\-2.", "é-2", "."},
	} {
		if name, rest := Identifier(tc.raw); name != tc.name || rest != tc.rest {
			t.Errorf("Identifier(%q) = %q, %q, want %q, %q", tc.raw, name, rest, tc.name, tc.rest)
		}
	}
}

func TestQuotedContinuation(t *testing.T) {
	if text, rest, ok := Quoted("'a\\\r\nb\\21 'tail"); !ok || text != "ab!" || rest != "tail" {
		t.Errorf("got %q, %q, %v", text, rest, ok)
	}
	if _, _, ok := Quoted("'a\nb'"); ok {
		t.Error("accepted unescaped newline")
	}
}

func TestASCIILower(t *testing.T) {
	if got := ASCIILower("AK\xffZ"); got != "aK\xffz" {
		t.Errorf("changed non-ASCII bytes: %q", got)
	}
}
