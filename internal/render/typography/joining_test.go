package typography

import (
	"slices"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

func TestJoin(t *testing.T) {
	const alef, beh, lam, fatha = 'ا', 'ب', 'ل', '\u064e'
	never := func(int) bool { return false }
	for _, tc := range []struct {
		text   string
		parted func(int) bool
		want   []rune
	}{
		{"abc", never, nil},
		{"ا ب", never, nil},
		{"ببب", never, []rune{formed(beh, initial), formed(beh, medial), formed(beh, final)}},
		// Alef doesn't join what comes after it.
		{"باب", never, []rune{formed(beh, initial), formed(alef, final), beh}},
		// Letters join across a mark, but not across a joiner that stops them.
		{"ب\u064eب", never, []rune{formed(beh, initial), fatha, formed(beh, final)}},
		{"ب\u200cب", never, nil},
		{"\u200dب", never, []rune{'\u200d', formed(beh, final)}},
		{"ببب", func(i int) bool { return i == 1 }, []rune{beh, formed(beh, initial), formed(beh, final)}},
		{"👩\u200d👩", never, nil},
	} {
		if got := Join([]rune(tc.text), tc.parted); !slices.Equal(got, tc.want) {
			t.Errorf("%q: %x, want %x", tc.text, got, tc.want)
		}
	}
	for _, b := range blocks {
		for _, r := range b {
			for form := range forms {
				if got, f := letter(formed(r, form)); got != r || f != form {
					t.Errorf("form %d of %x is form %d of %x", form, r, f, got)
				}
			}
		}
	}
}

// formsFace has the letters and forms that it is given, each a pixel wider than
// the last.
type formsFace struct {
	font.Face
	has []rune
}

func (f formsFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	i := slices.Index(f.has, r)
	return fixed.I(i + 1), i >= 0
}

func TestJoinFace(t *testing.T) {
	// The font's own form comes first, then that of Unicode, then the letter.
	face := joinFace{formsFace{has: []rune{'ب', 0xfe91, 0xfe90, formed('ب', initial)}}}
	for form, want := range []int{final: 3, initial: 4, medial: 1} {
		if got, ok := face.GlyphAdvance(formed('ب', form)); !ok || got != fixed.I(want) {
			t.Errorf("form %d is %v wide, want %d", form, got, want)
		}
	}
	if _, ok := face.GlyphAdvance(formed('ت', initial)); ok {
		t.Error("a letter was found that the font doesn't have")
	}
	text := Join([]rune("لا"), func(int) bool { return false })
	with := func(has ...rune) []rune {
		out := slices.Clone(text)
		Ligate(out, func(int, int) font.Face { return joinFace{formsFace{has: has}} })
		return out
	}
	if got := with(0xfefb); !slices.Equal(got, []rune{0xfefb, noForm}) {
		t.Errorf("lam and alef are %x", got)
	}
	if got := with('ل'); !slices.Equal(got, text) {
		t.Errorf("lam and alef with no ligature are %x", got)
	}
}

func TestUnligated(t *testing.T) {
	for features, want := range map[string]bool{"": false, `"liga" 0`: false, `"rlig" 1`: false, `"rlig" 0`: true, `"rlig" off`: true} {
		if got := (Style{Features: features}).Unligated(); got != want {
			t.Errorf("%q: %v", features, got)
		}
	}
}
