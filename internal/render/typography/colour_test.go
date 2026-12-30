package typography

import (
	"encoding/binary"
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func shorts(v ...int) (out []byte) {
	for _, n := range v {
		out = binary.BigEndian.AppendUint16(out, uint16(n))
	}
	return out
}

// colourTest is a font whose A is an O in the first palette colour under an I
// in the text's, with a red and a dark blue palette.
func colourTest(t testing.TB) *WebFont {
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	glyph := func(r rune) int {
		g, _ := f.GlyphIndex(nil, r)
		return int(g)
	}
	colr := append(shorts(0, 1, 0, 14, 0, 20, 2, glyph('A'), 0, 2), shorts(glyph('O'), 0, glyph('I'), textInk)...)
	cpal := append(shorts(1, 1, 2, 2, 0, 28, 0, 1, 0, 0, 0, 0), shorts(0, 1, 0, 2)...)
	binary.BigEndian.PutUint32(cpal[8:], 32)
	binary.BigEndian.PutUint32(cpal[16:], 24)
	cpal = append(cpal, 0, 0, 255, 255, 128, 0, 0, 255)
	w := NewStaticFont(f, nil, 0)
	if w.colours = newColourTables(colr, cpal); w.colours == nil {
		t.Fatal("no colour tables")
	}
	return w
}

func TestColourPalettes(t *testing.T) {
	w := colourTest(t)
	for name, want := range map[string]color.NRGBA{
		"": {R: 255, A: 255}, "light": {R: 255, A: 255}, "dark": {B: 128, A: 255}, "1": {B: 128, A: 255}, "9": {R: 255, A: 255},
		"in srgb;0.5;1;0;1": {R: 128, B: 64, A: 255},
		"1 0:00ff0080":      {G: 255, A: 128}, "0 5:00ff00ff": {R: 255, A: 255},
	} {
		if got := w.colours.palette(name); len(got) != 1 || got[0] != want {
			t.Errorf("palette %q is %v, want %v", name, got, want)
		}
	}
}

func TestColourGlyph(t *testing.T) {
	face := Faces{}.Face(Style{Size: 64, Web: colourTest(t)})
	rect, mask, _, advance, ok := face.Glyph(fixed.P(0, 80), 'A')
	g, coloured := mask.(*ColourGlyph)
	if !ok || !coloured || advance == 0 {
		t.Fatalf("A is a %T", mask)
	}
	paint := func(text color.RGBA) (red, green int, top uint8) {
		dst := image.NewRGBA(image.Rect(0, 0, 100, 100))
		g.Draw(dst, rect.Min, text)
		for i := 0; i < len(dst.Pix); i += 4 {
			if dst.Pix[i] > dst.Pix[i+1] {
				red++
			} else if dst.Pix[i+1] > dst.Pix[i] {
				green++
			}
			top = max(top, dst.Pix[i+3])
		}
		return red, green, top
	}
	if red, green, top := paint(color.RGBA{G: 128, A: 255}); red == 0 || green == 0 || top != 255 {
		t.Errorf("%d red and %d green pixels, at most %d opaque", red, green, top)
	}
	if red, _, top := paint(color.RGBA{G: 64, A: 128}); red == 0 || top != 128 {
		t.Errorf("half clear text has %d red pixels, at most %d opaque", red, top)
	}
	if _, mask, _, _, _ := face.Glyph(fixed.P(0, 80), 'B'); mask == nil {
		t.Error("no B")
	} else if _, coloured := mask.(*ColourGlyph); coloured {
		t.Error("B has colours")
	}
}

func FuzzColourTables(f *testing.F) {
	w := colourTest(f)
	f.Add(shorts(0, 1, 0, 14, 0, 20, 1, 36, 0, 1, 50, 0), shorts(0, 1, 1, 1, 0, 14, 0, 0, 255), "dark 0:ff0000ff")
	f.Add(shorts(0, 1, 0, 14, 0, 20, 1, 36, 65535, 65535, 50, 0), shorts(1, 65535, 1, 1, 65535, 65535, 0), "-1 -1:0")
	f.Fuzz(func(t *testing.T, colr, cpal []byte, palette string) {
		font := *w
		if font.colours = newColourTables(colr, cpal); font.colours == nil {
			return
		}
		face := Faces{}.Face(Style{Size: 16, Web: &font, Palette: palette})
		for _, r := range "AIO" {
			rect, mask, _, _, _ := face.Glyph(fixed.P(0, 20), r)
			if g, ok := mask.(*ColourGlyph); ok {
				g.Draw(image.NewRGBA(image.Rect(0, 0, 32, 32)), rect.Min, color.RGBA{A: 255})
			}
		}
	})
}

var _ font.Face = (*colourFace)(nil)
