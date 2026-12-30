package typography

import (
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Static fonts can map entire Unicode ranges to one glyph. Resolve each
// alternate on demand instead of expanding the font's character map.
type verticalFace struct {
	font.Face
	web   *WebFont
	buf   sfnt.Buffer
	scale fixed.Int26_6
}

func (f *verticalFace) alternate(r rune) sfnt.GlyphIndex {
	g, err := f.web.Static.GlyphIndex(&f.buf, r)
	if err != nil || g == 0 {
		return 0
	}
	alt := f.web.vertical.form(int(g), f.web.Static.NumGlyphs())
	if alt == int(g) {
		return 0
	}
	return sfnt.GlyphIndex(alt)
}

func (f *verticalFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	if g := f.alternate(r); g != 0 {
		a, err := f.web.Static.GlyphAdvance(&f.buf, g, f.scale, font.HintingNone)
		if err == nil {
			return a, true
		}
	}
	return f.Face.GlyphAdvance(r)
}

func (f *verticalFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	if g := f.alternate(r); g != 0 {
		b, a, err := f.web.Static.GlyphBounds(&f.buf, g, f.scale, font.HintingNone)
		if err == nil {
			return b, a, true
		}
	}
	return f.Face.GlyphBounds(r)
}

func (f *verticalFace) load(r rune) (sfnt.Segments, bool) {
	g := f.alternate(r)
	if g == 0 {
		return nil, false
	}
	segments, err := f.web.Static.LoadGlyph(&f.buf, g, f.scale, nil)
	return segments, err == nil
}
