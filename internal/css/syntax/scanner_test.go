package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestScanDelimitedValues(t *testing.T) {
	s := Scanner{Rest: `color:red;content:"a;b";--x:fn(a;b)/*gap*/c;--tail:x\;y`}
	for _, want := range []string{"color:red", `content:"a;b"`, "--x:fn(a;b) c", `--tail:x\;y`} {
		if got, _ := s.Take(";"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	if s.Rest != "" || s.tokens != 10 {
		t.Fatalf("remaining %q, tokens %d", s.Rest, s.tokens)
	}
}

func TestScanLimits(t *testing.T) {
	s := Scanner{Rest: "a;b;c", tokens: maxTokens - 1}
	if got, end := s.Take(";"); got != "a" || end != ';' {
		t.Fatal(got, end)
	}
	if got, end := s.Take(";"); got != "" || end != 0 || s.Rest != "" {
		t.Fatal(got, end, s.Rest)
	}
	s = Scanner{Rest: strings.Repeat("(", MaxDepth+1)}
	if got, _ := s.Take(";"); got != "" || s.Rest != "" {
		t.Fatal(got, s.Rest)
	}
}

func TestSplitting(t *testing.T) {
	if got := SplitTop("a;[b;c];'d;e';f\\;g;", ';'); !slices.Equal(got, []string{"a", "[b;c]", "'d;e'", "f\\;g", ""}) {
		t.Fatal(got)
	}
	if got := SplitValues("var(--a, 2px)solid red", false); !slices.Equal(got, []string{"var(--a, 2px)", "solid", "red"}) {
		t.Fatal(got)
	}
	if got := SplitValues("a, f(b", true); got != nil {
		t.Fatal(got)
	}
	if got := SelectorList("a, :is(b, c), [d=',']"); !slices.Equal(got, []string{"a", ":is(b, c)", "[d=',']"}) {
		t.Fatal(got)
	}
}
