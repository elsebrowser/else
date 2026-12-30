package typography

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"github.com/coalaura/fonts"
	"golang.org/x/text/unicode/norm"
)

// markData is where a font puts marks on its letters.
type markData struct {
	glyphs map[rune]uint16
	tables []ot.Table
	store  ot.Table // how the places vary
}

func fontMarks(src *fonts.Font) *markData {
	data, _ := src.Table("GPOS")
	tables := ot.Table(data).MarkBases()
	if len(tables) == 0 {
		return nil
	}
	glyphs, err := src.CharacterMap()
	if err != nil {
		return nil
	}
	marks := &markData{glyphs: glyphs, tables: tables}
	if def, _ := src.Table("GDEF"); ot.Table(def).U16(2) >= 3 {
		marks.store = ot.Table(def).Offset32(14)
	}
	return marks
}

// offset is how far right of and above the start of a letter a mark on it goes,
// in font units.
func (m *markData) offset(base, mark rune, scalars []float64) (x, y float64, ok bool) {
	if m == nil {
		return 0, 0, false
	}
	a, b := int(m.glyphs[base]), int(m.glyphs[mark])
	if a == 0 || b == 0 {
		return 0, 0, false
	}
	at := func(anchor ot.Table, axis int) float64 {
		v := float64(int16(anchor.U16(2 + 2*axis)))
		if anchor.U16(0) == 3 {
			if index := anchor.At(anchor.U16(6 + 2*axis)); index.U16(4) == 0x8000 {
				v += m.store.Delta(index.U16(0), index.U16(2), scalars)
			}
		}
		return v
	}
	for _, t := range m.tables {
		if on, of, ok := t.Anchors(a, b); ok {
			return at(on, 0) - at(of, 0), at(on, 1) - at(of, 1), true
		}
	}
	return 0, 0, false
}

func combining(r rune) bool { return r >= 0x300 && unicode.In(r, unicode.Mn, unicode.Me) }

// anchored is offset in 1/64 px, for letters that the font of the page draws.
func (p *placer) anchored(base, mark rune) (x, y float64, ok bool) {
	w, first := p.style.Web, p.style.First
	if p.widths == nil || !w.covers(base) || !w.covers(mark) || first != nil && (first.covers(base) || first.covers(mark)) {
		return 0, 0, false
	}
	x, y, ok = p.widths.marks.offset(base, mark, p.widths.scalars)
	return x * p.em, y * p.em, ok
}

// composed joins letters with their marks into one character, except where the
// font has the letter and a place on it for the mark, but not the two as one.
func (s Style) composed(text string) string {
	text = norm.NFC.String(text)
	w := s.Web
	if w == nil || w.marks == nil {
		return text
	}
	var out strings.Builder
	from := 0
	for i, r := range text {
		if r < 0xc0 || w.marks.glyphs[r] != 0 || !w.covers(r) {
			continue
		}
		parts := []rune(norm.NFD.String(string(r)))
		if len(parts) < 2 || slices.ContainsFunc(parts[1:], func(mark rune) bool {
			_, _, ok := w.marks.offset(parts[0], mark, nil)
			return !ok
		}) {
			continue
		}
		out.WriteString(text[from:i])
		out.WriteString(string(parts))
		from = i + utf8.RuneLen(r)
	}
	if from == 0 {
		return text
	}
	return out.String() + text[from:]
}
