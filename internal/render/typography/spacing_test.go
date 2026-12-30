package typography

import (
	"encoding/binary"
	"math"
	"testing"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font/gofont/goregular"
)

func words(v ...int) ot.Table {
	var data []byte
	for _, x := range v {
		data = binary.BigEndian.AppendUint16(data, uint16(x))
	}
	return data
}

func TestNormalTrack(t *testing.T) {
	table := words(1, 0, 0, 12, 0, 0, // horizontal header offset
		2, 2, 0, 36, // two tracks, two sizes
		-1, 0, 256, 44, 0, 0, 257, 48,
		10, 0, 20, 0, -30, -50, 20, -20)
	for n := range len(table) {
		if tr := normalTrack(table[:n], 1000); tr != nil {
			t.Fatal("accepted truncated track", n)
		}
	}
	track := normalTrack(table, 1000)
	for size, want := range map[float64]float64{8: .02, 10: .02, 15: 0, 17.5: -.01, 20: -.02, 50: -.02} {
		if got := track.at(size); math.Abs(got-want) > 1e-9 {
			t.Errorf("size %g: %g want %g", size, got, want)
		}
	}
}

func TestPairAdjustments(t *testing.T) {
	// A pair-specific adjustment overrides the class pair in the same lookup.
	explicit := words(1, 12, 4, 0, 1, 18, 1, 1, 7, 1, 8, -50)
	classes := words(2, 24, 4, 0, 34, 42, 2, 2,
		0, 0, 0, -20,
		2, 1, 7, 7, 0, // coverage
		1, 7, 1, 1, // first glyph class
		2, 1, 8, 9, 1) // second glyph class
	f := pairFace{pairData: &pairData{
		glyphs:  map[rune]uint16{'A': 7, 'V': 8, 'W': 9},
		lookups: [][]ot.Table{{explicit, classes}},
	}, scale: 2}
	if f.Kern('A', 'V') != -100 || f.Kern('A', 'W') != -40 || f.Kern('V', 'A') != 0 || f.Kern('A', '?') != 0 {
		t.Fatal("incorrect kerning")
	}
	for _, data := range []ot.Table{explicit, classes} {
		for i := range len(data) {
			data[:i].Pair(7, 8)
		}
	}
}

// Letters that fill a square are only kerned when a page asks for it.
func TestSquareKerning(t *testing.T) {
	data := &pairData{glyphs: map[rune]uint16{'テ': 7, 'ィ': 8}, lookups: [][]ot.Table{{words(1, 12, 4, 0, 1, 18, 1, 1, 7, 1, 8, -50)}}}
	for auto, want := range map[bool]int{true: 0, false: -50} {
		if got := int((pairFace{pairData: data, scale: 1, auto: auto}).Kern('テ', 'ィ')); got != want {
			t.Errorf("auto %v: got %d want %d", auto, got, want)
		}
	}
}

func TestVariablePair(t *testing.T) {
	// The device offset in format 1 is relative to the pair set.
	pairs := words(1, 12, 0x44, 0, 1, 18, 1, 1, 7, 1, 8, -50, 8, 0, 0, 0x8000)
	store := words(1, 0, 12, 1, 0, 28, // region list and item data offsets
		1, 2, 0, 16384, 16384, -16384, -16384, 0, // positive and negative regions
		1, 1, 2, 0, 1, -40)
	store = append(store, 20)
	data := &pairData{glyphs: map[rune]uint16{'A': 7, 'V': 8}, lookups: [][]ot.Table{{pairs}}, store: store}
	for coord, want := range map[float64]int{0: -50, .5: -70, 1: -90, -1: -30} {
		f := pairFace{pairData: data, scale: 1, scalars: store.Scalars([]float64{coord})}
		if got := int(f.Kern('A', 'V')); got != want {
			t.Errorf("%g: got %d want %d", coord, got, want)
		}
	}
}

func TestWebFontKerning(t *testing.T) {
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	glyphs, err := src.CharacterMap()
	if err != nil {
		t.Fatal(err)
	}
	// A single kern feature with one PairPos lookup for AV.
	gpos := words(1, 0, 0, 10, 24,
		1, 0x6b65, 0x726e, 8, 0, 1, 0,
		1, 4, 2, 0, 1, 8,
		1, 12, 4, 0, 1, 18, 1, 1, int(glyphs['A']), 1, int(glyphs['V']), -int(src.UnitsPerEm())/8)
	if err := src.SetTable("GPOS", gpos); err != nil {
		t.Fatal(err)
	}
	face, err := NewWebFont(src, nil).face(Style{Size: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	if got := face.Kern('A', 'V'); got != -2*64 {
		t.Fatalf("AV kern = %v, want -2px", got)
	}
}
