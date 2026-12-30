package typography

import (
	"encoding/binary"
	"image"
	"math"
	"slices"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

func TestMetrics(t *testing.T) {
	f := Faces{}
	defer f.Close()
	regular := Style{Size: 16}
	for _, s := range []Style{regular, {Size: 16, Bold: true}, {Size: 16, Italic: true}, {Size: 16, Bold: true, Italic: true}, {Size: 16, Mono: true}} {
		a, w := f.Measure(s, "Café — ‘naïve’…")
		b, v := f.Measure(s, "Cafe\u0301 — ‘nai\u0308ve’…")
		if a != b || w != v || w <= 0 {
			t.Fatalf("%+v: %q %v vs %q %v", s, a, w, b, v)
		}
		for _, r := range a {
			if _, ok := f.Face(s).GlyphAdvance(r); !ok {
				t.Errorf("%+v missing %q", s, r)
			}
		}
		top, bottom := f.Line(s)
		// As in other browsers, a line is as tall as the font asks for.
		if m := f.Face(s).Metrics(); top != m.Ascent.Round() || bottom != m.Descent.Round() || bottom <= 0 {
			t.Fatalf("%+v: line %d+%d, metrics %+v", s, top, bottom, m)
		}
	}
	_, a := f.Measure(regular, "Hamburg")
	_, b := f.Measure(Style{Size: 16, Bold: true}, "Hamburg")
	if a == b {
		t.Fatal("bold advance should differ")
	}
}

func TestMediumFallback(t *testing.T) {
	for _, italic := range []bool{false, true} {
		s := Style{Medium: true, Italic: italic}
		medium := s.bundledFont()
		s.Medium = false
		if medium == s.bundledFont() {
			t.Fatal("medium fell back to regular")
		}
		s.Bold = true
		if medium == s.bundledFont() {
			t.Fatal("medium fell back to bold")
		}
	}
}

type gappedFace struct{ font.Face }

func (gappedFace) Metrics() font.Metrics {
	return font.Metrics{Height: 1446, Ascent: 946, Descent: 334}
}

// The parts of a line are rounded by themselves, whichever font it is in, so
// the gap can't move the baseline when line-height is set (python.org).
func TestLinePartsAreRounded(t *testing.T) {
	for name, web := range map[string]*WebFont{"bundled": nil, "downloaded": {}, "system": {System: true}} {
		s := Style{Size: 20, Web: web}
		faces := Faces{s: gappedFace{}}
		if a, b := faces.Extent(s); a != 15 || b != 5 {
			t.Errorf("%s: extent %d+%d", name, a, b)
		}
		if a, b := faces.Line(s); a != 16 || b != 7 {
			t.Errorf("%s: line %d+%d", name, a, b)
		}
	}
}

// Smoothing thickens the letters of a static system font upwards and to both
// sides, light ink looks heavier, and leaves their bottoms and advances alone.
func TestSystemGlyphsAreThickened(t *testing.T) {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	faces := Faces{}
	defer faces.Close()
	dot := fixed.P(8, 40)
	// The ink of a letter in all, and in its bottom row, in pixels.
	ink := func(s Style) (all, bottom float64, advance fixed.Int26_6) {
		r, m, p, advance, ok := faces.Face(s).Glyph(dot, 'H')
		if !ok {
			t.Fatal("missing glyph")
		}
		for y := range r.Dy() {
			for x := range r.Dx() {
				v := float64(m.(*image.Alpha).AlphaAt(p.X+x, p.Y+y).A) / 255
				all += v
				if r.Min.Y+y >= 40 {
					bottom += v
				}
			}
		}
		return all, bottom, advance
	}
	for _, size := range []float64{10, 12.5, 17, 34} {
		plain, _, advance := ink(Style{Size: size, Web: &WebFont{Static: parsed}})
		system := Style{Size: size, Web: &WebFont{Static: parsed, System: true}}
		dark, bottom, w := ink(system)
		system.Ink = 3
		light, _, _ := ink(system)
		if !(plain < dark && dark < light) || bottom > 0.02 || w != advance {
			t.Errorf("%gpx: plain %.2f dark %.2f light %.2f, %.2f below the line, advance %v want %v", size, plain, dark, light, bottom, w, advance)
		}
		system.Smoothing = "antialiased"
		// It is no thicker, but is still fitted to whole pixels at some sizes.
		moved := fitted(staticHeights(parsed, size), size) != fitting{}
		if v, bottom, w := ink(system); (v == plain) == moved || v >= dark || bottom > 0.02 || w != advance {
			t.Errorf("%gpx: antialiased %.2f, plain %.2f, %.2f below the line, advance %v want %v", size, v, plain, bottom, w, advance)
		}
	}
}

// A letter is drawn the same far down a page as at its top.
func TestThickenedGlyphsDontDependOnPosition(t *testing.T) {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	faces := Faces{}
	defer faces.Close()
	face := faces.Face(Style{Size: 13, Web: &WebFont{Static: parsed, System: true}})
	move := image.Pt(1003, 40007)
	for _, r := range "test&@8" {
		at := fixed.Point26_6{X: 11, Y: fixed.I(20)}
		near, mask, _, _, _ := face.Glyph(at, r)
		want := slices.Clone(mask.(*image.Alpha).Pix)
		far, mask, _, _, _ := face.Glyph(at.Add(fixed.P(move.X, move.Y)), r)
		if far != near.Add(move) || !slices.Equal(want, mask.(*image.Alpha).Pix) {
			t.Errorf("%c changes when it is moved", r)
		}
	}
}

func TestBundledFacesShareOnlyParsedFont(t *testing.T) {
	a, b := Faces{}, Faces{}
	defer a.Close()
	defer b.Close()
	s := Style{Size: 16}
	first := a.Face(s).(blankFace).Face.(joinFace).Face.(*scaledFace)
	second := b.Face(s).(blankFace).Face.(joinFace).Face.(*scaledFace)
	if first == second || first.source != second.source || first != a.Face(s).(blankFace).Face.(joinFace).Face {
		t.Fatal("unexpected parsed font or face sharing")
	}
	s.Size = 28
	if a.Face(s).(blankFace).Face.(joinFace).Face.(*scaledFace).source != first.source {
		t.Fatal("size caused a reparse")
	}
}

type missingGlyphFace struct{ font.Face }

func (missingGlyphFace) GlyphAdvance(rune) (fixed.Int26_6, bool) { return 0, false }
func (missingGlyphFace) GlyphBounds(rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return fixed.Rectangle26_6{}, 0, false
}
func (missingGlyphFace) Glyph(fixed.Point26_6, rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return image.Rectangle{}, nil, image.Point{}, 0, false
}

func TestWebFallbackPunctuation(t *testing.T) {
	primary, err := staticFace(goregularFont(), 24)
	if err != nil {
		t.Fatal(err)
	}
	f := &webFallback{Face: missingGlyphFace{primary}, style: Style{Size: 24, Bold: true}}
	defer f.Close()
	for _, r := range "%—:" {
		a, ok := f.GlyphAdvance(r)
		b, w, bok := f.GlyphBounds(r)
		rect, mask, _, v, gok := f.Glyph(fixed.P(0, 24), r)
		if !ok || !bok || !gok || a <= 0 || a != w || a != v || b.Empty() || rect.Empty() || mask == nil {
			t.Errorf("inconsistent fallback for %q", r)
		}
	}
}

func TestMissingSpacesAreBlank(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	face := faces.Face(Style{Size: 16})
	for r, want := range map[rune]fixed.Int26_6{'\u3000': fixed.I(16), '\u2003': fixed.I(16), '\u1680': fixed.I(8)} {
		rect, _, _, advance, ok := face.Glyph(fixed.Point26_6{}, r)
		if !ok || !rect.Empty() || advance != want {
			t.Errorf("%U drew %v and moved %v, want nothing and %v", r, rect, advance, want)
		}
	}
}

// At small whole sizes the tops of letters are on whole pixels, while their
// bottoms stay on the baseline. Other sizes are left alone.
func TestSmallSystemGlyphsAreFitted(t *testing.T) {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	faces := Faces{}
	defer faces.Close()
	// How much of the top row of a letter is covered, against its next row.
	// An edge on a whole pixel can spill a trace of ink into the row above.
	top := func(size float64, r rune, smoothing string) float64 {
		b, m, _, _, ok := faces.Face(Style{Size: size, Smoothing: smoothing, Web: &WebFont{Static: parsed, System: true}}).Glyph(fixed.P(8, 40), r)
		if !ok || b.Max.Y != 40 {
			t.Fatalf("%gpx %c: bounds %v", size, r, b)
		}
		var above float64
		for y := range b.Dy() {
			row := 0.0
			for x := range b.Dx() {
				row += float64(m.(*image.Alpha).AlphaAt(x, y).A)
			}
			if above > 0.02*row {
				return above / row
			}
			above = row
		}
		return 0
	}
	for _, size := range []float64{12, 16} {
		for _, smoothing := range []string{"", "antialiased"} {
			if v := top(size, 'H', smoothing); v < 0.95 {
				t.Errorf("%gpx %s: top row of H is %.2f covered", size, smoothing, v)
			}
		}
	}
	for _, size := range []float64{13.33, 9, 19} {
		if fitted(staticHeights(parsed, size), size) != (fitting{}) {
			t.Errorf("fitted %gpx, which macOS leaves alone", size)
		}
	}
}

// The steps are those at which Chrome changes the edges of letters.
func TestInkSteps(t *testing.T) {
	for _, c := range []struct{ r, g, b, want uint8 }{
		{0, 0, 0, 0}, {48, 48, 48, 0}, {64, 64, 64, 1}, {112, 112, 112, 1}, {128, 128, 128, 2}, {160, 160, 160, 2},
		{192, 192, 192, 3}, {255, 255, 255, 3}, {255, 0, 0, 0}, {0, 255, 0, 2}, {0, 0, 255, 0}, {255, 255, 0, 3},
	} {
		if got := Ink(c.r, c.g, c.b); got != c.want {
			t.Errorf("%d %d %d: step %d, want %d", c.r, c.g, c.b, got, c.want)
		}
	}
	for ink, table := range inkCoverage {
		if table[0] != 0 || table[255] != 255 || !slices.IsSorted(table[:]) {
			t.Errorf("step %d changes clear or solid pixels, or isn't in order", ink)
		}
	}
}

// A square and a diamond both grow by the same amount across and up.
func TestThickenedDiagonals(t *testing.T) {
	segments := sfnt.Segments{{Op: sfnt.SegmentOpMoveTo}, {Op: sfnt.SegmentOpLineTo}, {Op: sfnt.SegmentOpLineTo}, {Op: sfnt.SegmentOpLineTo}}
	for _, c := range []struct{ points, want []point }{
		{[]point{{0, 0}, {8, 0}, {8, 8}, {0, 8}}, []point{{-1, -2}, {9, -2}, {9, 8}, {-1, 8}}},
		{[]point{{4, 0}, {8, 4}, {4, 8}, {0, 4}}, []point{{4, -3}, {10, 3}, {4, 9}, {-2, 3}}},
	} {
		got := slices.Clone(c.points)
		thicken(segments, got, 2, false)
		for i, p := range got {
			if math.Abs(float64(p.x-c.want[i].x)) > 0.01 || math.Abs(float64(p.y-c.want[i].y)) > 0.01 {
				t.Errorf("%v became %v, want %v", c.points, got, c.want)
				break
			}
		}
	}
}

// With no bold font, every edge moves out by the same and nothing moves up.
func TestEmboldenedOutline(t *testing.T) {
	segments := sfnt.Segments{{Op: sfnt.SegmentOpMoveTo}, {Op: sfnt.SegmentOpLineTo}, {Op: sfnt.SegmentOpLineTo}, {Op: sfnt.SegmentOpLineTo}}
	got := []point{{0, 0}, {8, 0}, {8, 8}, {0, 8}}
	thicken(segments, got, 2, true)
	if want := []point{{-1, -1}, {9, -1}, {9, 9}, {-1, 9}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if small, large := emboldening(9), emboldening(72); math.Abs(float64(small)-9./24) > 1e-5 || math.Abs(float64(large)-72./32) > 1e-5 {
		t.Errorf("widths of %g and %g", small, large)
	}
}

func TestOutlinePreparation(t *testing.T) {
	faces := Faces{}
	defer faces.Close()
	calls := 0
	f := &outlineFace{faces.Face(Style{Size: 16}), func(base font.Face) font.Face { calls++; return base }}
	f.Metrics()
	f.GlyphBounds('A')
	advance, ok := f.GlyphAdvance('A')
	if !ok || calls != 0 {
		t.Fatalf("measurement prepared outlines %d times", calls)
	}
	for range 2 {
		if _, _, _, got, ok := f.Glyph(fixed.Point26_6{}, 'A'); !ok || got != advance || calls != 1 {
			t.Fatalf("paint got advance %v, preparations %d", got, calls)
		}
	}
}

func TestOutlineCache(t *testing.T) {
	calls := map[rune]int{}
	load := cachedOutlines(func(r rune) (sfnt.Segments, bool) {
		calls[r]++
		switch r {
		case 'x':
			return nil, false
		case 'y':
			return make(sfnt.Segments, 1, 2049), true
		}
		return make(sfnt.Segments, 1), true
	})
	for range 2 {
		for _, r := range "xyz" {
			path, ok := load(r)
			if ok != (r != 'x') || ok && len(path) != 1 {
				t.Fatalf("%c: path %v ok %t", r, path, ok)
			}
		}
	}
	if calls['x'] != 2 || calls['y'] != 2 || calls['z'] != 1 {
		t.Fatal(calls)
	}
}

func TestZeroFontExtent(t *testing.T) {
	if up, down := (Faces{}).Extent(Style{}); up != 0 || down != 0 {
		t.Errorf("zero-size font extends %d above and %d below baseline", up, down)
	}
}

// A font with no hyphen is fitted from the height of its capitals, which move
// only when that is about as far as the small letters do.
func TestFittedWithoutHyphen(t *testing.T) {
	for _, test := range []struct {
		capital, by float64
		fixed       bool
	}{{11.3, -0.3, true}, {11.75, 0, false}} {
		fit := fitted(func(r rune) (low, high float64) {
			switch r {
			case 'H':
				return 0, test.capital
			case 'x':
				return 0, 8.2
			case 'o':
				return -0.1, 8.3
			}
			return 0, 0
		}, 12)
		if fit.fixed != test.fixed || math.Abs(float64(fit.capitalBy)-test.by) > 1e-6 || math.Abs(float64(fit.smallBy)+0.3) > 1e-6 {
			t.Errorf("capitals of %v fitted by %+v", test.capital, fit)
		}
	}
}

// 4.4925 pixels is nearer to 4 than 5, though it is 4.5 to the nearest 64th.
func TestMeasuresAreCut(t *testing.T) {
	if got := cut(4.4925).Round(); got != 4 {
		t.Error(got)
	}
	if got := cut(4.5).Round(); got != 5 {
		t.Error(got)
	}
}

// The height of an x is that of the letter, whatever the font records, and
// isn't rounded to a fraction of a pixel. The number is Chrome's.
func TestXHeightIsMeasured(t *testing.T) {
	data := slices.Clone(goregular.TTF)
	for i := range int(binary.BigEndian.Uint16(data[4:])) {
		if record := data[12+16*i:]; string(record[:4]) == "OS/2" {
			binary.BigEndian.PutUint16(data[binary.BigEndian.Uint32(record[8:])+86:], 700)
		}
	}
	src, err := opentype.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	f := Faces{}
	defer f.Close()
	for _, size := range []float64{7.2, 14.4, 1000} {
		if got, want := f.XHeight(Style{Size: size, Web: &WebFont{Static: src}}), 0.530273*size; math.Abs(got-want) > size/50000 {
			t.Errorf("at %gpx an x is %g high, want %g", size, got, want)
		}
	}
}

// The heights that macOS gives an o, which it rounds up from less of a pixel as
// the size grows.
func TestSmallLettersRoundUp(t *testing.T) {
	for _, test := range []struct{ size, round, top float64 }{{10, 5.21, 5}, {12, 6.252, 6}, {14, 7.28, 7}, {14, 7.294, 8}, {16, 8.256, 9}} {
		fit := fitted(func(r rune) (low, high float64) {
			switch r {
			case 'H':
				return 0, 0.663 * test.size
			case 'x':
				return 0, test.round - 0.05
			case 'o':
				return -0.15, test.round
			}
			return 0, 1.2
		}, test.size)
		if got := test.round + float64(fit.smallBy); math.Abs(got-test.top) > 1e-6 {
			t.Errorf("at %vpx the top of an o %v tall is at %v, want %v", test.size, test.round, got, test.top)
		}
	}
}

func TestHas(t *testing.T) {
	src, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	if w := (&WebFont{Static: src}); !w.Has('a') || w.Has('\u65e5') {
		t.Error("wrong characters")
	}
}
