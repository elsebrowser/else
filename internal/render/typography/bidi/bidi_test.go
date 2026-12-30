package bidi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// show puts text in the order it is seen in. Capitals stand for Hebrew letters,
// and brackets for those that start and end an isolate or an embedding.
func show(text string, base uint8) string {
	runes := []rune(text)
	for i, r := range runes {
		switch {
		case r >= 'A' && r <= 'Z':
			runes[i] = 'א' + r - 'A'
		case r == '{':
			runes[i] = RLI
		case r == '}':
			runes[i] = PDI
		case r == '^':
			runes[i] = LRO
		case r == '~':
			runes[i] = RLO
		case r == '$':
			runes[i] = PDF
		}
	}
	levels := Levels(runes, base)
	var out strings.Builder
	for _, i := range Order(levels) {
		r := []rune(text)[i]
		if strings.ContainsRune("{}^~$", r) {
			continue
		}
		if levels[i]&1 == 1 {
			r = Mirror(r)
		}
		out.WriteRune(r)
	}
	return out.String()
}

func TestOrder(t *testing.T) {
	for _, test := range []struct {
		text string
		base uint8
		want string
	}{
		{"abc DEF ghi", 0, "abc FED ghi"},
		{"abc DEF GHI.", 0, "abc IHG FED."},
		{"abc DEF.", 1, ".FED abc"},
		{"hello, world.", 1, ".hello, world"},
		{"ABC 12:30 DEF", 1, "FED 12:30 CBA"},
		{"ABC (abc) DEF", 1, "FED (abc) CBA"},
		{"abc (DEF) ghi", 0, "abc (FED) ghi"},
		{"ABC (DEF) abc", 0, "(FED) CBA abc"},
		{"a (B) C", 1, "C (B) a"},
		{"a {BC, d} e", 0, "a d ,CB e"},
		{"a ~bc$ d", 0, "a cb d"},
		{"A ^BC$ D", 1, "D BC A"},
		{"ABC 5% x", 1, "x 5% CBA"},
	} {
		if got := show(test.text, test.base); got != test.want {
			t.Errorf("%q at %d is shown as %q, want %q", test.text, test.base, got, test.want)
		}
	}
	// European digits after an Arabic letter are Arabic numbers.
	if got := Levels([]rune("ا 1-2"), 1); got[2] != 2 || got[3] != 1 || got[4] != 2 {
		t.Error("levels are", got)
	}
}

func TestNeeded(t *testing.T) {
	for text, want := range map[string]bool{"plain": false, "naïve “日本語” 😀": false, "日本 אב": true, "سلام": true, "a\u202eb": true} {
		if Needed(text) != want {
			t.Errorf("Needed(%q) is not %v", text, want)
		}
	}
}

// A long run of isolates that take their direction from their text must not
// each be read to the end of the paragraph.
func TestManyIsolates(t *testing.T) {
	text := []rune(strings.Repeat("\u2068", 300_000) + "\u05d0")
	start := time.Now()
	if levels := Levels(text, 0); len(levels) != len(text) {
		t.Fatal(len(levels))
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestFirstStrongSkipsNestedIsolates(t *testing.T) {
	for _, tc := range []struct {
		text string
		want rune
	}{
		{"\u2066a\u2069א", RLI},
		{"\u2067א\u2069a", LRI},
		{"\u2068\u2066a\u2069b\u2069א", RLI},
		{"\u2067א", LRI}, // an unmatched inner isolate extends to the end
		{"\u2069א", LRI}, // the strong letter is outside the isolate
	} {
		for _, base := range []uint8{0, 1} {
			text := append([]rune{FSI, ' '}, []rune(tc.text)...)
			got := Levels(text, base)
			text[0] = tc.want
			if want := Levels(text, base); !slices.Equal(got, want) {
				t.Errorf("%q at base %d: got %v, want %v", tc.text, base, got, want)
			}
		}
	}
}
