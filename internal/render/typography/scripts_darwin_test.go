package typography

import (
	"math"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

func localFont(t *testing.T, name string) *WebFont {
	w := systemMember(name, 0)()
	if w == nil {
		t.Fatal("no " + name)
	}
	w.Tall = true
	return w
}

// The fonts are those that Chrome on macOS draws the letters with.
func TestScriptsHaveTheirOwnFonts(t *testing.T) {
	if hiragino[0]() == nil {
		t.Skip("the fonts of macOS are not here")
	}
	for _, tc := range []struct {
		letter   rune
		language string
		want     twoWeights
	}{
		{'א', "", lucidaGrande}, {'한', "", gothicNeo}, {'あ', "", hiragino}, {'漢', "", pingFang},
		{'漢', "ja", hiragino}, {'漢', "ko", gothicNeo}, {'（', "ja", hiragino}, {'あ', "ko", gothicNeo},
	} {
		if got := scriptFont(Style{Language: tc.language}, tc.letter); got != tc.want[0]() {
			t.Errorf("%q in %q has another font", tc.letter, tc.language)
		}
		if got := scriptFont(Style{Language: tc.language, WebWeight: 700}, tc.letter); got != tc.want[1]() || got == tc.want[0]() {
			t.Errorf("bold %q in %q has another font", tc.letter, tc.language)
		}
	}
	// Heights that Chrome gives lines of 14px Helvetica with these letters.
	face := localFont(t, "Helvetica")
	for text, want := range map[string][2]int{"abc": {13, 3}, "abc א": {14, 3}, "あ": {15, 6}, "漢": {15, 5}, "한": {13, 4}} {
		if up, down := (Faces{}).LineOf(Style{Size: 14, Web: face}, text); up != want[0] || down != want[1] {
			t.Errorf("a line of %q is %d+%d, want %v", text, up, down, want)
		}
	}
	if scriptFont(Style{}, 'a') != nil {
		t.Error("a Latin letter has a font of its own")
	}
}

// Apple SD Gothic Neo has no ñ or ç, which Chrome takes from the next family.
func TestLettersOfTheNextFamily(t *testing.T) {
	first, next := gothicNeo[0](), localFont(t, "Helvetica")
	if first == nil {
		t.Skip("the fonts of macOS are not here")
	}
	alone, _ := (Faces{}).Face(Style{Size: 32, Web: next}).GlyphAdvance('ñ')
	face := (Faces{}).Face(Style{Size: 32, Web: first, Next: next})
	if got, ok := face.GlyphAdvance('ñ'); !ok || got != alone {
		t.Errorf("ñ is %v wide, want %v as in the next family", got, alone)
	}
	own, _ := (Faces{}).Face(Style{Size: 32, Web: first}).GlyphAdvance('n')
	if got, _ := face.GlyphAdvance('n'); got != own {
		t.Errorf("n is %v wide, want %v as in the first family", got, own)
	}
}

// Chrome closes up full-width punctuation in the fonts of the system too.
func TestSystemFontsHaveHalfWidthPunctuation(t *testing.T) {
	w := hiragino[0]()
	if w == nil {
		t.Skip("the fonts of macOS are not here")
	}
	s := Style{Size: 16, Web: w, Language: "ja"}
	for r, want := range map[rune]fixed.Int26_6{'「': 8 * 64, '、': 8 * 64, 'あ': 16 * 64} {
		if got, _ := (Faces{}).Face(s.Half()).GlyphAdvance(r); got != want {
			t.Errorf("%q is %v wide, want %v", r, got, want)
		}
	}
}

// Letters from the font of another script add up from their exact widths, as
// rounding each of them moves the end of a long line.
func TestExactScriptWidths(t *testing.T) {
	latin, hebrew := systemMember("Helvetica", 0)(), lucidaGrande[0]()
	if latin == nil || hebrew == nil {
		t.Skip("no system fonts")
	}
	const many = 100
	s := Style{Size: 15.3, Web: latin}
	i, _ := hebrew.Static.GlyphIndex(nil, '\u05d9')
	units := fixed.Int26_6(hebrew.Static.UnitsPerEm())
	a, err := hebrew.Static.GlyphAdvance(nil, i, units, font.HintingNone)
	if err != nil || i == 0 {
		t.Fatal(i, err)
	}
	faces := Faces{}
	defer faces.Close()
	want := fixed.Int26_6(math.Round(float64(a) / float64(units) * 15.3 * 64 * many))
	if _, got := faces.Measure(s, strings.Repeat("\u05d9", many)); got != want {
		t.Errorf("%d letters are %v wide, want %v", many, got, want)
	}
}
