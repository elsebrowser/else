package typography

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

// ligatureFont is the Go font with a feature that draws f and i as one glyph,
// which is as wide as a W so that it stands out.
func ligatureFont(t *testing.T, tag string) *WebFont {
	t.Helper()
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := src.CharacterMap()
	if err != nil {
		t.Fatal(err)
	}
	var b []byte
	put := func(values ...int) {
		for _, v := range values {
			b = binary.BigEndian.AppendUint16(b, uint16(v))
		}
	}
	put(1, 0, 10, 30, 44) // header
	put(1)                // scripts, at 10
	b = append(b, "DFLT"...)
	put(8, 4, 0, 0, 0xffff, 1, 0) // script, at 18, and its language
	b = b[:30]
	put(1) // features, at 30
	b = append(b, tag...)
	put(8, 0, 1, 0) // feature, at 38
	b = b[:44]
	put(1, 4)                                      // lookups, at 44
	put(4, 0, 1, 8)                                // lookup, at 48
	put(1, 8, 1, 14, 1, 1, int(chars['f']))        // ligatures, at 56, with their coverage
	put(1, 4, int(chars['W']), 2, int(chars['i'])) // the set, at 70
	if err := src.SetTable("GSUB", b); err != nil {
		t.Fatal(err)
	}
	return NewWebFont(src, nil)
}

func TestLigatures(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	if !RelaxedWPTFonts {
		for _, tag := range []string{"liga", "clig", "rlig", "dlig", "calt", "kern", "vert", "test"} {
			web := ligatureFont(t, tag)
			s := Style{Size: 32, Web: web, Features: Features{tag: 1}.String()}
			pens := &penFace{Face: faces.Face(s)}
			d := font.Drawer{Face: pens}
			DrawString(&d, s, "fi", false)
			text, width := faces.Measure(s, "fi")
			_, f := faces.Measure(s, "f")
			_, i := faces.Measure(s, "i")
			if text != "fi" || width != f+i || len(pens.at) != 2 || d.Dot.X != width {
				t.Errorf("%s: measured %q at %v and drew %d glyphs over %v", tag, text, width, len(pens.at), d.Dot.X)
			}
		}
		return
	}
	web := ligatureFont(t, "liga")
	style := Style{Size: 32, Web: web, WebWeight: 400}
	width := func(s Style, text string) fixed.Int26_6 {
		_, w := faces.Measure(s, text)
		return w
	}
	if got, want := width(style, "fi"), width(style, "W"); got != want {
		t.Errorf("the ligature is %v wide, want %v", got, want)
	}
	if text, _ := faces.Measure(style, "fig"); text != "fig" {
		t.Errorf("the text became %q", text)
	}
	ranged := style
	ranged.Web, ranged.Next = web.Described(Descriptors{Ranges: "U+20-7e"}), &WebFont{Static: goregularFont(), System: true}
	if got, want := width(ranged, "fi"), width(style, "W"); got != want {
		t.Errorf("with a unicode-range the ligature is %v wide, want %v", got, want)
	}
	off := style
	off.Features = `"clig" 0,"liga" 0`
	if got, want := width(off, "fi"), width(style, "f")+width(style, "i"); got != want {
		t.Errorf("without ligatures it is %v wide, want %v", got, want)
	}
	for _, tc := range []struct {
		style   Style
		text    string
		letters []int
	}{
		{style, "afib", []int{1, 2, 1}},
		{style, "fifi", []int{2, 2}},
		{style, "ffi", []int{1, 2}},
		{style, "f", nil},
		{style, "if", nil},
		{style, "f\u200ci", nil},
		{off, "afib", nil},
		{Style{Size: 32, Web: ligatureFont(t, "calt"), Features: `"calt" 1`}, "afib", nil},
		{Style{Size: 32, Web: ligatureFont(t, "dlig")}, "afib", nil},
		{Style{Size: 32, Web: ligatureFont(t, "dlig"), Features: `"dlig" 1`}, "afib", []int{1, 2, 1}},
	} {
		if _, got := Ligated(tc.style, tc.text); !slices.Equal(got, tc.letters) {
			t.Errorf("%q with %q has letters %v, want %v", tc.text, tc.style.Features, got, tc.letters)
		}
	}
	// It is drawn as wide as it is measured.
	pens := &penFace{Face: faces.Face(style)}
	d := font.Drawer{Face: pens}
	DrawString(&d, style, "afib", false)
	if want := width(style, "afib"); len(pens.at) != 3 || d.Dot.X != want {
		t.Errorf("drew %d glyphs over %v, want 3 over %v", len(pens.at), d.Dot.X, want)
	}
}
