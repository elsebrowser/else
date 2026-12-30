// Package typography provides matching font faces for layout and painting.
package typography

import (
	"image"
	"math"
	"strings"
	"sync"
	"unicode"

	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/render/typography/linebreak"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/gomediumitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/gomonobolditalic"
	"golang.org/x/image/font/gofont/gomonoitalic"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/elsebrowser/else/internal/css/value"
)

type Style struct {
	Kerning                          string  // empty (auto) and normal enable font pairs, none disables them
	Smoothing                        string  // -webkit-font-smoothing, inherited
	Ink                              uint8   // from 0 to 3, paint only, part of the glyph mask cache key
	OpticalSize                      float64 // CSS pixels before paint and layout scaling
	FallbackTracking                 float64 // em, computed before zoom
	Medium                           bool
	WebWeight                        int
	Settings                         string
	Features                         string  // OpenType features, as a font-feature-settings value
	Caps                             string  // the font-variant-caps value, empty for normal
	Raised                           string  // sub or super, from font-variant-position
	PlainCaps, PlainWeight           bool    // no synthetic small capitals, or bold
	PlainPosition                    bool    // nor smaller letters above or below the line
	Slant                            bool    // draw an upright font at the angle of Slope
	Slope                            float64 // the degrees of an italic or oblique style
	Stretch                          float64 // the percentage of font-stretch, or 0 for normal
	Adjust                           SizeAdjust
	resized                          resizing
	Palette, ThenPalette             string // of a colour font and of Then: light, dark, or a number and then changes such as 3:ff0000ff
	Web                              *WebFont
	Then                             *WebFont // another downloaded font, for the characters that Web lacks
	First                            *WebFont // an earlier one for only some characters, which it draws instead of Web
	Next                             *WebFont // a font of the system, for those that neither has
	Size, LetterSpacing, WordSpacing float64  // CSS pixels
	Bold, Italic, Mono               bool
	Language                         string // as TextLanguage gives it
}

// Parsed bundled fonts are immutable. Only the size-specific faces carry
// scratch buffers, so each layout or painter still owns its own faces.
func bundled(data []byte) func() *opentype.Font {
	return sync.OnceValue(func() *opentype.Font {
		f, err := opentype.Parse(data)
		if err != nil {
			panic(err)
		}
		return f
	})
}

var (
	gomonobolditalicFont = bundled(gomonobolditalic.TTF)
	gomonoboldFont       = bundled(gomonobold.TTF)
	gomonoitalicFont     = bundled(gomonoitalic.TTF)
	gomonoFont           = bundled(gomono.TTF)
	gobolditalicFont     = bundled(gobolditalic.TTF)
	goboldFont           = bundled(gobold.TTF)
	gomediumitalicFont   = bundled(gomediumitalic.TTF)
	gomediumFont         = bundled(gomedium.TTF)
	goitalicFont         = bundled(goitalic.TTF)
	goregularFont        = bundled(goregular.TTF)
)

func (s Style) bundledFont() *opentype.Font {
	switch {
	case s.Mono && s.Bold && s.Italic:
		return gomonobolditalicFont()
	case s.Mono && s.Bold:
		return gomonoboldFont()
	case s.Mono && s.Italic:
		return gomonoitalicFont()
	case s.Mono:
		return gomonoFont()
	case s.Bold && s.Italic:
		return gobolditalicFont()
	case s.Bold:
		return goboldFont()
	case s.Medium && s.Italic:
		return gomediumitalicFont()
	case s.Medium:
		return gomediumFont()
	case s.Italic:
		return goitalicFont()
	default:
		return goregularFont()
	}
}

// Faces belong to a single layout or paint pass. A font.Face is not thread-safe.
type Faces map[Style]font.Face

// Sizes are those of text as it is drawn, in device pixels. A glyph's buffer
// grows with the square of its size, and a page's font, its size-adjust and
// font-size-adjust all scale the size that the style allows. No renderer
// takes a size of zero.
var Sizes = value.Range{Low: 1.0 / 64, High: 2048}

func (f Faces) Face(s Style) font.Face {
	s.Size = Sizes.Clamp(s.Size)
	if s.LetterSpacing != 0 || s.WordSpacing != 0 {
		advance := fixed.Int26_6(math.Round(s.LetterSpacing * 64))
		word := fixed.Int26_6(math.Round(s.WordSpacing * 64))
		s.LetterSpacing, s.WordSpacing = 0, 0
		return spacedFace{f.Face(s), advance, word}
	}
	if face := f[s]; face != nil {
		return face
	}

	if s.Adjust != (SizeAdjust{}) {
		f[s] = sharedFace{f.Face(f.adjusted(s))}
		return f[s]
	}
	if s.Raised != "" {
		f[s] = f.raised(s)
		return f[s]
	}
	if s.Caps != "" {
		f[s] = f.capitals(s)
		return f[s]
	}
	if s.Web != nil {
		face, err := s.Web.face(s)
		if err == nil {
			if s.Kerning == "none" {
				face = unpairedFace{face}
			}
			if !s.Web.System || s.First != nil {
				face = &webFallback{Face: face, style: s}
			}
			f[s] = blankFace{face, s.Size}
			return f[s]
		}
	}
	// A bundled face remains available if the web face is unusable.
	face, err := staticFace(s.bundledFont(), s.Size)
	if err != nil {
		panic(err)
	}
	if s.Kerning == "none" {
		face = unpairedFace{face}
	}
	if s.FallbackTracking != 0 && !s.Mono {
		face = trackedFace{face, fixed.Int26_6(math.Round(s.FallbackTracking * s.Size * 64))}
	}
	f[s] = blankFace{face, s.Size}
	return f[s]
}

// Suppress pair adjustments before adding fallback tracking or CSS spacing.
type unpairedFace struct{ font.Face }

func (unpairedFace) Kern(a, b rune) fixed.Int26_6 { return 0 }

type trackedFace struct {
	font.Face
	spacing fixed.Int26_6
}

func (f trackedFace) Kern(a, b rune) fixed.Int26_6 {
	return f.Face.Kern(a, b) + f.spacing
}

// Apply tracking to both measurement and painting without changing kerning.
type spacedFace struct {
	font.Face
	spacing, word fixed.Int26_6
}

func (f spacedFace) extra(r rune) fixed.Int26_6 {
	if zeroAdvance(r) {
		return 0
	}
	if r == ' ' || r == '\u00a0' {
		return f.spacing + f.word
	}
	return f.spacing
}

// attached reports whether a character is a mark on the one before it, with no
// space between them.
func attached(a, b rune) bool { return b >= 0x300 && (unicode.IsMark(b) || linebreak.Conjunct(a, b)) }

// Kern takes back the space before a mark, which then goes after the mark.
func (f spacedFace) Kern(a, b rune) fixed.Int26_6 {
	k := f.Face.Kern(a, b)
	if attached(a, b) {
		k -= f.spacing
	}
	return k
}

func (f spacedFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	a, ok := f.Face.GlyphAdvance(r)
	return a + f.extra(r), ok
}

func (f spacedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	rect, mask, p, a, ok := f.Face.Glyph(dot, r)
	return rect, mask, p, a + f.extra(r), ok
}

func (f Faces) Close() {
	for _, face := range f {
		face.Close()
	}
	clear(f)
}

// Measure returns the exact string to paint and its fractional advance.
func (f Faces) Measure(s Style, text string) (string, fixed.Int26_6) {
	return MeasureFace(s, f.Face(s), text, new(float64))
}

// MeasureFace is Measure for a face already found, which saves looking it up
// for each word of a run. Where the exact widths of letters or the spacing
// between them are known, only their sum is rounded, and rest takes what that left out on to the next word,
// so that a long line doesn't drift.
func MeasureFace(s Style, face font.Face, text string, rest *float64) (string, fixed.Int26_6) {
	return MeasureCached(nil, s, face, text, rest)
}

// Advances stores unrounded widths for one exact style and font selection.
// Rounding still belongs to the current run, including on a hit.
type Advances = memo.Cache[string, float64]

func MeasureCached(cache *Advances, s Style, face font.Face, text string, rest *float64) (string, fixed.Int26_6) {
	text = s.composed(text)
	placed := s.placed()
	var advance float64
	var known bool
	if cache != nil {
		advance, known = (*cache)[text]
	}
	if !known {
		drawn, _ := Ligated(s, text)
		if placed {
			advance = place(s, face, drawn, nil)
		} else {
			advance = float64(font.MeasureString(face, drawn))
		}
		if cache != nil && len(text) <= 128 {
			cache.Put(text, advance, 256)
		}
	}
	if placed {
		exact := advance + *rest
		width := math.Round(exact)
		*rest = exact - width
		return text, fixed.Int26_6(width)
	}
	return text, fixed.Int26_6(advance)
}

// Advance returns the exact width of one character by itself, in pixels,
// without the spacing that the page or the font puts between letters.
func (f Faces) Advance(s Style, r rune) float64 {
	s.LetterSpacing, s.WordSpacing, s.Kerning = 0, 0, "none"
	const many = 64 // so that rounding their sum loses nothing
	_, width := f.Measure(s, strings.Repeat(string(r), many))
	return float64(width)/(64*many) - s.tracking()
}

// XHeight returns the height of a lower-case x in pixels, or half an em for a
// face that has none. The letter is measured, as Chrome does on macOS whatever
// height the font records.
func (f Faces) XHeight(s Style) float64 {
	em, height := s.Size, 0.5
	s.LetterSpacing, s.WordSpacing, s.Caps, s.Raised = 0, 0, "", ""
	s.Next, s.Then, s.First = nil, nil, nil // the letter of this font, even if it is not for text
	// Bounds are rounded up to a 64th of a pixel. The least of these is exact
	// for a font with 1000 units to the em, and for one with 2048.
	for i, size := range []float64{1000, 1024} {
		s.Size = size
		b, _, ok := f.Face(s).GlyphBounds('x')
		if !ok || b.Min.Y >= 0 {
			break
		}
		h := float64(-b.Min.Y) / 64 / size
		if i > 0 {
			h = min(h, height)
		}
		height = h
	}
	return height * em
}

// CapHeight returns the height of a capital letter, or seven tenths of an em
// for a face that doesn't record it.
func (f Faces) CapHeight(s Style) fixed.Int26_6 {
	if h := f.Face(s).Metrics().CapHeight; h > 0 {
		return h
	}
	return fixed.Int26_6(math.Round(s.Size * 64 * 0.7))
}

// Line returns the distances above and below the baseline of a line with no
// line-height. Half of the gap goes above, less any odd pixel.
func (f Faces) Line(s Style) (int, int) {
	up, down := f.Extent(s)
	m := f.Face(s).Metrics()
	gap := max(0, m.Height-m.Ascent-m.Descent).Round()
	return up + gap/2, down + gap - gap/2
}

// LineOf is Line for a line with some text in it. A line with no line-height
// makes room for every font that its letters are in, not only for the first.
func (f Faces) LineOf(s Style, text string) (up, down int) {
	up, down = f.Line(s)
	face := f.Face(s)
	for _, r := range text {
		if r < 0x80 && s.First == nil {
			continue
		}
		if other := otherFace(face, r); other != nil {
			m := other.Metrics()
			rise, drop := m.Ascent.Round(), m.Descent.Round()
			gap := max(0, m.Height-m.Ascent-m.Descent).Round()
			up, down = max(up, rise+gap/2), max(down, drop+gap-gap/2)
		}
	}
	return up, down
}

// otherFace is the face of the other font that a face takes a letter from, or
// nil when the letter is in its own font or in none.
func otherFace(face font.Face, r rune) font.Face {
	switch f := face.(type) {
	case spacedFace:
		return otherFace(f.Face, r)
	case unpairedFace:
		return otherFace(f.Face, r)
	case blankFace:
		return otherFace(f.Face, r)
	case joinFace:
		return otherFace(f.Face, r)
	case sharedFace:
		return otherFace(f.Face, r)
	case *slantedFace:
		return otherFace(f.Face, r)
	case interface{ other(rune) font.Face }:
		if other := f.other(r); other != nil {
			return other
		}
		switch f := face.(type) {
		case *scriptFace:
			return otherFace(f.Face, r)
		case *webFallback:
			return otherFace(f.Face, r)
		}
	}
	return nil
}

// Extent is what a font takes up above and below the baseline, without the gap
// it asks for between lines. Chrome rounds each of the three by itself.
func (f Faces) Extent(s Style) (int, int) {
	if s.Size == 0 {
		return 0, 0
	}
	m := f.Face(s).Metrics()
	up, down := m.Ascent.Round(), m.Descent.Round()
	if s.Web != nil && s.Web.Tall {
		up += int(math.Round(float64(up+down) * 0.15))
	}
	return up, max(down, 1-up)
}

// NewFace loads a font at the requested pixel size. The caller closes the face.
func NewFace(data []byte, pixels float64) (font.Face, error) {
	f, err := opentype.Parse(data)
	if err != nil {
		return nil, err
	}
	return staticFaceWithPairs(f, pixels, NewStaticFont(f, data, 0).apple)
}

// opentype.Face.Kern uses the font's units per em as its scale. Use the
// requested pixel size instead, matching GlyphAdvance at every paint scale.
type scaledFace struct {
	apple applePairs
	font.Face
	source *opentype.Font
	scale  fixed.Int26_6
	up     fixed.Int26_6
	down   fixed.Int26_6
	gap    fixed.Int26_6
	buf    sfnt.Buffer
}

// cut returns a measure of a font in 64ths of a pixel, cut and not rounded.
// Lines round it to a whole pixel, and one that was already rounded up to a
// half would add a pixel to them. The sum may be out by a little.
func cut(pixels float64) fixed.Int26_6 { return fixed.Int26_6(math.Floor(pixels*64 + 1e-6)) }

// Metrics gives the ascent and descent cut, and the gap between lines exactly.
func (f *scaledFace) Metrics() font.Metrics {
	m := f.Face.Metrics()
	m.Ascent, m.Descent = f.up, f.down
	m.Height = m.Ascent + m.Descent + f.gap
	return m
}

func (f *scaledFace) Kern(a, b rune) fixed.Int26_6 {
	x, _ := f.source.GlyphIndex(&f.buf, a)
	y, _ := f.source.GlyphIndex(&f.buf, b)
	if len(f.apple) > 0 {
		units := f.apple.adjustment(int(x), int(y))
		return fixed.Int26_6(math.Round(float64(units) * float64(f.scale) / float64(f.source.UnitsPerEm())))
	}
	k, err := f.source.Kern(&f.buf, x, y, f.scale, font.HintingNone)
	if err != nil {
		return 0
	}
	return k
}

func staticFace(f *opentype.Font, pixels float64) (font.Face, error) {
	face, err := staticFaceWithPairs(f, pixels, nil)
	if err != nil {
		return nil, err
	}
	return joinFace{face}, nil
}
func staticFaceWithPairs(f *opentype.Font, pixels float64, pairs applePairs) (font.Face, error) {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size: pixels, DPI: 72, Hinting: font.HintingNone,
	})
	if err != nil {
		return nil, err
	}
	out := &scaledFace{apple: pairs, Face: withFallback(face, pixels), source: f, scale: fixed.Int26_6(math.Round(pixels * 64))}
	em := f.UnitsPerEm()
	if m, err := f.Metrics(&out.buf, fixed.I(int(em)), font.HintingNone); err == nil {
		out.gap = fixed.Int26_6(math.Round(float64(m.Height-m.Ascent-m.Descent) * pixels / float64(em)))
		out.up = cut(float64(m.Ascent) / 64 * pixels / float64(em))
		out.down = cut(float64(m.Descent) / 64 * pixels / float64(em))
	}
	return out, nil
}

// A subset web font may have no glyph for ordinary text or punctuation.
// Use the same fallback metrics for measuring, hit testing and painting.
type webFallback struct {
	font.Face
	style     Style
	before    font.Face // in the font of First
	then      font.Face // in another downloaded font
	next      font.Face // in the next family
	alternate font.Face
}

func (f *webFallback) Close() error {
	for _, face := range []font.Face{f.before, f.then, f.next} {
		if face != nil {
			face.Close()
		}
	}
	if f.alternate != nil {
		f.alternate.Close()
	}
	return f.Face.Close()
}

// fallback is the face that has a character instead of the first one, and
// whether it is one that the page asks for.
func (f *webFallback) fallback(r rune) (font.Face, bool) {
	if then := f.style.Then; then != nil && f.then == nil {
		f.then = f.with(then)
	}
	if next := f.style.Next; next != nil && f.next == nil {
		f.next = f.with(next)
	}
	if f.alternate == nil {
		f.alternate, _ = staticFace(f.style.bundledFont(), f.style.Size)
	}
	for i, face := range []font.Face{f.then, f.next, f.alternate} {
		if face == nil || i == 0 && !f.style.Then.covers(r) {
			continue
		}
		if _, ok := face.GlyphAdvance(r); ok {
			return face, i < 2
		}
	}
	return nil, false
}

func (f *webFallback) with(w *WebFont) font.Face {
	style := f.style
	if w == style.Then {
		style.Palette = style.ThenPalette
	}
	if w == style.First {
		style.Palette = ""
	}
	style.Web, style.Next, style.Then, style.First = w, nil, nil, nil
	if was := style.resized; was.ratio > 0 {
		// Each font has a size of its own to match font-size-adjust.
		style.Size, style.Adjust = style.Size/was.ratio, was.SizeAdjust
		style = Faces{}.adjusted(style)
	}
	face, _ := w.face(style)
	return face
}

// instead is the face that draws a character which the first one lacks, or
// that its rule leaves to other fonts. It is nil if the first one does.
func (f *webFallback) instead(r rune) (alt font.Face, asked bool) {
	if w := f.style.First; w != nil && w.covered.Contains(r) {
		if f.before == nil {
			f.before = f.with(w)
		}
		if f.before != nil {
			if _, ok := f.before.GlyphAdvance(r); ok {
				return f.before, true
			}
		}
	}
	if f.style.Web != nil && f.style.Web.System {
		return nil, false // it has its own way to find the others
	}
	_, ok := f.Face.GlyphAdvance(f.breakGlyph(r))
	if ok && f.style.Web.covers(r) {
		return nil, false
	}
	alt, asked = f.fallback(r)
	if ok && !asked {
		return nil, false
	}
	return alt, asked
}

func (f *webFallback) other(r rune) font.Face {
	alt, asked := f.instead(r)
	if alt == nil {
		return nil
	}
	if other := otherFace(alt, r); other != nil {
		return other
	}
	if asked {
		return alt
	}
	return nil // in the bundled font, whose size says nothing of Chrome's
}

// Map missing nonbreaking variants only for drawing and measurement.
func (f *webFallback) breakGlyph(r rune) rune {
	// Use the font's ordinary hyphen when it has no separate glyph for
	// a nonbreaking one. Breaking has already used the original character.
	if r == '\u2011' {
		if _, ok := f.Face.GlyphAdvance(r); !ok {
			if _, ok := f.Face.GlyphAdvance('\u2010'); ok {
				return '\u2010'
			}
			return '-'
		}
	}
	if r == '\u00a0' {
		if _, ok := f.Face.GlyphAdvance(r); !ok {
			return ' '
		}
	}
	return r
}

func (f *webFallback) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	if alt, _ := f.instead(r); alt != nil {
		return alt.GlyphAdvance(r)
	}
	return f.Face.GlyphAdvance(f.breakGlyph(r))
}

func (f *webFallback) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	if alt, _ := f.instead(r); alt != nil {
		return alt.GlyphBounds(r)
	}
	return f.Face.GlyphBounds(f.breakGlyph(r))
}

func (f *webFallback) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	if alt, _ := f.instead(r); alt != nil {
		return alt.Glyph(dot, r)
	}
	return f.Face.Glyph(dot, f.breakGlyph(r))
}
