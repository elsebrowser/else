package typography

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Limits on what one letter of a colour font may ask for. A letter over them
// is drawn in the text's colour.
const (
	maxColourLayers = 256
	maxColourPixels = 1 << 26 // of all its layers
)

const textInk = 0xffff // the palette entry that stands for the text's colour

// colourTables are the COLR and CPAL tables of a font whose letters are made
// of plain layers, each with a colour from a palette. COLR version 1 adds
// gradients, which are not drawn.
type colourTables struct {
	bases, layers    ot.Table
	palettes, colour ot.Table
	types            ot.Table // whether each palette suits light or dark pages
	entries, count   int
}

func newColourTables(colr, cpal ot.Table) *colourTables {
	bases, layers := colr.Offset32(4), colr.Offset32(8)
	bases = bases[:min(len(bases), 6*colr.U16(2))]
	layers = layers[:min(len(layers), 4*colr.U16(12))]
	t := &colourTables{bases: bases, layers: layers, entries: cpal.U16(2), count: cpal.U16(4), colour: cpal.Offset32(8)}
	if len(bases) < 6 || len(layers) < 4 || t.entries == 0 || t.count == 0 || len(cpal) < 12+2*t.count {
		return nil
	}
	t.palettes = cpal[12 : 12+2*t.count]
	if cpal.U16(0) == 1 {
		t.types = cpal.Offset32(12 + 2*t.count)
	}
	return t
}

// layersOf gives the layers of a glyph from the bottom up, as pairs of a glyph
// and a palette entry. It is empty for a glyph with no colours of its own.
func (t *colourTables) layersOf(glyph int) ot.Table {
	low, high := 0, len(t.bases)/6
	for low < high {
		if mid := (low + high) / 2; t.bases.U16(6*mid) < glyph {
			low = mid + 1
		} else {
			high = mid
		}
	}
	at := 6 * low
	if at+6 > len(t.bases) || t.bases.U16(at) != glyph {
		return nil
	}
	from, n := 4*t.bases.U16(at+2), t.bases.U16(at+4)
	if n > maxColourLayers || from+4*n > len(t.layers) {
		return nil
	}
	return t.layers[from : from+4*n]
}

// palette reads the colours that a style asks for. See Style.Palette.
func (t *colourTables) palette(name string) []color.NRGBA {
	out, _ := t.readPalette(name)
	return out
}

// readPalette reads one palette, and returns the text after it. A mix is its
// method, the weight of the second palette, its opacity, and then both palettes,
// each of which can be a mix itself.
func (t *colourTables) readPalette(text string) ([]color.NRGBA, string) {
	if !strings.HasPrefix(text, "in ") {
		name, rest, _ := strings.Cut(text, ";")
		return t.singlePalette(name), rest
	}
	method, rest, _ := strings.Cut(text, ";")
	share, rest, _ := strings.Cut(rest, ";")
	opacity, rest, _ := strings.Cut(rest, ";")
	x, rest := t.readPalette(rest)
	y, rest := t.readPalette(rest)
	space, hue, ok := colour.InterpolationMethod(method)
	weight, err := strconv.ParseFloat(share, 64)
	alpha, bad := strconv.ParseFloat(opacity, 64)
	if !ok || err != nil || bad != nil || !(weight >= 0 && weight <= 1 && alpha >= 0 && alpha <= 1) {
		return t.singlePalette(""), rest
	}
	for i := range x {
		mixed := colour.Blend(colour.Opaque(x[i]).To(space), colour.Opaque(y[i]).To(space), weight, hue)
		mixed.Alpha *= alpha
		x[i] = mixed.NRGBA()
	}
	return x, rest
}

func (t *colourTables) singlePalette(name string) []color.NRGBA {
	base, changes, _ := strings.Cut(name, " ")
	number, err := strconv.Atoi(base)
	if err != nil {
		number = 0
	}
	if bit := map[string]int{"light": 1, "dark": 2}[base]; bit != 0 {
		for i := range t.count {
			if t.types.U16(4*i+2)&bit != 0 {
				number = i
				break
			}
		}
	}
	if number < 0 || number >= t.count {
		number = 0
	}
	first := t.palettes.U16(2 * number)
	out := make([]color.NRGBA, t.entries)
	for i := range out {
		if at := 4 * (first + i); at+4 <= len(t.colour) {
			c := t.colour[at:]
			out[i] = color.NRGBA{B: c[0], G: c[1], R: c[2], A: c[3]}
		}
	}
	for change := range strings.FieldsSeq(changes) {
		entry, hex, _ := strings.Cut(change, ":")
		i, err := strconv.Atoi(entry)
		c, bad := strconv.ParseUint(hex, 16, 32)
		if err == nil && bad == nil && i >= 0 && i < len(out) {
			out[i] = color.NRGBA{R: uint8(c >> 24), G: uint8(c >> 16), B: uint8(c >> 8), A: uint8(c)}
		}
	}
	return out
}

// ColourGlyph is a letter with colours of its own. As a mask it is the
// letter's shape, for shadows. Layers in the text's colour are kept apart, so
// that the letter can be drawn in any.
type ColourGlyph struct {
	*image.Alpha
	own *image.RGBA  // the layers with a colour from the palette
	ink *image.Alpha // how much of the text's colour shows
}

// Draw paints the letter with its top left corner at a point.
func (g *ColourGlyph) Draw(dst draw.Image, at image.Point, text color.RGBA) {
	area := g.Rect.Add(at).Intersect(dst.Bounds())
	if area.Empty() || text.A == 0 {
		return
	}
	// The text's opacity is that of the whole letter, not of each layer.
	solid := color.NRGBAModel.Convert(text).(color.NRGBA)
	whole := image.NewRGBA(area)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			c := g.own.RGBAAt(x-at.X, y-at.Y)
			ink := uint32(g.ink.AlphaAt(x-at.X, y-at.Y).A)
			add := func(v, by uint8) uint8 { return uint8(min(255, uint32(v)+(ink*uint32(by)+127)/255)) }
			whole.SetRGBA(x, y, color.RGBA{add(c.R, solid.R), add(c.G, solid.G), add(c.B, solid.B), add(c.A, 255)})
		}
	}
	draw.DrawMask(dst, area, whole, area.Min, image.NewUniform(color.Alpha{A: text.A}), image.Point{}, draw.Over)
}

// colourFace draws the letters of a font that have layers of colour.
type colourFace struct {
	font.Face
	tables *colourTables
	colour []color.NRGBA
	glyph  func(rune) int
	load   func(rune) (sfnt.Segments, bool) // by glyph
	layer  *thickFace
}

// layerFace has no advance of its own, as a layer isn't a letter.
type layerFace struct{ font.Face }

func (layerFace) GlyphAdvance(rune) (fixed.Int26_6, bool) { return 0, true }

func (w *WebFont) coloured(face font.Face, s Style) font.Face {
	f := &colourFace{Face: face, tables: w.colours, colour: w.colours.palette(s.Palette)}
	if w.Static != nil {
		buf, scale := new(sfnt.Buffer), fixed.Int26_6(math.Round(s.Size*64))
		f.glyph = func(r rune) int {
			g, _ := w.Static.GlyphIndex(buf, r)
			return int(g)
		}
		f.load = func(g rune) (sfnt.Segments, bool) {
			path, err := w.Static.LoadGlyph(buf, sfnt.GlyphIndex(g), scale, nil)
			return path, err == nil
		}
	} else {
		chars, err := w.Source.CharacterMap()
		if err != nil {
			return face
		}
		coords, scale := w.coordinates(s), s.Size/float64(w.Source.UnitsPerEm())
		f.glyph = func(r rune) int { return int(chars[r]) }
		f.load = func(g rune) (sfnt.Segments, bool) {
			o, err := w.Source.Outline(uint16(g), coords)
			if err != nil {
				return nil, false
			}
			return segments(o, scale)
		}
	}
	f.load = cachedOutlines(slanted(f.load, w.slant(s)))
	f.layer = &thickFace{Face: layerFace{face}, load: f.load, plain: true}
	if s.emboldened() {
		f.layer.bold = emboldening(s.Size)
	}
	return f
}

// other keeps the fonts that stand in for this one in reach of otherFace.
func (f *colourFace) other(r rune) font.Face { return otherFace(f.Face, r) }

func (f *colourFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	var layers ot.Table
	if g := f.glyph(r); g != 0 {
		layers = f.tables.layersOf(g)
	}
	advance, ok := f.Face.GlyphAdvance(r)
	if len(layers) == 0 || !ok {
		return f.Face.Glyph(dot, r)
	}
	origin := image.Pt(dot.X.Floor(), dot.Y.Floor())
	dot = dot.Sub(fixed.P(origin.X, origin.Y))
	var area image.Rectangle
	pixels := 0
	for i := 0; i < len(layers); i += 4 {
		path, ok := f.load(rune(layers.U16(i)))
		if !ok {
			return f.Face.Glyph(dot.Add(fixed.P(origin.X, origin.Y)), r)
		}
		b := inked(path, dot).Inset(-1 - int(f.layer.bold))
		area = area.Union(b)
		pixels += b.Dx() * b.Dy()
	}
	side := 2 * int(Sizes.High)
	if pixels > maxColourPixels || area.Dx() > side || area.Dy() > side {
		return f.Face.Glyph(dot.Add(fixed.P(origin.X, origin.Y)), r)
	}
	box := image.Rectangle{Max: area.Size()}
	g := &ColourGlyph{Alpha: image.NewAlpha(box), own: image.NewRGBA(box), ink: image.NewAlpha(box)}
	for i := 0; i < len(layers); i += 4 {
		rect, mask, _, _, _ := f.layer.Glyph(dot, rune(layers.U16(i)))
		shape, ok := mask.(*image.Alpha)
		if !ok || rect.Empty() {
			continue
		}
		entry := layers.U16(i + 2)
		if entry == textInk {
			g.add(rect.Sub(area.Min), shape, color.NRGBA{}, true)
		} else if entry < len(f.colour) && f.colour[entry].A != 0 {
			g.add(rect.Sub(area.Min), shape, f.colour[entry], false)
		}
	}
	for i := range g.Pix {
		g.Pix[i] = uint8(min(255, int(g.own.Pix[4*i+3])+int(g.ink.Pix[i])))
	}
	return area.Add(origin), g, image.Point{}, advance, true
}

// add puts a layer over those so far, which it hides as far as it is opaque.
func (g *ColourGlyph) add(at image.Rectangle, shape *image.Alpha, c color.NRGBA, ink bool) {
	if ink {
		c.A = 255
	}
	b := at.Intersect(g.Rect)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			cover := (uint32(shape.Pix[(y-at.Min.Y)*shape.Stride+x-at.Min.X])*uint32(c.A) + 127) / 255
			if cover == 0 {
				continue
			}
			i := y*g.Stride + x
			mix := func(p *uint8, v uint32) { *p = uint8((uint32(*p)*(255-cover) + v*cover + 127) / 255) }
			own := g.own.Pix[4*i : 4*i+4]
			if ink {
				mix(&g.ink.Pix[i], 255)
				for j := range own {
					mix(&own[j], 0)
				}
				continue
			}
			mix(&g.ink.Pix[i], 0)
			mix(&own[0], uint32(c.R))
			mix(&own[1], uint32(c.G))
			mix(&own[2], uint32(c.B))
			mix(&own[3], 255)
		}
	}
}

// inked is a box around an outline, which may be larger than it needs.
func inked(path sfnt.Segments, dot fixed.Point26_6) (b image.Rectangle) {
	first := true
	for _, s := range path {
		for _, p := range s.Args[:arguments(s.Op)] {
			p = p.Add(dot)
			at := image.Rect(p.X.Floor(), p.Y.Floor(), p.X.Ceil(), p.Y.Ceil())
			if first {
				b, first = at, false
				continue
			}
			b.Min = image.Pt(min(b.Min.X, at.Min.X), min(b.Min.Y, at.Min.Y))
			b.Max = image.Pt(max(b.Max.X, at.Max.X), max(b.Max.Y, at.Max.Y))
		}
	}
	return b
}

func colourTablesOf(src *fonts.Font) *colourTables {
	if !src.HasTable("COLR") || !src.HasTable("CPAL") {
		return nil
	}
	colr, _ := src.Table("COLR")
	cpal, _ := src.Table("CPAL")
	return newColourTables(colr, cpal)
}
