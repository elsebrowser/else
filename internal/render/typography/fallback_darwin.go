package typography

import (
	"image"
	"os"
	"sync"
	"syscall"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Share the immutable system font. Each layout and paint face has its own
// rasterizer, created only when the primary face lacks a character.
var cjkFont = fallbackSource("/System/Library/Fonts/Supplemental/Arial Unicode.ttf")

// symbolFonts are where arrows, shapes and other symbols come from, in the
// order that macOS offers them to Chrome. Hiragino is named as it is on disk,
// with its accents apart, for the sandbox of the renderer to know it.
var symbolFonts = [...]func() *opentype.Font{
	fallbackSource("/System/Library/Fonts/LucidaGrande.ttc"),
	fallbackSource("/System/Library/Fonts/\u30d2\u30e9\u30ad\u3099\u30ce\u89d2\u30b3\u3099\u30b7\u30c3\u30af W3.ttc"),
	fallbackSource("/System/Library/Fonts/ZapfDingbats.ttf"),
	fallbackSource("/System/Library/Fonts/Apple Symbols.ttf"),
}

func fallbackSource(path string) func() *opentype.Font {
	return sync.OnceValue(func() *opentype.Font {
		data := mapped(path)
		if len(data) == 0 {
			return nil
		}
		c, err := opentype.ParseCollection(data)
		if err != nil {
			return nil
		}
		f, _ := c.Font(0)
		return f
	})
}

// SystemFile gives the contents of a system font, or nil. They can't be changed.
func SystemFile(path string) []byte { return mapped(path) }

// mapped gives the contents of a system font without holding it on the heap,
// as Arial Unicode takes 22 MB of what a page's scripts may use.
func mapped(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(info.Size()), syscall.PROT_READ, syscall.MAP_PRIVATE)
	if err != nil {
		return nil
	}
	return data
}

type fallbackFace struct {
	font.Face
	pixels    float64
	alternate font.Face
	symbols   [len(symbolFonts)]font.Face
}

func withFallback(face font.Face, pixels float64) font.Face {
	return &fallbackFace{Face: face, pixels: pixels}
}

func (f *fallbackFace) forRune(r rune) font.Face {
	if face := f.other(r); face != nil {
		return face
	}
	return f.Face
}

func (f *fallbackFace) other(r rune) font.Face {
	if r < 0x300 {
		return nil
	}
	if _, ok := f.Face.GlyphAdvance(r); ok {
		return nil
	}
	if r >= 0x2190 && r <= 0x2bff && unicode.IsSymbol(r) {
		for i, source := range symbolFonts {
			if face := f.lookup(&f.symbols[i], source, r); face != nil {
				return face
			}
		}
	}
	return f.lookup(&f.alternate, cjkFont, r)
}

func (f *fallbackFace) lookup(dst *font.Face, source func() *opentype.Font, r rune) font.Face {
	if *dst == nil {
		if src := source(); src != nil {
			*dst, _ = opentype.NewFace(src, &opentype.FaceOptions{Size: f.pixels, DPI: 72, Hinting: font.HintingNone})
		}
	}
	if *dst != nil {
		if _, ok := (*dst).GlyphAdvance(r); ok {
			return *dst
		}
	}
	return nil
}
func (f *fallbackFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return f.forRune(r).GlyphAdvance(r)
}
func (f *fallbackFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.forRune(r).GlyphBounds(r)
}
func (f *fallbackFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.forRune(r).Glyph(dot, r)
}
