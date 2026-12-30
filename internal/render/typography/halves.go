package typography

import (
	"image"
	"math"
	"math/bits"
	"sync"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// halves is how a font makes its full-width punctuation half as wide, with the
// halt feature, and gives its full-width letters widths of their own, with
// palt. Both move letters and change their advances by themselves, whatever is
// next to them.
type halves struct {
	sync.Mutex
	shifts map[string]map[rune]shift
	gpos   ot.Table // of a static font
}

// shift moves a letter and changes its advance, in design units.
type shift struct{ x, advance int }

func (w *WebFont) shifts(feature string) map[rune]shift {
	if w.halves == nil {
		return nil
	}
	w.halves.Lock()
	defer w.halves.Unlock()
	shifts, ok := w.halves.shifts[feature]
	if !ok {
		if w.Source == nil {
			shifts = w.staticShifts(feature)
		} else {
			shifts = w.sourceShifts(feature)
		}
		if w.halves.shifts == nil {
			w.halves.shifts = map[string]map[rune]shift{}
		}
		w.halves.shifts[feature] = shifts
	}
	return shifts
}

func (w *WebFont) sourceShifts(feature string) map[rune]shift {
	data, _ := w.Source.Table("GPOS")
	subtables := ot.Table(data).Lookups(feature, 1, 9)
	if len(subtables) == 0 {
		return nil
	}
	glyphs, err := w.Source.CharacterMap()
	if err != nil {
		return nil
	}
	shifts := map[rune]shift{}
	for r, glyph := range glyphs {
		for _, t := range subtables {
			if s, ok := singleShift(t, int(glyph)); ok {
				shifts[r] = s
				break
			}
		}
	}
	return shifts
}

// staticShifts are the shifts of a static font for the characters that text can
// be spaced around.
func (w *WebFont) staticShifts(feature string) map[rune]shift {
	subtables := w.halves.gpos.Lookups(feature, 1, 9)
	shifts := map[rune]shift{}
	var buf sfnt.Buffer
	for _, block := range [][2]rune{{0x2010, 0x2030}, {0x3000, 0x30ff}, {0xff00, 0xffef}} {
		for r := block[0]; r <= block[1] && len(subtables) > 0; r++ {
			glyph, err := w.Static.GlyphIndex(&buf, r)
			if err != nil || glyph == 0 {
				continue
			}
			for _, t := range subtables {
				if s, ok := singleShift(t, int(glyph)); ok {
					shifts[r] = s
					break
				}
			}
		}
	}
	return shifts
}

// singleShift reads the adjustment of one glyph from a GPOS single adjustment table.
func singleShift(t ot.Table, glyph int) (shift, bool) {
	at := t.At(t.U16(2)).Index(glyph, true)
	if at < 0 {
		return shift{}, false
	}
	format, p := t.U16(4), 6
	if t.U16(0) == 2 {
		if at >= t.U16(6) {
			return shift{}, false
		}
		p = 8 + at*2*bits.OnesCount(uint(format&0xff))
	}
	// Each bit of the format is for a value that follows, in this order.
	var values [4]int
	for i := range values {
		if format&(1<<i) != 0 {
			values[i] = int(int16(t.U16(p)))
			p += 2
		}
	}
	return shift{values[0], values[2]}, true
}

// halved is a face with the halt and palt features applied, if the style turns
// them on. Kerning that the page asks for turns palt on too, as the pairs of a
// font are for the widths it gives.
func (w *WebFont) halved(face font.Face, s Style) font.Face {
	on := map[string]bool{"palt": s.Kerning == "normal"}
	for _, layer := range []string{w.Features, s.Features} {
		if set, _ := FeatureSettings(layer); set != nil {
			for _, feature := range []string{"halt", "palt"} {
				if v, ok := set[feature]; ok {
					on[feature] = v > 0
				}
			}
		}
	}
	for _, feature := range []string{"palt", "halt"} {
		if !on[feature] {
			continue
		}
		if shifts := w.shifts(feature); len(shifts) > 0 {
			return halfFace{face, shifts, s.Size * 64 / w.unitsPerEm()}
		}
	}
	return face
}

func (w *WebFont) unitsPerEm() float64 {
	if w.Static != nil {
		return float64(w.Static.UnitsPerEm())
	}
	return float64(w.Source.UnitsPerEm())
}

type halfFace struct {
	font.Face
	shifts map[rune]shift
	scale  float64
}

func (f halfFace) units(v int) fixed.Int26_6 { return fixed.Int26_6(math.Round(float64(v) * f.scale)) }

func (f halfFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	a, ok := f.Face.GlyphAdvance(r)
	return a + f.units(f.shifts[r].advance), ok
}

func (f halfFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	b, a, ok := f.Face.GlyphBounds(r)
	return b.Add(fixed.Point26_6{X: f.units(f.shifts[r].x)}), a + f.units(f.shifts[r].advance), ok
}

func (f halfFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	dot.X += f.units(f.shifts[r].x)
	rect, mask, p, a, ok := f.Face.Glyph(dot, r)
	return rect, mask, p, a + f.units(f.shifts[r].advance), ok
}

// Half is the style that draws full-width punctuation half as wide.
func (s Style) Half() Style {
	if s.Features != "" {
		s.Features += ","
	}
	s.Features += `"halt" 1`
	return s
}
