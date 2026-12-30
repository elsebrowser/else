package webfont

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"golang.org/x/image/font/gofont/goregular"
)

// withTable returns a plain font with one of its tables replaced.
func withTable(plain []byte, tag string, table []byte) []byte {
	be := binary.BigEndian
	out := bytes.Clone(plain)
	for i := range int(be.Uint16(plain[4:])) {
		if record := out[12+16*i:]; string(record[:4]) == tag {
			be.PutUint32(record[4:], tableSum(table))
			be.PutUint32(record[8:], uint32(len(out)))
			be.PutUint32(record[12:], uint32(len(table)))
		}
	}
	return append(out, table...)
}

// nested returns a glyf table and its offsets. The first glyph is empty and
// each one after is made of the one before, as many times as fan.
func nested(depth, fan int) (glyf []byte, offsets []uint32) {
	be := binary.BigEndian
	offsets = []uint32{0}
	for glyph := 1; glyph <= depth; glyph++ {
		glyf = be.AppendUint16(glyf, 0xffff) // made of other glyphs
		glyf = append(glyf, make([]byte, 8)...)
		for part := range fan {
			flags := uint16(0x20) // another follows
			if part == fan-1 {
				flags = 0
			}
			glyf = be.AppendUint16(be.AppendUint16(glyf, flags), uint16(glyph-1))
			glyf = append(glyf, 0, 0)
		}
		offsets = append(offsets, uint32(len(glyf)))
	}
	return glyf, append([]uint32{0}, offsets...)
}

// maps returns a cmap table that lists one map of every character.
func maps(count int, format uint16) []byte {
	be := binary.BigEndian
	table := be.AppendUint16(be.AppendUint16(nil, 0), uint16(count))
	for range count {
		table = be.AppendUint32(be.AppendUint16(be.AppendUint16(table, 3), 10), uint32(4+8*count))
	}
	table = be.AppendUint32(be.AppendUint16(be.AppendUint16(table, format), 0), 28)
	table = be.AppendUint32(be.AppendUint32(table, 0), 1)
	return be.AppendUint32(be.AppendUint32(be.AppendUint32(table, 0), 0x10ffff), 1)
}

func TestPathologicalFonts(t *testing.T) {
	for name, c := range map[string]struct {
		depth, fan int
		sane       bool
	}{"plain": {1, 1, true}, "accents": {3, 2, true}, "doubling": {32, 2, false}, "deep": {32, 1, false}, "wide": {2, 600, false}} {
		if glyf, offsets := nested(c.depth, c.fan); saneGlyphs(glyf, offsets) != c.sane {
			t.Errorf("%s glyphs: sane is %v", name, !c.sane)
		}
	}
	// A glyph made of itself.
	glyf, offsets := nested(1, 1)
	binary.BigEndian.PutUint16(glyf[12:], 1)
	if saneGlyphs(glyf, offsets) || saneGlyphs(glyf[:11], offsets) {
		t.Error("accepted a glyph that never ends")
	}
	if saneMaps(maps(1, 13)) || saneMaps(maps(20, 12)) || saneMaps(nil) || saneMaps(maps(1, 12)[:30]) {
		t.Error("accepted a map of every character")
	}

	// The same fonts are refused when loaded, before they take any time.
	parse := func(font []byte) bool {
		remaining := MaxPageBytes
		return Parse(&content.Document{Body: packWOFF(font), MediaType: "font/woff"}, &remaining) != nil
	}
	if !parse(goregular.TTF) {
		t.Fatal("valid font rejected")
	}
	// A table that is put in place of another is not itself why a font is
	// refused.
	be := binary.BigEndian
	for i := range int(be.Uint16(goregular.TTF[4:])) {
		if record := goregular.TTF[12+16*i:]; string(record[:4]) == "cmap" {
			cmap := goregular.TTF[be.Uint32(record[8:]):][:be.Uint32(record[12:])]
			if !parse(withTable(goregular.TTF, "cmap", cmap)) {
				t.Fatal("font with its own map moved is rejected")
			}
		}
	}
	start := time.Now()
	for _, count := range []int{1, 16, 5000} {
		if parse(withTable(goregular.TTF, "cmap", maps(count, 13))) {
			t.Error("loaded a font with maps of every character")
		}
	}
	if time.Since(start) > time.Second {
		t.Errorf("took %v to refuse a font", time.Since(start))
	}
}

// A format 12 cmap can reuse a small set of glyphs over many disjoint
// ranges. Loading it should never allocate a map entry for each rune.
func TestLargeRangeMap(t *testing.T) {
	be := binary.BigEndian
	const span = 128
	const groups = maxMapped/span + 1
	cmap := maps(1, 12)[:28]
	be.PutUint32(cmap[16:], 16+12*groups)
	be.PutUint32(cmap[24:], groups)
	for i := range groups {
		start := uint32(i * span)
		cmap = be.AppendUint32(cmap, start)
		cmap = be.AppendUint32(cmap, start+span-1)
		cmap = be.AppendUint32(cmap, 1)
	}
	if saneMaps(cmap) {
		t.Fatal("large character map allowed to expand")
	}
	remaining := MaxPageBytes
	face := Parse(&content.Document{Body: packWOFF(withTable(goregular.TTF, "cmap", cmap)), MediaType: "font/woff"}, &remaining)
	if face == nil || face.Static == nil || face.Source != nil {
		t.Fatal("expected a range-backed face")
	}
	for _, r := range []rune{'A', 0x10041, 0x80041} {
		if got, err := face.Static.GlyphIndex(nil, r); err != nil || got != 66 {
			t.Errorf("%U maps to %d, %v", r, got, err)
		}
	}
	be.PutUint32(cmap[40:], 100)
	if boundedMaps(cmap, 256) {
		t.Fatal("accepted overlapping groups")
	}
	be.PutUint32(cmap[40:], span)
	be.PutUint32(cmap[36:], 200)
	if boundedMaps(cmap, 256) {
		t.Fatal("accepted missing glyphs")
	}
}
