package typography

import (
	"bytes"
	"image"
	"math"
	"strings"
	"testing"

	"github.com/coalaura/fonts"
	"github.com/coalaura/fonts/render"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type positionFace struct {
	font.Face
	dots []fixed.Point26_6
}

func (f *positionFace) Glyph(dot fixed.Point26_6, c rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	f.dots = append(f.dots, dot)
	return f.Face.Glyph(dot, c)
}

func TestFractionalSystemPlacement(t *testing.T) {
	src, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	faces := Faces{}
	defer faces.Close()
	s := Style{Size: 44.0 / 3, Web: &WebFont{Static: src, System: true}}
	id, err := src.GlyphIndex(nil, 'n')
	if err != nil {
		t.Fatal(err)
	}
	units := fixed.Int26_6(src.UnitsPerEm())
	advance, err := src.GlyphAdvance(nil, id, units, font.HintingNone)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("n", 60)
	_, fitted := faces.Measure(s, text)
	width := faces.PlacementWidth(s, text, fitted)
	want := fixed.Int26_6(math.Round(float64(advance) * 14.66 * 64 * 60 / float64(units)))
	if width != want || fitted != want {
		t.Fatalf("placed %v, want %v, fitted %v", width, want, fitted)
	}
	s.LetterSpacing = .25
	s.WordSpacing = 1.5
	for _, text := range []string{text, "AV To a", "X\U0010FFFFY"} {
		_, fitted := faces.Measure(s, text)
		width := faces.PlacementWidth(s, text, fitted)
		origin := fixed.Point26_6{X: 7, Y: fixed.I(22)}
		f := &positionFace{Face: faces.Face(s)}
		d := font.Drawer{Face: f, Dot: origin, Dst: image.NewRGBA(image.Rect(0, 0, 800, 32)), Src: image.Black}
		DrawString(&d, s, text, false)
		if d.Dot.X-origin.X != width || len(f.dots) == 0 {
			t.Fatal(text, d.Dot, width)
		}
		for _, dot := range f.dots {
			if dot.X%16 != 0 || dot.Y != origin.Y {
				t.Fatal(dot)
			}
		}
	}
}

func TestSyntheticBoldKeepsAdvance(t *testing.T) {
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	faces := Faces{}
	defer faces.Close()
	draw := func(bold bool) (ink int, advance fixed.Int26_6) {
		s := Style{Web: NewWebFont(src, nil), WebWeight: 400, Bold: bold, Size: 32}
		m := image.NewAlpha(image.Rect(0, 0, 96, 64))
		d := font.Drawer{Face: faces.Face(s), Src: image.Black, Dst: m, Dot: fixed.P(4, 40)}
		DrawString(&d, s, "A", false)
		for _, v := range m.Pix {
			ink += int(v)
		}
		return ink, d.Dot.X
	}
	plain, to := draw(false)
	bold, end := draw(true)
	// Chrome's own bold is only a little heavier at this size, as its edges are soft.
	if end != to || bold <= plain {
		t.Fatalf("bold has %d ink and ends at %v, plain has %d and ends at %v", bold, end, plain, to)
	}
}

// The upright of the P in kernel.org's bold text, as Chrome drew it: it starts
// 0.12 of a pixel before a whole one and is two wide.
func TestSyntheticBoldEdges(t *testing.T) {
	wide := &image.Alpha{Pix: []uint8{0, 0, 0, 128, 255, 255, 255, 255, 255, 255, 255, 128}, Stride: 12, Rect: image.Rect(0, 0, 12, 1)}
	mask := image.NewAlpha(image.Rect(0, 0, 5, 1))
	soften(mask, wide, &boldCoverage[0])
	for x, want := range []int{0, 34, 186, 126, 11} {
		if got := int(mask.Pix[x]); max(got-want, want-got) > 14 {
			t.Errorf("pixel %d is %d, Chrome's is %d", x, got, want)
		}
	}
}

// Words measured one at a time end where the whole line does.
func TestWordsDontDrift(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	s := Style{Size: 40.0 / 3, Web: &WebFont{Static: goregularFont(), System: true}}
	face := faces.Face(s)
	_, want := faces.Measure(s, strings.Repeat("n ", 60))
	var got fixed.Int26_6
	rest := 0.0
	for range 60 {
		for _, word := range []string{"n", " "} {
			_, w := MeasureFace(s, face, word, &rest)
			got += w
		}
	}
	if got != want {
		t.Fatalf("%v, want %v", got, want)
	}
}

// Latin text that a page turns right to left is spaced as it is seen.
func TestTurnedText(t *testing.T) {
	if got, ok := Turned("(SSAP"); !ok || got != "PASS)" {
		t.Errorf("Turned gives %q, %v", got, ok)
	}
	if got, ok := Turned("ae\u0301b"); !ok || got != "be\u0301a" {
		t.Errorf("a mark left its letter: %q, %v", got, ok)
	}
	if _, ok := Turned("\u05D0\u05D1"); ok {
		t.Error("Hebrew is turned")
	}
}

func TestCachedWordAdvances(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	for _, web := range []*WebFont{nil, {Static: goregularFont(), System: true}} {
		s := Style{Size: 40.0 / 3, Web: web}
		face := faces.Face(s)
		var words Advances
		var rest, cached float64
		for range 30 {
			for _, text := range []string{"n", " ", "AV", "e\u0301"} {
				want, width := MeasureFace(s, face, text, &rest)
				got, w := MeasureCached(&words, s, face, text, &cached)
				if got != want || w != width || rest != cached {
					t.Fatalf("%q: got %q %v %v, want %q %v %v", text, got, w, cached, want, width, rest)
				}
			}
		}
		if len(words) != 4 {
			t.Fatalf("cached %d words", len(words))
		}
	}
}

// Spacing that isn't a whole number of 64ths is rounded for a run, not a letter.
func TestSpacingDoesNotDrift(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	text := strings.Repeat("letters and words ", 10)
	plain := Style{Size: 16}
	_, want := faces.Measure(plain, text)
	spaced := plain
	spaced.LetterSpacing, spaced.WordSpacing = -0.04, 0.03
	exact := float64(want) + 64*(-0.04*float64(len(text))+0.03*float64(strings.Count(text, " ")))
	_, got := faces.Measure(spaced, text)
	if math.Abs(float64(got)-exact) > 1 {
		t.Errorf("measured %v, want %v", float64(got)/64, exact/64)
	}
	for _, rtl := range []bool{false, true} {
		d := font.Drawer{Dst: image.NewRGBA(image.Rect(0, 0, 2000, 30)), Src: image.Black, Face: faces.Face(spaced), Dot: fixed.P(0, 20)}
		DrawString(&d, spaced, text, rtl)
		if d.Dot.X != got {
			t.Errorf("right to left %v: drew %v, measured %v", rtl, d.Dot.X, got)
		}
	}
}

// The letters of a downloaded font are as wide as the font says, so rounding
// doesn't add up along a line.
func TestDownloadedWidthsDontDrift(t *testing.T) {
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	web := NewWebFont(src, nil)
	metrics, err := src.MetricsAt(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	glyphs, err := src.CharacterMap()
	if err != nil {
		t.Fatal(err)
	}
	const size, spacing, count = 13.3, -0.48, 200
	text := strings.Repeat("n", count)
	want := count * (float64(metrics[glyphs['n']].Advance)*size/float64(src.UnitsPerEm()) + spacing)
	faces := Faces{}
	defer faces.Close()
	s := Style{Web: web, WebWeight: 400, Size: size, LetterSpacing: spacing}
	if _, got := faces.Measure(s, text); math.Abs(float64(got)/64-want) > 1./32 {
		t.Errorf("%d letters are %v px wide, want %v", count, float64(got)/64, want)
	}
}

// A downloaded TrueType font is fitted to whole pixels only if it names its
// glyphs.
func TestFittedByName(t *testing.T) {
	for _, tc := range []struct {
		version byte
		want    bool
	}{{2, true}, {3, false}} {
		src, err := fonts.Decode(goregular.TTF)
		if err != nil {
			t.Fatal(err)
		}
		post, _ := src.Table("post")
		post = bytes.Clone(post)
		post[1] = tc.version
		if err := src.SetTable("post", post); err != nil {
			t.Fatal(err)
		}
		base, err := render.NewFace(src, render.Options{PixelsPerEm: 16})
		if err != nil {
			t.Fatal(err)
		}
		thick := NewWebFont(src, nil).outlined(base, Style{WebWeight: 400, Size: 16}, nil).(*thickFace)
		if got := thick.fit != (fitting{}); got != tc.want {
			t.Errorf("version %d: fitted %v, want %v", tc.version, got, tc.want)
		}
	}
}

// Letter spacing goes after a letter and its marks, not between them.
func TestSpacingKeepsMarks(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	plain := Style{Size: 16}
	spaced := plain
	spaced.LetterSpacing = 5
	const text = "e\u0323\u0302x" // no single character has both marks and spacing
	_, without := faces.Measure(plain, text)
	_, with := faces.Measure(spaced, text)
	if got := with - without; got != fixed.I(10) {
		t.Errorf("two letters are spaced by %v, want 10", got)
	}
	base := faces.Face(plain)
	face := spacedFace{Face: base, spacing: fixed.I(5)}
	if got := face.Kern('e', 0x323) - base.Kern('e', 0x323); got != -fixed.I(5) {
		t.Errorf("a mark is %v from its letter", got)
	}
	for _, pair := range [][2]rune{{'ស', 'ា'}, {'্', 'য'}} {
		a, b := pair[0], pair[1]
		if got := face.Kern(a, b) - base.Kern(a, b); got != -fixed.I(5) {
			t.Errorf("tracking within %q: %v", string(pair[:]), got)
		}
	}
	if got := face.Kern('e', 'x') - base.Kern('e', 'x'); got != 0 {
		t.Errorf("a letter is %v from the one before", got)
	}
}

func TestOverriddenMarkOrigin(t *testing.T) {
	src, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	faces := Faces{}
	defer faces.Close()
	s := Style{Size: 20, Web: &WebFont{Static: src, System: true}}
	f := &positionFace{Face: faces.Face(s)}
	d := font.Drawer{Face: f, Dst: image.NewRGBA(image.Rect(0, 0, 40, 40)), Src: image.Black}
	DrawString(&d, s, "בּ", false)
	if len(f.dots) != 2 || f.dots[0] != f.dots[1] {
		t.Fatalf("base and mark origins %v", f.dots)
	}
}
