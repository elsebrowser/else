package selector

import "testing"

func TestNamespaceSerialization(t *testing.T) {
	declared := map[string]string{"": "urn:x", "x": "urn:x", "y": "urn:y"}
	for src, want := range map[string]string{"*|e": "*|e", "x|e": "e", "y|e": "y|e", "|e": "|e", "z|e": "", "[y|a]": "[y|a]"} {
		if got, _ := Text(src, declared); got != want {
			t.Errorf("selector %q is %q, not %q", src, got, want)
		}
	}
}

func TestHighlightText(t *testing.T) {
	for src, want := range map[string]string{`::highlight(\31\32\33)`: `::highlight(\31 23)`, "::HIGHLIGHT( Foo )": "::highlight(Foo)"} {
		if got, _ := Text(src, nil); got != want {
			t.Errorf("selector %q is %q, not %q", src, got, want)
		}
	}
}

func TestNestedText(t *testing.T) {
	for _, tc := range []struct {
		src    string
		scoped bool
		want   string
	}{{"> a", false, "& > a"}, {"> a", true, "> a"}, {"b, + a", true, "b, + a"}, {"b", false, "& b"}} {
		if got, _ := NestedText(tc.src, tc.scoped, nil); got != tc.want {
			t.Errorf("selector %q in a scope %v is %q, not %q", tc.src, tc.scoped, got, tc.want)
		}
	}
}
