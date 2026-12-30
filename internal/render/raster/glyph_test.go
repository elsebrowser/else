package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Separate glyph generation from alpha compositing using the same string,
// fractional origins and destination. Include an installed face when available.
func BenchmarkGlyph(b *testing.B) {
	const text = "Reading a long document with spacing, kerning and accents. Café AV"
	for _, family := range []string{"bundled", "system-ui"} {
		s := typography.Style{Size: 34}
		if family == "system-ui" {
			s.Web = typography.SystemFont(family, false)
			if s.Web == nil {
				continue
			}
			s.WebWeight, s.OpticalSize = 400, 17
		}
		faces := typography.Faces{}
		defer faces.Close()
		face := faces.Face(s)
		type sample struct {
			dot  fixed.Point26_6
			ch   rune
			rect image.Rectangle
			mask *image.Alpha
		}
		var samples []sample
		dot := fixed.P(3, 42)
		var last rune
		for _, ch := range text {
			if last != 0 {
				dot.X += face.Kern(last, ch)
			}
			rect, m, mp, advance, ok := face.Glyph(dot, ch)
			if !ok {
				b.Fatal(ch)
			}
			mask := image.NewAlpha(rect)
			draw.Draw(mask, rect, m, mp, draw.Src)
			samples = append(samples, sample{dot, ch, rect, mask})
			dot.X += advance
			last = ch
		}
		dst := image.NewRGBA(image.Rect(0, 0, dot.X.Ceil()+10, 56))
		src := image.NewUniform(color.RGBA{35, 45, 55, 255})
		b.Run(family+"/raster", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for _, g := range samples {
					face.Glyph(g.dot, g.ch)
				}
			}
		})
		b.Run(family+"/blend", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for _, g := range samples {
					draw.DrawMask(dst, g.rect, src, image.Point{}, g.mask, g.rect.Min, draw.Over)
				}
			}
		})
	}
}

// Paint a screen of repeated prose without backgrounds or decoration.
func BenchmarkTextPage(b *testing.B) {
	for _, family := range []string{"bundled", "system-ui"} {
		s := typography.Style{Size: 17}
		if family == "system-ui" {
			s.Web = typography.SystemFont(family, false)
			if s.Web == nil {
				continue
			}
			s.WebWeight, s.OpticalSize = 400, 17
		}
		list := &paint.List{Bounds: image.Rect(0, 0, 800, 768)}
		for y := 20; y < 768; y += 24 {
			list.Commands = append(list.Commands, paint.Command{Text: "Reading a long document with spacing, kerning and accents. Café AV", Dot: fixed.P(8, y), Style: new(s), Colour: color.RGBA{35, 45, 55, 255}, Bounds: image.Rect(8, y-19, 790, y+4)})
		}
		b.Run(family, func(b *testing.B) {
			var p Painter
			defer p.Close()
			b.ReportAllocs()
			for b.Loop() {
				if _, err := p.Paint(list, list.Bounds, 2); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestCachedGlyphPixels(t *testing.T) {
	for _, family := range []string{"bundled", "system-ui", "static"} {
		s := typography.Style{Size: 17.25, LetterSpacing: -.25, Italic: true}
		if family == "static" {
			f, err := opentype.Parse(goregular.TTF)
			if err != nil {
				t.Fatal(err)
			}
			s.Web = &typography.WebFont{Static: f, System: true}
		}
		if family == "system-ui" {
			s.Web = typography.SystemFont(family, true)
			if s.Web == nil {
				continue
			}
			s.WebWeight, s.OpticalSize = 500, 17
		}
		list := &paint.List{Bounds: image.Rect(0, 0, 240, 96), Zoom: 1.25}
		clip := image.Rect(9, 0, 230, 90)
		for i := range 4 {
			cmd := paint.Command{Text: "A VÀ g, j", Bounds: list.Bounds, Style: new(s), Colour: color.RGBA{R: uint8(35 * i), G: 30, A: 160}, Dot: fixed.Point26_6{X: -33, Y: fixed.I(19+20*i) + 11}, Clip: &clip}
			if i == 3 {
				cmd.Style.Smoothing = "antialiased"
			}
			if i == 2 {
				cmd.Dot.X++
				cmd.Dot.Y += 7
			}
			list.Commands = append(list.Commands, cmd)
		}
		var p Painter
		for _, scale := range []int{2, 1, 2} {
			for _, r := range []image.Rectangle{list.Bounds, image.Rect(12, 3, 195, 91)} {
				got, err := p.Paint(list, r, scale)
				if err != nil {
					t.Fatal(err)
				}
				want, err := Paint(list, r, scale)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got.Image.Pix, want.Image.Pix) || p.glyphs.entries == 0 {
					t.Fatalf("%s scale %d region %v entries %d", family, scale, r, p.glyphs.entries)
				}
			}
		}
		p.Close()
		if p.glyphs.faces != nil {
			t.Fatal("masks retained on close")
		}
	}
}

func TestGlyphBudget(t *testing.T) {
	p := Painter{faces: typography.Faces{}}
	defer p.Close()
	face := p.textFace(typography.Style{Size: 20})
	for _, usage := range []glyphCache{{entries: maxGlyphEntries}, {bytes: maxGlyphBytes - 1}} {
		p.glyphs.bytes, p.glyphs.entries = usage.bytes, usage.entries
		r, _, _, _, ok := face.Glyph(fixed.P(0, 20), 'A')
		if !ok || r.Empty() || p.glyphs.bytes != usage.bytes || p.glyphs.entries != usage.entries {
			t.Fatal("budget must bypass caching and still draw")
		}
	}
}
