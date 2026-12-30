package raster

import (
	"image"
	"image/color"

	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// Keep coverage, never colour or background pixels. Limit both pixel storage
// and metadata across all faces owned by this painter.
const (
	maxGlyphBytes   = 2 << 20
	maxGlyphEntries = 4096
	maxGlyphFaces   = 64
)

type glyphCache struct {
	faces          map[typography.Style]*glyphFace
	bytes, entries int
}

type glyphFace struct {
	font.Face
	cache *glyphCache
	masks map[glyphKey]glyph
}

type glyphKey struct {
	ch   rune
	x, y uint8
}

type glyph struct {
	bounds  image.Rectangle
	mask    *image.Alpha
	advance fixed.Int26_6
}

func (p *Painter) textFace(s typography.Style) font.Face {
	if p.oneShot {
		return p.faces.Face(s)
	}
	cache := &p.glyphs
	if f := cache.faces[s]; f != nil {
		return f
	}
	face := p.faces.Face(s)
	if len(cache.faces) >= maxGlyphFaces {
		return face
	}
	if cache.faces == nil {
		cache.faces = make(map[typography.Style]*glyphFace)
	}
	f := &glyphFace{face, cache, make(map[glyphKey]glyph)}
	cache.faces[s] = f
	return f
}

// Integer translations preserve coverage. Retain both 26.6 fractions so
// fractional zoom, kerning and letter spacing keep the original pixels.
func (f *glyphFace) Glyph(dot fixed.Point26_6, ch rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	origin := image.Pt(dot.X.Floor(), dot.Y.Floor())
	key := glyphKey{ch, uint8(dot.X & 63), uint8(dot.Y & 63)}
	if g, ok := f.masks[key]; ok {
		return g.bounds.Add(origin), g.mask, image.Point{}, g.advance, true
	}
	rect, mask, mp, advance, ok := f.Face.Glyph(dot, ch)
	if !ok || f.cache.entries >= maxGlyphEntries {
		return rect, mask, mp, advance, ok
	}
	// Spaces still have an advance and can require variable font work.
	if rect.Empty() {
		f.masks[key] = glyph{rect.Sub(origin), &image.Alpha{}, advance}
		f.cache.entries++
		return rect, mask, mp, advance, ok
	}
	alpha, valid := mask.(*image.Alpha)
	if !valid || mp != (image.Point{}) || alpha.Rect != (image.Rectangle{Max: rect.Size()}) || alpha.Stride != rect.Dx() || rect.Dx() > (maxGlyphBytes-f.cache.bytes)/rect.Dy() {
		return rect, mask, mp, advance, ok
	}
	// Font implementations reuse their mask on the next Glyph call.
	saved := image.NewAlpha(alpha.Rect)
	copy(saved.Pix, alpha.Pix)
	f.masks[key] = glyph{rect.Sub(origin), saved, advance}
	f.cache.bytes += len(saved.Pix)
	f.cache.entries++
	return rect, mask, mp, advance, ok
}

// colouredFace draws letters that have colours of their own straight onto the
// page, and leaves the rest to be drawn in the text's colour.
type colouredFace struct {
	font.Face
	dst  *image.RGBA
	text color.RGBA
}

func (f colouredFace) Glyph(dot fixed.Point26_6, ch rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	rect, mask, mp, advance, ok := f.Face.Glyph(dot, ch)
	if g, coloured := mask.(*typography.ColourGlyph); coloured && ok {
		g.Draw(f.dst, rect.Min.Sub(mp), f.text)
		return image.Rectangle{}, mask, mp, advance, ok
	}
	return rect, mask, mp, advance, ok
}
