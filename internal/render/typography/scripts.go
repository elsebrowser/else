package typography

import (
	"image"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// FontLanguage is what the choice of a font needs to know of a language: which
// of those that use Chinese characters it is, or empty for any other.
func FontLanguage(tag string) string {
	tag = strings.ToLower(tag)
	switch lang, _, _ := strings.Cut(tag, "-"); lang {
	case "ja", "ko", "zh":
		return lang
	}
	return ""
}

// TextLanguage is FontLanguage, and those that fonts have other ligatures for.
func TextLanguage(tag string) string {
	lang, _, _ := strings.Cut(strings.ToLower(tag), "-")
	if languageSystems[lang] != "" {
		return lang
	}
	return FontLanguage(tag)
}

// languageSystems are the tags that fonts know some languages by. Turkish and
// its like must not join the dot of an i to the letter before it.
var languageSystems = map[string]string{"tr": "TRK ", "az": "AZE ", "crh": "CRT ", "kk": "KAZ ", "tt": "TAT ", "ro": "ROM ", "nl": "NLD ", "pl": "PLK ", "ca": "CAT "}

// scriptFace takes the letters that a system font lacks from the next family
// that the page lists, or else from the font that the system has for their script.
type scriptFace struct {
	font.Face
	source *sfnt.Font // nil for a face that says itself what it lacks
	buf    sfnt.Buffer
	style  Style
	next   font.Face // in the next family
	others map[*WebFont]font.Face
}

func (f *scriptFace) forRune(r rune) font.Face {
	if face := f.other(r); face != nil {
		return face
	}
	return f.Face
}

func (f *scriptFace) other(r rune) font.Face {
	if r < 0x80 {
		return nil
	}
	if f.source == nil {
		if _, ok := f.Face.GlyphAdvance(r); ok {
			return nil
		}
	} else if i, err := f.source.GlyphIndex(&f.buf, r); err == nil && i != 0 {
		return nil
	}
	// A downloaded font leaves the next family to webFallback.
	if w := f.style.Next; w != nil && f.style.Web.System {
		if f.next == nil {
			s := f.style
			s.Web, s.Next, s.Then = w, nil, nil
			f.next, _ = w.face(s)
		}
		if f.next != nil {
			if _, ok := f.next.GlyphAdvance(r); ok {
				return f.next
			}
		}
	}
	return f.style.scriptFace(&f.others, r)
}

// scriptFace returns the face for the script of a letter, or nil when there is
// none that has it. The faces are kept in others.
func (s Style) scriptFace(others *map[*WebFont]font.Face, r rune) font.Face {
	w := scriptFont(s, r)
	if w == nil || w == s.Web {
		return nil
	}
	var buf sfnt.Buffer
	if i, err := w.Static.GlyphIndex(&buf, r); err != nil || i == 0 {
		return nil
	}
	face, ok := (*others)[w]
	if !ok {
		s.Web, s.Next, s.Then, s.Slant = w, nil, nil, s.Slope != 0
		face, _ = w.face(s)
		if *others == nil {
			*others = map[*WebFont]font.Face{}
		}
		(*others)[w] = face
	}
	return face
}

func (f *scriptFace) Close() error {
	if f.next != nil {
		f.next.Close()
	}
	for _, face := range f.others {
		face.Close()
	}
	return f.Face.Close()
}

func (f *scriptFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return f.forRune(r).GlyphAdvance(r)
}

func (f *scriptFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.forRune(r).GlyphBounds(r)
}

func (f *scriptFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.forRune(r).Glyph(dot, r)
}
