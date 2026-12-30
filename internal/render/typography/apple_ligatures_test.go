package typography

import (
	"encoding/binary"
	"slices"
	"testing"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font/opentype"
)

// morx makes a table that joins glyphs 5 and 6 into 9, and 5, 5 and 6 into 10,
// or leaves that off as fixed width fonts do.
func morx(on bool) ot.Table {
	be := binary.BigEndian
	words := func(v ...uint16) (b []byte) {
		for _, v := range v {
			b = be.AppendUint16(b, v)
		}
		return b
	}
	long := func(v ...uint32) (b []byte) {
		for _, v := range v {
			b = be.AppendUint32(b, v)
		}
		return b
	}
	classes := words(8, 5, 2, 4, 5)
	// Six classes to a state, of which the first two states start the text.
	states := words(
		0, 0, 0, 0, 1, 0,
		0, 0, 0, 0, 1, 0,
		0, 0, 0, 0, 2, 3,
		0, 0, 0, 0, 0, 4)
	entries := words(0, 0, 0, 2, 0x8000, 0, 3, 0x8000, 0, 0, 0xa000, 0, 0, 0xa000, 2)
	// The components are at 5 and 6 less than the glyphs.
	back := func(n uint32) uint32 { return -n & 0x3fffffff }
	actions := long(back(5), 0x80000000|back(5), back(5), back(5), 0x80000000|back(5))
	components, joined := words(1, 0), words(0, 9, 10)
	header := long(6)
	at := uint32(28)
	parts := [][]byte{classes, states, entries, actions, components, joined}
	for _, p := range parts {
		header = append(header, long(at)...)
		at += uint32(len(p))
	}
	machine := header
	for _, p := range parts {
		machine = append(machine, p...)
	}
	defaults := uint32(0)
	if on {
		defaults = 2
	}
	sub := append(long(uint32(12+len(machine)), 2, 2), machine...)
	chain := append(long(defaults, uint32(28+len(sub)), 1, 1), words(1, 2, 0, 2, 0xffff, 0xffff)...)
	return append(long(0x20000, 1), append(chain, sub...)...)
}

func TestAppleLigatures(t *testing.T) {
	var got [][]uint16
	for _, f := range appleLigatures(morx(true), []uint16{4, 5, 6, 7}) {
		got = append(got, append(append([]uint16{f.first}, f.rest...), f.glyph))
	}
	if want := [][]uint16{{5, 5, 6, 10}, {5, 6, 9}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := appleLigatures(morx(false), []uint16{5, 6}); len(got) != 0 {
		t.Errorf("a font that leaves them off has %v", got)
	}
	// Damaged tables are only read as far as they go.
	whole := morx(true)
	for i := range whole {
		appleLigatures(whole[:i], []uint16{5, 6})
		bad := slices.Clone(whole)
		bad[i] ^= 0xff
		appleLigatures(bad, []uint16{5, 6})
	}
}

// Times joins letters and Courier does not.
func TestSystemLigatures(t *testing.T) {
	for name, want := range map[string][]int{"Times": {1, 2, 1}, "Courier": nil} {
		data := SystemFile("/System/Library/Fonts/" + name + ".ttc")
		if len(data) == 0 {
			t.Skip("no " + name)
		}
		c, err := opentype.ParseCollection(data)
		if err != nil {
			t.Fatal(err)
		}
		f, err := c.Font(0)
		if err != nil {
			t.Fatal(err)
		}
		s := Style{Size: 16, Web: NewStaticFont(f, data, 0)}
		if !RelaxedWPTFonts {
			want = nil
		}
		if _, got := Ligated(s, "afib"); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
		s.Features = `"clig" 0,"liga" 0`
		if _, got := Ligated(s, "afib"); got != nil {
			t.Errorf("%s joins letters when told not to: %v", name, got)
		}
	}
}
