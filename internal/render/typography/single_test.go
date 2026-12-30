package typography

import (
	"encoding/binary"
	"fmt"
	"testing"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

func table16(values ...int) ot.Table {
	var b []byte
	for _, v := range values {
		b = binary.BigEndian.AppendUint16(b, uint16(v))
	}
	return b
}

// A font can widen its letters by themselves with its kern feature, which
// font-kerning turns off.
func TestSingleAdjustmentWidensLetters(t *testing.T) {
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := src.CharacterMap()
	if err != nil {
		t.Fatal(err)
	}
	em := src.UnitsPerEm()
	gpos := table16(1, 0, 0, 10, 24) // header
	gpos = append(gpos, table16(1)...)
	gpos = append(gpos, "kern"...)
	gpos = append(gpos, table16(8, 0, 1, 0)...)                     // feature, at 18
	gpos = append(gpos, table16(1, 4, 1, 0, 1, 8)...)               // lookups, at 24, and the lookup, at 28
	gpos = append(gpos, table16(1, 10, 5, int(em)/4, int(em)/2)...) // the adjustment, at 36
	gpos = append(gpos, table16(1, 1, int(chars['n']))...)          // its coverage
	if err := src.SetTable("GPOS", gpos); err != nil {
		t.Fatal(err)
	}
	w := NewWebFont(src, nil)
	width := func(kerning, text string) float64 {
		faces := Faces{}
		defer faces.Close()
		_, a := faces.Measure(Style{Web: w, Size: 20, WebWeight: 400, Kerning: kerning}, text)
		return float64(a) / 64
	}
	if got := width("", "nnn") - width("none", "nnn"); got < 29.9 || got > 30.1 {
		t.Errorf("three letters are %v px wider, want 30", got)
	}
	if got := width("", "mmm") - width("none", "mmm"); got != 0 {
		t.Errorf("letters that are not covered are %v px wider", got)
	}
}

// A set of conditions holds only when every axis is in its range.
func TestVariationConditions(t *testing.T) {
	set := table16(2, 0, 10, 0, 18, 1, 0, 0, 0x2000, 1, 1, 0xc000, 0)
	for _, tc := range []struct {
		coords []float64
		want   bool
	}{{[]float64{0.5, -1}, true}, {[]float64{0.51, -1}, false}, {[]float64{0.2, 0.1}, false}, {[]float64{0.2}, false}} {
		if got := set.Within(tc.coords); got != tc.want {
			t.Errorf("%v: %v", tc.coords, got)
		}
	}
}

// Without a table of varied widths, the width of a letter is a whole number of
// font units.
func TestVariableWidthsWithoutTableAreWhole(t *testing.T) {
	src, err := fonts.Decode(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWebFont(src, []fonts.Axis{{Tag: "wght"}})
	base := lineFace{Face: Faces{}.Face(Style{Size: 16}), source: src}
	f, ok := w.whole(base, w.variants, Style{Size: 16}, nil).(wholeFace)
	if !ok {
		t.Fatal("the widths are not rounded")
	}
	if other, ok := w.whole(base, w.variants, Style{Size: 32}, nil).(wholeFace); !ok || f.units != other.units {
		t.Fatal("different sizes should share the same font-unit advances")
	}
	f.units = widthFace{base, 40*64 + 40}
	if got, want := f.advance('n', 0), int(41*f.scale*64+0.5); int(got) != want {
		t.Errorf("got %d, want %d", got, want)
	}
}

type widthFace struct {
	font.Face
	width fixed.Int26_6
}

func (f widthFace) GlyphAdvance(rune) (fixed.Int26_6, bool) { return f.width, true }

// Only the last "liga" record is enabled for Latin. Earlier records
// with the same tag belong to other scripts.
func scriptFeatures(n int) ot.Table {
	g := table16(1, 0, 10, 28+2*n, 0)
	g = append(g, table16(1)...)
	g = append(g, "latn"...)
	g = append(g, table16(8, 4, 0, 0, 0xffff, n)...)
	for i := range n {
		g = binary.BigEndian.AppendUint16(g, uint16(n-1+i))
	}
	g = binary.BigEndian.AppendUint16(g, uint16(2*n-1))
	for i := range 2*n - 1 {
		if i < n {
			g = append(g, "liga"...)
		} else {
			g = append(g, "kern"...)
		}
		offset := 2 + 6*(2*n-1)
		if i == n-1 {
			offset += 6
		}
		g = binary.BigEndian.AppendUint16(g, uint16(offset))
	}
	return append(g, table16(0, 1, 3, 0, 1, 7)...)
}

func TestScriptFeatures(t *testing.T) {
	g := scriptFeatures(8)
	got := chosen(g, Features{"liga": 1}, g.Script("latn", ""), nil)
	if len(got) != 1 || got[7] != 1 {
		t.Fatalf("Latin lookups = %v", got)
	}
	// An invalid feature index must not enable an unrelated lookup.
	binary.BigEndian.PutUint16(g[28:], 0xffff)
	if got := chosen(g, Features{"liga": 1}, g.Script("latn", ""), nil); len(got) != 0 {
		t.Fatalf("unexpected Latin lookups = %v", got)
	}
	if got := chosen(g, Features{"liga": 1}, nil, nil); len(got) != 1 || got[3] != 1 {
		t.Fatalf("unfiltered lookups = %v", got)
	}
}

func BenchmarkScriptFeatures(b *testing.B) {
	for _, n := range []int{256, 1024, 4096} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			g := scriptFeatures(n)
			features := Features{"liga": 1}
			for b.Loop() {
				chosen(g, features, g.Script("latn", ""), nil)
			}
		})
	}
}
