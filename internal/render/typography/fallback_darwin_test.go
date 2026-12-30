package typography

import (
	"math"
	"testing"
)

func TestFallsBackForAnyMissingCharacter(t *testing.T) {
	face, err := staticFace(Style{Size: 16}.bundledFont(), 16)
	if err != nil {
		t.Fatal(err)
	}
	with := withFallback(face, 16)
	for _, ch := range "\u207d\u0e20\u064e\u2170文" {
		if _, ok := face.GlyphAdvance(ch); ok {
			t.Logf("the font has %q itself", ch)
		}
		if _, ok := with.GlyphAdvance(ch); !ok {
			t.Errorf("no glyph for %q", ch)
		}
	}
}

// The widths are those of Chrome on macOS in a font without these characters.
func TestSymbolsComeFromTheFontsChromeUses(t *testing.T) {
	face, err := staticFace(Style{Size: 1000}.bundledFont(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	with := withFallback(face, 1000)
	for ch, want := range map[rune]float64{'▾': 639, '▼': 980, '⇒': 916, '✕': 762, '☰': 879} {
		if _, ok := face.GlyphAdvance(ch); ok {
			t.Logf("the font has %q itself", ch)
			continue
		}
		if got, ok := with.GlyphAdvance(ch); !ok || math.Abs(float64(got)/64-want) > 1 {
			t.Errorf("%q is %v wide, not %v", ch, float64(got)/64, want)
		}
	}
}
