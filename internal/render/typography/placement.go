package typography

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"
	"sync"
	"unicode"

	"github.com/coalaura/fonts"

	"github.com/elsebrowser/else/internal/render/typography/bidi"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Static system faces expose the original design-unit advances.
func (s Style) precise() bool {
	return s.Web != nil && s.Web.System && s.Web.Static != nil && s.Caps == "" && s.Raised == "" && s.Adjust == (SizeAdjust{})
}

// measured reports whether the exact widths of the letters of a downloaded font,
// or of a variable one of the system, apply.
// Letters drawn at another size keep the widths of their face.
func (s Style) measured() bool {
	return s.Web != nil && s.Web.Static == nil && s.Web.Source != nil && s.Web.variants != nil && s.Caps == "" && s.Raised == "" && s.Adjust == (SizeAdjust{})
}

// placed reports whether letters are placed from exact widths or spacing, as
// rounding the spacing of each letter moves the end of a long line.
func (s Style) placed() bool {
	whole := func(v float64) bool { return v*64 == math.Trunc(v*64) }
	return s.precise() || s.measured() || !whole(s.LetterSpacing) || !whole(s.WordSpacing) || !whole(s.tracking())
}

// emboldened reports whether the letters are thickened for want of a bold font.
func (s Style) emboldened() bool {
	return s.Bold && !s.PlainWeight && s.Web != nil && !s.Web.System && !s.Web.Heavy && s.WebWeight > 0 && s.WebWeight < 600
}

// PlacementWidth measures a run as DrawString draws it. The width given is that
// of a face with no exact advances or spacing.
func (f Faces) PlacementWidth(s Style, text string, width fixed.Int26_6) fixed.Int26_6 {
	if !s.placed() || text == "" {
		return width
	}
	text, _ = Ligated(s, text)
	return fixed.Int26_6(math.Round(place(s, f.Face(s), text, nil)))
}

// DrawString uses the same advances as PlacementWidth, including kerning,
// tracking and fallback glyphs. Snap only the mask origin to a quarter pixel.
// Text that runs right to left is given in the order that it is read in, and
// its first letter goes at the right.
func DrawString(d *font.Drawer, s Style, text string, rtl bool) {
	if turned, ok := Turned(text); rtl && ok {
		text, rtl = turned, false
	}
	text, _ = Ligated(s, text)
	switch {
	case rtl:
		drawBackwards(d, s, text)
	case s.placed():
		d.Dot.X += fixed.Int26_6(math.Round(place(s, d.Face, text, d)))
	default:
		d.DrawString(text)
	}
}

// Turned returns text in the order it is seen in when it runs right to left
// only because the page says so, as Latin letters do under bidi-override.
// Its letters are then spaced as they are left to right, which is how
// browsers shape it. Brackets are turned round and marks stay after their
// letters. It reports false for text of a script that is written right to left,
// and for a mark on a space.
func Turned(text string) (string, bool) {
	if rest, ok := strings.CutPrefix(text, " "); ok && Marked(rest) {
		return text, false
	}
	for _, r := range text {
		if bidi.RightToLeft(r) {
			return text, false
		}
	}
	runes := []rune(text)
	out := make([]rune, 0, len(runes))
	for end := len(runes); end > 0; {
		start := end - 1
		for start > 0 && unicode.In(runes[start], unicode.Mn, unicode.Me) {
			start--
		}
		out = append(out, bidi.Mirror(runes[start]))
		out = append(out, runes[start+1:end]...)
		end = start
	}
	return string(out), true
}

// drawBackwards draws right-to-left text, with brackets turned round. A mark has
// no width, so it goes where the letter before it does.
func drawBackwards(d *font.Drawer, s Style, text string) {
	advance := func(r rune) float64 {
		a, _ := d.Face.GlyphAdvance(r)
		return float64(a)
	}
	kern := func(a, b rune) float64 { return float64(d.Face.Kern(a, b)) }
	anchored := func(a, b rune) (x, y float64, ok bool) { return 0, 0, false }
	word := 0.0
	x := float64(font.MeasureString(d.Face, text))
	if s.placed() {
		pen := newPlacer(s)
		defer pen.close()
		anchored, word = pen.anchored, pen.word
		x = place(s, d.Face, text, nil)
		kern = func(a, b rune) float64 { return pen.kern(a, b, d.Face.Kern(a, b)) }
		advance = func(r rune) float64 {
			if a, ok := pen.advance(d.Face, r); ok {
				return a
			}
			a, _ := d.Face.GlyphAdvance(r)
			return pen.step(r, a)
		}
	}
	end := d.Dot.X + fixed.Int26_6(math.Round(x))
	prev := rune(-1)
	var base rune
	var origin float64
	for _, c := range text {
		if prev >= 0 {
			x -= kern(prev, c)
		}
		prev = c
		x -= advance(c)
		at, up := x, 0.0
		if !combining(c) {
			base, origin = c, x
			if c == ' ' {
				origin += word // which goes after the space
			}
		} else if right, over, ok := anchored(base, c); ok {
			at, up = origin+right, over
		}
		dot := d.Dot
		dot.X = fixed.Int26_6(math.Floor((float64(dot.X)+at+8)/16)) * 16
		dot.Y -= fixed.Int26_6(math.Round(up))
		if rect, mask, at, _, _ := d.Face.Glyph(dot, bidi.Mirror(c)); !rect.Empty() {
			draw.DrawMask(d.Dst, rect, d.Src, image.Point{}, mask, at, draw.Over)
		}
	}
	d.Dot.X = end
}

// Glyph lookups need scratch space only while placing this run.
var placementBuffers = sync.Pool{New: func() any { return new(sfnt.Buffer) }}

// placer finds the exact advances of the letters of a static face or a
// downloaded font, and the exact spacing of any other.
type placer struct {
	style         Style
	font          *sfnt.Font // nil without exact advances
	buf           *sfnt.Buffer
	units         fixed.Int26_6
	scale         float64
	spacing, word float64
	tracking      float64 // what the face rounds off the font's own spacing
	widths        *widths // of a downloaded font, or nil
	em            float64 // a font unit of those widths, in 1/64 px
}

func newPlacer(s Style) placer {
	p := placer{style: s, buf: placementBuffers.Get().(*sfnt.Buffer), spacing: s.LetterSpacing * 64, word: s.WordSpacing * 64}
	track := s.tracking() * 64
	p.tracking = track - math.Round(track)
	if s.precise() {
		p.font, p.units = s.Web.Static, fixed.Int26_6(s.Web.Static.UnitsPerEm())
		// Resolve fractional CSS sizes to hundredths before scaling design
		// units. Rounding each letter to 1/64 px accumulates across a word.
		p.scale = math.Floor(s.Size*100) * 64 / (100 * float64(p.units))
	} else if s.measured() {
		size := s.Size
		if s.Web.Scale > 0 {
			size = Sizes.Clamp(size * s.Web.Scale)
		}
		p.widths = s.Web.widths(s)
		p.em = size * 64 / float64(s.Web.Source.UnitsPerEm())
	}
	return p
}

func (p *placer) close() { placementBuffers.Put(p.buf) }

func (p *placer) extra(c rune) float64 {
	if zeroAdvance(c) {
		return 0
	}
	if c == ' ' || c == '\u00a0' {
		return p.spacing + p.word
	}
	return p.spacing
}

// lost is what the faces round off the spacing of a letter.
func (p *placer) lost(c rune) float64 {
	if zeroAdvance(c) {
		return 0
	}
	v := p.spacing - math.Round(p.spacing) + p.tracking
	if c == ' ' || c == '\u00a0' {
		v += p.word - math.Round(p.word)
	}
	return v
}

// step returns the exact width of a letter that the face gives a rounded one,
// with its spacing. A width that isn't just rounded, such as that of a letter
// from another font, is kept.
func (p *placer) step(c rune, rounded fixed.Int26_6) float64 {
	v := float64(rounded)
	if p.widths != nil {
		added := p.extra(c) - p.lost(c) // as the face rounds it
		if a, ok := p.widths.face.GlyphAdvance(c); ok {
			if exact := float64(a) / 64 * p.em; math.Abs(v-added-exact) <= 1 {
				v = exact + added
			}
		}
	}
	return v + p.lost(c)
}

// kern does the same for the space that the face adds between two letters.
func (p *placer) kern(a, b rune, rounded fixed.Int26_6) float64 {
	if p.spacing != 0 && attached(a, b) {
		return p.pair(a, b, rounded+fixed.Int26_6(math.Round(p.spacing))) - p.spacing
	}
	return p.pair(a, b, rounded)
}

func (p *placer) pair(a, b rune, rounded fixed.Int26_6) float64 {
	if p.widths != nil && rounded != 0 && p.widths.pairs.pairData != nil {
		if exact := p.widths.pairs.adjustment(a, b) * p.em; math.Abs(float64(rounded)-exact) <= 1 {
			return exact
		}
	}
	return float64(rounded)
}

// widths are the exact widths of a downloaded font's letters, in font units.
type widths struct {
	units font.Face // only read GlyphAdvance, before rounding or pair adjustments
	face  font.Face // one pixel to a font unit
	pairs pairFace

	marks   *markData
	scalars []float64 // how much each part of the marks' variations applies
}

// widths returns those of a font at the weight and other axes of a style, or
// nil if it has none.
func (w *WebFont) widths(s Style) *widths {
	var coords map[fonts.Tag]float64
	if len(w.Axes) > 0 {
		coords = w.coordinates(s)
	}
	return w.featured(s).cachedWidths(w.variants, s, coords)
}

// The original font owns the cache, even when features remap its glyphs.
func (w *WebFont) cachedWidths(v *variants, s Style, coords map[fonts.Tag]float64) *widths {
	key := s.Features
	kerned := w.pairs != nil && s.Kerning != "none"
	if !kerned {
		key += " plain"
	} else if s.Kerning == "" {
		key += " auto"
	}
	if len(coords) > 0 {
		key += fmt.Sprint(coords)
	}
	v.Lock()
	defer v.Unlock()
	if out, ok := v.widths[key]; ok {
		return out
	}
	var out *widths
	if face, err := w.instance(float64(w.Source.UnitsPerEm()), coords); err == nil {
		out = &widths{face: face, units: face, marks: w.marks}
		if w.marks != nil && len(coords) > 0 {
			normalized, _ := w.Source.NormalizeCoordinates(coords)
			out.scalars = w.marks.store.Scalars(normalized)
		}
		if w.wholeWidths {
			out.face = wholeFace{face, face, 1}
		}
		if kerned {
			normalized, _ := w.Source.NormalizeCoordinates(coords)
			out.pairs = pairFace{Face: out.face, pairData: w.pairs, scale: 64, scalars: w.pairs.store.Scalars(normalized), auto: s.Kerning == ""}
			out.face = out.pairs
		}
	}
	if v.widths == nil || len(v.widths) >= 16 {
		v.widths = map[string]*widths{}
	}
	v.widths[key] = out
	return out
}

// advance returns the exact width of a letter that the face has, or that it
// takes from the font that the system has for its script.
func (p *placer) advance(face font.Face, c rune) (float64, bool) {
	if p.font == nil {
		return 0, false
	}
	from, units, scale := p.font, p.units, p.scale
	idx, err := from.GlyphIndex(p.buf, c)
	other := err == nil && idx == 0
	if other {
		if w := scriptFont(p.style, c); w != nil {
			from, units = w.Static, fixed.Int26_6(w.Static.UnitsPerEm())
			scale *= float64(p.units) / float64(units)
			idx, err = from.GlyphIndex(p.buf, c)
		}
	}
	if err != nil || idx == 0 {
		return 0, false
	}
	a, err := from.GlyphAdvance(p.buf, idx, units, font.HintingNone)
	exact := float64(a) * scale
	if other {
		// A width that isn't just rounded, such as that of punctuation made
		// half as wide, is kept.
		rounded, _ := face.GlyphAdvance(c)
		if math.Abs(float64(rounded)-(p.extra(c)-p.lost(c))-exact) > 1 {
			return 0, false
		}
	}
	return exact + p.extra(c), err == nil
}

func place(s Style, face font.Face, text string, d *font.Drawer) float64 {
	p := newPlacer(s)
	defer p.close()
	x := 0.0
	prev := rune(-1)
	var base rune
	var origin float64
	for _, c := range text {
		if prev >= 0 {
			x += p.kern(prev, c, face.Kern(prev, c))
		}
		prev = c
		var fallback fixed.Int26_6
		if d != nil {
			// A directional override changes cluster order, not the origin
			// of a combining mark on a right-to-left letter.
			at, up := x, 0.0
			if combining(c) {
				if right, over, ok := p.anchored(base, c); ok {
					at, up = origin+right, over
				} else if base >= 0x590 && bidi.RightToLeft(base) {
					at = origin
				}
			} else {
				base, origin = c, x
			}
			dot := d.Dot
			dot.Y -= fixed.Int26_6(math.Round(up))
			if p.font != nil {
				dot.X = fixed.Int26_6(math.Floor((float64(dot.X)+at+8)/16)) * 16
			} else {
				dot.X += fixed.Int26_6(math.Round(at))
			}
			rect, mask, mp, a, _ := face.Glyph(dot, c)
			if !rect.Empty() {
				draw.DrawMask(d.Dst, rect, d.Src, image.Point{}, mask, mp, draw.Over)
			}
			fallback = a
		}
		if advance, ok := p.advance(face, c); ok {
			x += advance
			continue
		}
		if d == nil {
			fallback, _ = face.GlyphAdvance(c)
		}
		x += p.step(c, fallback)
	}
	return x
}
