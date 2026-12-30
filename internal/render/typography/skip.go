package typography

import (
	"image"
	"math"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// Crossings finds where letters cross the lines under or over them. It keeps
// what it has found for each letter, as the same ones come up in every link.
type Crossings struct {
	faces Faces
	pens  penFace
	found map[band]map[rune][2]float32
}

// band is a level strip in some text, in pixels below the baseline.
type band struct {
	style       Style
	top, bottom float32
}

func NewCrossings(f Faces) *Crossings {
	return &Crossings{faces: f, found: map[band]map[rune][2]float32{}}
}

// Append adds the left and right of the ink of each letter that is in a strip
// below the baseline, in pixels from the line origin. Chinese, Japanese
// and Korean letters count only if all do.
func (c *Crossings) Append(spans [][2]float64, s Style, text string, rtl bool, start, top, bottom float64, all bool) [][2]float64 {
	key := band{s, float32(top), float32(bottom)}
	key.style.LetterSpacing, key.style.WordSpacing = 0, 0
	letters := c.found[key]
	if letters == nil {
		letters = map[rune][2]float32{}
		c.found[key] = letters
	}
	crosses := false
	drawn, _ := Ligated(s, text)
	for _, r := range drawn {
		if _, ok := letters[r]; !ok {
			letters[r] = c.ink(key, r)
		}
		crosses = crosses || letters[r][0] < letters[r][1]
	}
	if !crosses {
		return spans
	}
	pens := &c.pens
	pens.Face, pens.at = c.faces.Face(s), pens.at[:0]
	// Use the same subpixel phase as painted glyphs. Rounding advances
	// from zero would move the gap when an inline splits a word.
	origin := fixed.Int26_6(math.Round(start * 64))
	DrawString(&font.Drawer{Face: pens, Dot: fixed.Point26_6{X: origin}}, s, text, rtl)
	for _, p := range pens.at {
		if span := letters[p.r]; span[0] < span[1] && (all || !unicode.In(p.r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo)) {
			x := float64(p.x) / 64
			spans = append(spans, [2]float64{x + float64(span[0]), x + float64(span[1])})
		}
	}
	return spans
}

// ink measures one letter at a larger size, as its edges are then sharper.
func (c *Crossings) ink(b band, r rune) (span [2]float32) {
	const zoom = 8
	bounds, _, ok := c.faces.Face(b.style).GlyphBounds(r)
	if ok && (float32(bounds.Max.Y)/64 < b.top-1 || float32(bounds.Min.Y)/64 > b.bottom+1) {
		return span
	}
	large := b.style
	large.Size *= zoom
	rect, mask, at, _, ok := c.faces.Face(large).Glyph(fixed.Point26_6{}, r)
	if !ok || rect.Empty() {
		return span
	}
	strip := rect.Intersect(image.Rect(rect.Min.X, int(math.Round(float64(b.top)*zoom)), rect.Max.X, int(math.Round(float64(b.bottom)*zoom))))
	left, right := strip.Max.X, strip.Min.X
	for y := strip.Min.Y; y < strip.Max.Y; y++ {
		for x := strip.Min.X; x < strip.Max.X; x++ {
			if _, _, _, a := mask.At(at.X+x-rect.Min.X, at.Y+y-rect.Min.Y).RGBA(); a >= 1<<15 {
				left, right = min(left, x), max(right, x+1)
			}
		}
	}
	if left >= right {
		return span
	}
	return [2]float32{float32(left) / zoom, float32(right) / zoom}
}

// penFace notes where each letter would be drawn, and draws none.
type penFace struct {
	font.Face
	at []pen
}

type pen struct {
	r rune
	x fixed.Int26_6
}

func (f *penFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	f.at = append(f.at, pen{r, dot.X})
	advance, ok := f.Face.GlyphAdvance(r)
	return image.Rectangle{}, image.Transparent, image.Point{}, advance, ok
}
