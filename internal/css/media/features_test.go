package media

import (
	"strings"
	"testing"
	"time"
)

func TestMediaTypedArithmetic(t *testing.T) {
	for _, q := range []string{"(width: calc(200vh + 5em))", "(width: calc((50vh * 5em) / 4px))", "(height: calc(100vw - 5.625em))"} {
		if !MatchSize(q, 100, 10) || MatchSize(q, 120, 11) {
			t.Errorf("wrong viewport for %s", q)
		}
	}
}

func TestMediaMath(t *testing.T) {
	for _, q := range []string{
		"(width: min(50em, 110vw, 900px))",
		"(width: max(20em, 800px, 50vw))",
		"(width: clamp(10px, 60em, 800px))",
		"(width: abs(-50em))",
		"(width: calc(sign(-2px) * -800px))",
		"(width: calc(2 * min(25em, max(10px, 100vh))))",
		"(resolution: min(192dpi, 1x))",
	} {
		if !MatchSize(q, 800, 600) {
			t.Errorf("%s did not match", q)
		}
	}
	for _, q := range []string{
		"(width: min(800px, 900dpi))",
		"(width: calc(800px + 0s))",
		"(width: clamp(800px, 800px))",
		"(width: abs(800px, 1px))",
		"(width: max(800px, 1px) 2px)",
	} {
		if MatchSize(q, 800, 600) {
			t.Errorf("%s matched", q)
		}
	}
}

func TestOnlyScreen(t *testing.T) {
	const desktop = "only screen and (min-width: 48rem)"
	for _, tc := range []struct {
		query string
		width int
		want  bool
	}{
		{desktop, -1, true},
		{"(width < max(10px, 20em))", 240, true},
		{"(width > clamp(10px, 60px, 50px))", 55, true},
		{"(width = 100cqw)", 800, true},
		{"(min-aspect-ratio: calc(-1)/2)", 800, true},
		{"(min-aspect-ratio: min(-1, 1)/2)", 800, true},
		{"(width: 8e2px)", 800, true},
		{"(width: 800unknown)", 800, false},
		{"(max-aspect-ratio: 2/calc(-1))", 800, true},
		{"(min-aspect-ratio: -1/2)", 800, false},
		{"(pointer:fine)", 390, true},
		{"(any-pointer:coarse)", 1280, false},
		{"not (pointer:none) and (min-width:400px)", 390, false},
		{"(pointer:unknown)", 1280, false},
		{desktop, 390, false},
		{"(min-width:30em)and (max-width:60em)", 600, true},
		{"(width < 10px)or (width > 100px)", 600, true},
		{desktop, 768, true},
		{desktop, 1280, true},
		{"print, ONLY SCREEN and (max-width: 390px)", 390, true},
		{"only print", 1280, false},
		{"not print, speech", 1280, true},
		{"not print", -1, true},
		{"only (min-width: 48rem)", 1280, false},
	} {
		if Match(tc.query, tc.width) != tc.want {
			t.Errorf("Match(%q, %d) want %t", tc.query, tc.width, tc.want)
		}
	}
}

func TestWidthRanges(t *testing.T) {
	const wide = "(width >= calc(1rem * 2 + (15rem + 2rem) * 2 + 31rem))"
	if !Match(wide, 1072) || Match(wide, 1071) || !Match(wide, -1) {
		t.Fatal("calculated breakpoint")
	}
	for _, q := range []string{"(width < 400px) or (width > 900px)", "not (width > 390px)", "screen and (390px >= width)", "(width = 390px)"} {
		if !Match(q, 390) || Match(q, 500) {
			t.Error(q)
		}
	}
	if Match("not (hover:hover)", 390) || Match("(width > bogus)", 390) {
		t.Error("unsupported condition matched")
	}
}

// Brackets nested without limit take time that grows with the square of
// their depth, so a deep query matches nothing.
func TestMediaDepth(t *testing.T) {
	nested := func(depth int) string {
		return strings.Repeat("(not ", depth) + "(width)" + strings.Repeat(")", depth)
	}
	if !Match(nested(4), 800) {
		t.Error("shallow query does not match")
	}
	start := time.Now()
	if Match(nested(200_000), 800) {
		t.Error("deep query matches")
	}
	if _, ok := Condition(nested(200_000), func(string, string) (bool, bool) { return true, true }); ok {
		t.Error("deep condition is valid")
	}
	if time.Since(start) > time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}
