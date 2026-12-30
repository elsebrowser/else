package typography

import (
	"encoding/binary"
	"image"
	"math"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

func TestSystemFaces(t *testing.T) {
	for _, family := range []string{"system-ui", "ui-monospace", "ui-rounded"} {
		for _, italic := range []bool{false, true} {
			if family == "ui-rounded" && italic {
				continue
			}
			f := SystemFont(family, italic)
			if f == nil || !f.System || f != SystemFont(family, italic) {
				t.Fatalf("missing or uncached %s italic=%t", family, italic)
			}
			for _, w := range []int{400, 500, 700} {
				face, err := f.face(Style{Size: 20, WebWeight: w})
				if err != nil {
					t.Fatal(err)
				}
				_, _, _, _, ok := face.Glyph(fixed.P(0, 0), 'G')
				face.Close()
				if !ok {
					t.Fatalf("missing glyph in %s %d", family, w)
				}
			}
		}
	}
	if SystemFont("-apple-system", false) != SystemFont("system-ui", false) || SystemFont("../../SFNS", false) != nil {
		t.Fatal("unexpected system alias")
	}
}

// Fonts Apple offers to download are not the system's own, even when alike.
func TestDownloadedFonts(t *testing.T) {
	for _, name := range []string{"sf mono", "sfmono-regular", "sf pro", "sf pro text", "sf pro display", "sf pro rounded"} {
		if SystemFont(name, false) != nil {
			t.Errorf("%s is taken for a system font", name)
		}
	}
}

func TestAppleHead(t *testing.T) {
	data := make([]byte, 84)
	be := binary.BigEndian
	be.PutUint32(data, 0x10000)
	be.PutUint16(data[4:], 1)
	copy(data[12:], "head")
	be.PutUint32(data[20:], 28)
	be.PutUint32(data[24:], 54)
	be.PutUint32(data[28:], 123)
	for i := range data {
		if fixAppleHead(data[:i]) {
			t.Fatal(i)
		}
	}
	if !fixAppleHead(data) || sfntSum(data) != 0xB1B0AFBA || be.Uint32(data[16:]) != 123 {
		t.Fatal("incorrect head checksums")
	}
	be.PutUint32(data[20:], 0xfffffffc)
	if fixAppleHead(data) {
		t.Fatal("invalid table offset")
	}
}

func TestSystemSpacing(t *testing.T) {
	w := SystemFont("system-ui", false)
	if w == nil || w.pairs == nil || w.track.at(17) >= 0 {
		t.Fatal("missing system font spacing")
	}
	s := Style{Web: w, Size: 17, OpticalSize: 17, WebWeight: 400}
	faces := Faces{}
	defer faces.Close()
	if faces.Face(s).Kern('A', 'V') >= 0 {
		t.Fatal("missing AV kerning")
	}
	// Match full-word measurements to painting at both backing scales.
	for _, scale := range []int{1, 2} {
		s.Size = 17 * float64(scale)
		s.LetterSpacing = .25 * float64(scale)
		face := faces.Face(s)
		_, want := faces.Measure(s, "AVATAR")
		d := &font.Drawer{Dst: image.NewRGBA(image.Rect(0, 0, 200, 50)), Src: image.Black, Face: face, Dot: fixed.P(0, 40)}
		DrawString(d, s, "AVATAR", false)
		if d.Dot.X != want {
			t.Errorf("paint %v measure %v", d.Dot.X, want)
		}
	}
	// The font's own spacing isn't rounded for each letter, which would move
	// the end of a long line.
	s.Size, s.LetterSpacing = 17, 0
	_, one := faces.Measure(s, "n")
	_, many := faces.Measure(s, strings.Repeat("n", 64))
	advance, _ := faces.Face(s).GlyphAdvance('n')
	track := s.tracking() * 64
	if want := fixed.Int26_6(math.Round(64 * (float64(advance) + track - math.Round(track)))); many != want {
		t.Errorf("64 letters are %v wide, want %v (one is %v)", many, want, one)
	}
}

func TestCJKFallback(t *testing.T) {
	if cjkFont() == nil {
		t.Skip("Arial Unicode unavailable")
	}
	face := Faces{}.Face(Style{Size: 16})
	for _, r := range "日本語ホームページ简体中文首页" {
		advance, ok := face.GlyphAdvance(r)
		bounds, w, valid := face.GlyphBounds(r)
		rect, mask, _, drawn, painted := face.Glyph(fixed.P(0, 20), r)
		if !ok || !valid || !painted || advance <= 0 || w != advance || drawn != advance || bounds.Empty() || rect.Empty() || mask == nil {
			t.Errorf("missing or inconsistent glyph %U", r)
		}
	}
}

func TestSymbolFallback(t *testing.T) {
	if symbolFonts[0]() == nil {
		t.Skip("system symbol fonts unavailable")
	}
	face := Faces{}.Face(Style{Size: 20})
	for _, r := range "↗⌘⇧⌥⌫☎✓" {
		advance, ok := face.GlyphAdvance(r)
		_, w, valid := face.GlyphBounds(r)
		rect, _, _, drawn, painted := face.Glyph(fixed.P(0, 22), r)
		if !ok || !valid || !painted || advance <= 0 || w != advance || drawn != advance || rect.Empty() {
			t.Errorf("missing or inconsistent symbol %U", r)
		}
	}
}

// San Francisco is thickened like other system fonts, and more so in light
// colours, unless the page asks for no smoothing.
func TestSystemGlyphWeight(t *testing.T) {
	w := SystemFont("system-ui", false)
	if w == nil {
		t.Skip("no system font")
	}
	faces := Faces{}
	defer faces.Close()
	ink := func(s Style) (sum int) {
		s.Web, s.Size, s.OpticalSize, s.WebWeight = w, 16, 16, 400
		r, m, p, _, ok := faces.Face(s).Glyph(fixed.P(8, 40), 'n')
		if !ok {
			t.Fatal("missing glyph")
		}
		for y := range r.Dy() {
			for x := range r.Dx() {
				_, _, _, a := m.At(p.X+x, p.Y+y).RGBA()
				sum += int(a >> 8)
			}
		}
		return sum
	}
	plain, dark, light := ink(Style{Smoothing: "antialiased"}), ink(Style{}), ink(Style{Ink: 3})
	if !(plain < dark && dark < light) {
		t.Errorf("plain %d, dark %d, light %d", plain, dark, light)
	}
}
