package typography

import (
	"image"
	"math"
	"math/bits"
	"unicode"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// Read only horizontal pair advances from decoded fonts. The
// variable outline renderer supplies glyphs and advances, but no kerning.
// https://learn.microsoft.com/en-us/typography/opentype/spec/gpos
type pairData struct {
	apple   applePairs
	glyphs  map[rune]uint16
	lookups [][]ot.Table // adjustments of pairs
	singles [][]ot.Table // and of letters by themselves
	store   ot.Table
}

func fontPairs(src *fonts.Font) *pairData {
	data, _ := src.Table("GPOS")
	var pairs pairData
	pairs.lookups, pairs.singles = ot.Table(data).KernLookups()
	if len(pairs.lookups) == 0 && len(pairs.singles) == 0 {
		kern, _ := src.Table("kern")
		kerx, _ := src.Table("kerx")
		pairs.apple = readApplePairs(kern, kerx)
		if len(pairs.apple) == 0 {
			return nil
		}
	}
	glyphs, err := src.CharacterMap()
	if err != nil {
		return nil
	}
	pairs.glyphs = glyphs
	if def, _ := src.Table("GDEF"); ot.Table(def).U16(2) >= 3 {
		pairs.store = ot.Table(def).Offset32(14)
	}
	return &pairs
}

// square are the scripts whose letters all fill a square.
var square = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana}

type pairFace struct {
	font.Face
	*pairData
	scale   float64
	scalars []float64
	auto    bool // leave pairs of Chinese and Japanese letters alone, which fill squares
}

func (f pairFace) Kern(a, b rune) fixed.Int26_6 {
	return fixed.Int26_6(math.Round(f.adjustment(a, b) * f.scale))
}

// adjustment is the space to add between two letters, in font units.
func (f pairFace) adjustment(a, b rune) float64 {
	if f.auto && a >= 0x2e80 && b >= 0x2e80 && unicode.In(a, square...) && unicode.In(b, square...) {
		return 0
	}
	x, y := int(f.glyphs[a]), int(f.glyphs[b])
	if x == 0 || y == 0 {
		return 0
	}
	total := float64(f.apple.adjustment(x, y))
	for _, lookup := range f.lookups {
		for _, sub := range lookup {
			if advance, variation, ok := sub.Pair(x, y); ok {
				total += float64(advance) + f.delta(variation)
				break
			}
		}
	}
	return total
}

// singleShift is how far to move a letter, and the width to add to it, in font
// units. A font can space its small sizes out this way.
func (f pairFace) single(r rune) (shift, advance float64) {
	if f.pairData == nil || len(f.singles) == 0 {
		return 0, 0
	}
	glyph := int(f.glyphs[r])
	for _, lookup := range f.singles {
		for _, sub := range lookup {
			index := sub.At(sub.U16(2)).Index(glyph, true)
			if index < 0 {
				continue
			}
			format, p := sub.U16(4), 6
			if sub.U16(0) == 2 {
				p = 8 + index*2*bits.OnesCount8(uint8(format))
			}
			// The fields are in the order of their bits: a placement and an
			// advance on each axis, then how each varies.
			var fields [8]int
			for i := range fields {
				if format>>i&1 != 0 {
					fields[i] = sub.U16(p)
					p += 2
				}
			}
			shift += float64(int16(fields[0])) + f.delta(sub.At(fields[4]))
			advance += float64(int16(fields[2])) + f.delta(sub.At(fields[6]))
			break
		}
	}
	return shift, advance
}

func (f pairFace) units(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v * f.scale)) }

func (f pairFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	a, ok := f.Face.GlyphAdvance(r)
	_, more := f.single(r)
	return a + f.units(more), ok
}

func (f pairFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	b, a, ok := f.Face.GlyphBounds(r)
	shift, more := f.single(r)
	return b.Add(fixed.Point26_6{X: f.units(shift)}), a + f.units(more), ok
}

func (f pairFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	shift, more := f.single(r)
	dot.X += f.units(shift)
	rect, mask, at, a, ok := f.Face.Glyph(dot, r)
	return rect, mask, at, a + f.units(more), ok
}

func (f pairFace) delta(index ot.Table) float64 {
	if index.U16(4) != 0x8000 {
		return 0
	}
	return f.store.Delta(index.U16(0), index.U16(2), f.scalars)
}
