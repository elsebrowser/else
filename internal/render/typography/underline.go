package typography

import (
	"encoding/binary"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font/opentype"
)

// UnderlineThickness returns how thick a font says that its underlines should
// be, in pixels. It is false if the font doesn't say.
func (f Faces) UnderlineThickness(s Style) (float64, bool) {
	_, thickness := s.underline()
	return thickness * s.Size, thickness > 0
}

// UnderlinePosition returns how far below the baseline a font says that its
// underlines should be, in pixels. It is false if the font doesn't say.
func (f Faces) UnderlinePosition(s Style) (float64, bool) {
	position, _ := s.underline()
	return -position * s.Size, position != 0
}

// underline reads the position above the baseline and the thickness, in ems.
func (s Style) underline() (position, thickness float64) {
	var source *opentype.Font
	switch {
	case s.Web == nil:
		source = s.bundledFont()
	case s.Web.Static != nil:
		source = s.Web.Static
	default:
		post, _ := s.Web.Source.Table("post")
		if len(post) < 12 {
			return 0, 0
		}
		em := float64(s.Web.Source.UnitsPerEm())
		undo, unds := s.Web.underlineDeltas(s)
		return (signed(post, 8) + undo) / em, (signed(post, 10) + unds) / em
	}
	post := source.PostTable()
	if post == nil {
		return 0, 0
	}
	em := float64(source.UnitsPerEm())
	return float64(post.UnderlinePosition) / em, float64(post.UnderlineThickness) / em
}

// underlineDeltas returns what the variations of a font add to the position and
// the thickness of its underlines, from its MVAR table.
func (w *WebFont) underlineDeltas(s Style) (position, thickness float64) {
	if len(w.Axes) == 0 || !w.Source.HasTable("MVAR") {
		return 0, 0
	}
	table, _ := w.Source.Table("MVAR")
	mvar := ot.Table(table)
	coords, err := w.Source.NormalizeCoordinates(w.coordinates(s))
	if err != nil {
		return 0, 0
	}
	store := mvar.At(mvar.U16(10))
	scalars := store.Scalars(coords)
	size := mvar.U16(6)
	if size < 8 {
		return 0, 0
	}
	for i := range mvar.U16(8) {
		record := mvar.At(12 + i*size)
		if len(record) < 8 {
			break
		}
		switch string(record[:4]) {
		case "undo":
			position = store.Delta(record.U16(4), record.U16(6), scalars)
		case "unds":
			thickness = store.Delta(record.U16(4), record.U16(6), scalars)
		}
	}
	return position, thickness
}

// EmDescent returns how far the em square of a font reaches below the baseline,
// in pixels. The square is as tall as the font's size, and is divided as the
// font's typographic ascent and descent are, or the ones for its lines if it
// has none.
func (f Faces) EmDescent(s Style) float64 {
	var ascent, descent float64
	switch {
	case s.Web == nil:
	case s.Web.Static != nil:
		ascent, descent = float64(s.Web.em[0]), -float64(s.Web.em[1])
	default:
		if os2, _ := s.Web.Source.Table("OS/2"); len(os2) >= 72 {
			ascent, descent = signed(os2, 68), -signed(os2, 70)
		}
	}
	if ascent <= 0 || ascent+descent <= 0 {
		m := f.Face(s).Metrics()
		ascent, descent = float64(m.Ascent), float64(m.Descent)
	}
	if ascent+descent <= 0 {
		return 0
	}
	return s.Size * descent / (ascent + descent)
}

func signed(table []byte, at int) float64 {
	return float64(int16(binary.BigEndian.Uint16(table[at:])))
}
