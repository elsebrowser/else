package typography

import (
	"image"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// spaces holds the widths in ems of the spaces that many fonts leave out.
var spaces = map[rune]float64{
	'\u1680': 1. / 2, '\u2000': 1. / 2, '\u2001': 1, '\u2002': 1. / 2, '\u2003': 1, '\u2004': 1. / 3,
	'\u2005': 1. / 4, '\u2006': 1. / 6, '\u2007': 1. / 2, '\u2008': 1. / 4, '\u2009': 1. / 5, '\u200a': 1. / 10,
	'\u202f': 1. / 5, '\u205f': 4. / 18, '\u3000': 1,
}

// blankFace leaves room for the spaces that its font has no glyph for, instead
// of drawing the box that stands for a missing character.
type blankFace struct {
	font.Face
	size float64
}

// Formatting controls affect joining and breaking without taking
// a glyph advance or introducing another letter-spacing opportunity.
func zeroAdvance(r rune) bool {
	return r == '\u200c' || r == '\u200d' || r >= 0x2061 && r <= 0x2064 || r >= 0x206a && r <= 0x206f
}

// missing returns the width of a space that the font doesn't have, or of a
// character that is never seen.
func (f blankFace) missing(r rune) (fixed.Int26_6, bool) {
	if zeroAdvance(r) {
		return 0, true // some fonts have a picture of these
	}
	em, ok := spaces[r]
	if !ok {
		return 0, false
	}
	if _, has := f.Face.GlyphAdvance(r); has {
		return 0, false
	}
	return fixed.Int26_6(math.Round(em * f.size * 64)), true
}

func (f blankFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	if a, ok := f.missing(r); ok {
		return a, true
	}
	return f.Face.GlyphAdvance(r)
}

func (f blankFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	if a, ok := f.missing(r); ok {
		return fixed.Rectangle26_6{}, a, true
	}
	return f.Face.GlyphBounds(r)
}

func (f blankFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	if a, ok := f.missing(r); ok {
		return image.Rectangle{}, image.Transparent, image.Point{}, a, true
	}
	rect, mask, at, advance, ok := f.Face.Glyph(dot, r)
	// Querying bounds can expand the whole variable glyph again.
	if !ok || rect.Dx() < 3 || rect.Dy() < 3 || !filled(rect, mask, at) {
		return rect, mask, at, advance, ok
	}
	if area, block := f.block(dot, r, rect); block {
		solid := image.NewAlpha(image.Rectangle{Max: area.Size()})
		for i := range solid.Pix {
			solid.Pix[i] = 255
		}
		return area, solid, image.Point{}, advance, true
	}
	return rect, mask, at, advance, ok
}

// block returns the whole pixels nearest to a character that is as wide as the
// space it takes and not a thin line, as block elements are. Drawn at a
// fraction of a pixel, they would show seams where they meet.
func (f blankFace) block(dot fixed.Point26_6, r rune, rect image.Rectangle) (image.Rectangle, bool) {
	b, advance, ok := f.Face.GlyphBounds(r)
	if !ok || b.Min.X > 1 || b.Max.X < advance-1 || float64(b.Max.Y-b.Min.Y) < f.size*8 {
		return rect, false
	}
	return image.Rect((dot.X + b.Min.X).Round(), (dot.Y + b.Min.Y).Round(), (dot.X + b.Max.X).Round(), (dot.Y + b.Max.Y).Round()), true
}

// filled reports whether a mask covers all of its area inside the edges.
func filled(rect image.Rectangle, mask image.Image, at image.Point) bool {
	alpha, ok := mask.(*image.Alpha)
	if !ok {
		return false
	}
	for y := 1; y < rect.Dy()-1; y++ {
		for x := 1; x < rect.Dx()-1; x++ {
			if alpha.AlphaAt(at.X+x, at.Y+y).A != 255 {
				return false
			}
		}
	}
	return true
}
