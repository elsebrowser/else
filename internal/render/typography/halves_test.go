package typography

import (
	"testing"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestSingleAdjustment(t *testing.T) {
	// Glyphs 7 and 9 are moved by -500 and lose 1000 and 400 of their advance.
	each := words(2, 16, 5, 2, -500, -1000, -500, -400, 1, 2, 7, 9)
	same := words(1, 10, 5, -500, -1000, 1, 1, 7)
	for _, c := range []struct {
		table ot.Table
		glyph int
		want  shift
		ok    bool
	}{{each, 7, shift{-500, -1000}, true}, {each, 9, shift{-500, -400}, true}, {each, 8, shift{}, false}, {same, 7, shift{-500, -1000}, true}} {
		if got, ok := singleShift(c.table, c.glyph); got != c.want || ok != c.ok {
			t.Errorf("glyph %d: %v %t", c.glyph, got, ok)
		}
	}
	for n := range len(each) {
		singleShift(each[:n], 9) // must not fail on a table that is cut short
	}
}

func TestHalfFace(t *testing.T) {
	source, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := opentype.NewFace(source, &opentype.FaceOptions{Size: 20, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	half := halfFace{whole, map[rune]shift{'(': {-100, -200}}, 20 * 64 / 1000.}
	if got, want := font.MeasureString(half, "(a"), font.MeasureString(whole, "(a")-fixed.I(4); got != want {
		t.Errorf("%v wide, want %v", got, want)
	}
	a, _, _ := whole.GlyphBounds('(')
	if b, _, _ := half.GlyphBounds('('); a.Min.X-b.Min.X != fixed.I(2) {
		t.Errorf("moved from %v to %v", a.Min.X, b.Min.X)
	}
}
