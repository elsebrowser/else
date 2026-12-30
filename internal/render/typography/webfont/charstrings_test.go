package webfont

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// cffIndex returns a list of byte strings as a CFF table holds one.
func cffIndex(items ...[]byte) []byte {
	be := binary.BigEndian
	if len(items) == 0 {
		return []byte{0, 0}
	}
	out := append(be.AppendUint16(nil, uint16(len(items))), 4)
	at := uint32(1)
	out = be.AppendUint32(out, at)
	for _, item := range items {
		at += uint32(len(item))
		out = be.AppendUint32(out, at)
	}
	return append(out, slices.Concat(items...)...)
}

// cffEntry returns an entry of a CFF dictionary.
func cffEntry(operator []byte, operands ...int) (out []byte) {
	for _, v := range operands {
		out = binary.BigEndian.AppendUint32(append(out, 29), uint32(int32(v)))
	}
	return append(out, operator...)
}

// cffTable returns a CFF table whose glyphs each call a program, which calls
// the next as many times as fan, down to the last, which draws a line. With
// keyed the glyphs are in a group that has the programs, and without they
// are the font's.
func cffTable(glyphs, depth, fan int, keyed bool) []byte {
	call := byte(29)
	if keyed {
		call = 10
	}
	var subrs [][]byte
	for i := range depth {
		body := []byte{140, 140, 5}
		if i < depth-1 {
			body = nil
			for range fan {
				body = append(body, byte(139+i+1-107), call)
			}
		}
		subrs = append(subrs, append(body, 11))
	}
	chars := cffIndex(slices.Repeat([][]byte{{139, 139, 21, 139 - 107, call, 14}}, glyphs)...)
	head := append([]byte{1, 0, 4, 4}, cffIndex([]byte("A"))...)
	if !keyed {
		at := len(head) + len(cffIndex(make([]byte, 17))) + 2 + len(cffIndex(subrs...))
		dict := append(cffEntry([]byte{17}, at), cffEntry([]byte{18}, 0, at+len(chars))...)
		return slices.Concat(head, cffIndex(dict), []byte{0, 0}, cffIndex(subrs...), chars)
	}
	at := len(head) + len(cffIndex(make([]byte, 25))) + 2 + 2
	groups := at + len(chars)                          // which group each glyph is in
	fonts := groups + 1 + glyphs                       // the groups
	private := fonts + len(cffIndex(make([]byte, 11))) // the group's dictionary
	dict := slices.Concat([]byte{139, 139, 139, 12, 30}, cffEntry([]byte{17}, at), cffEntry([]byte{12, 36}, fonts), cffEntry([]byte{12, 37}, groups))
	return slices.Concat(head, cffIndex(dict), []byte{0, 0}, []byte{0, 0}, chars, make([]byte, 1+glyphs),
		cffIndex(cffEntry([]byte{18}, 6, private)), cffEntry([]byte{19}, 6), cffIndex(subrs...))
}

// openType returns a font with the glyphs of a CFF table and the other
// tables of a font that has as many glyphs.
func openType(plain, cff []byte) []byte {
	be := binary.BigEndian
	tables := map[string][]byte{"CFF ": cff}
	for i := range int(be.Uint16(plain[4:])) {
		record := plain[12+16*i:]
		if tag := string(record[:4]); slices.Contains([]string{"head", "hhea", "maxp", "hmtx", "cmap", "name", "OS/2", "post"}, tag) {
			tables[tag] = plain[be.Uint32(record[8:]):][:be.Uint32(record[12:])]
		}
	}
	// A font with CFF glyphs has the short form of this table.
	tables["maxp"] = append([]byte{0, 0, 0x50, 0}, tables["maxp"][4:6]...)
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	out := append([]byte("OTTO"), make([]byte, 8+16*len(tags))...)
	be.PutUint16(out[4:], uint16(len(tags)))
	for i, tag := range tags {
		record := out[12+16*i:]
		copy(record, tag)
		sum := tableSum(tables[tag])
		if tag == "head" {
			// Its sum is taken without the sum of the whole font that it holds.
			sum -= be.Uint32(tables[tag][8:])
		}
		be.PutUint32(record[4:], sum)
		be.PutUint32(record[8:], uint32(len(out)))
		be.PutUint32(record[12:], uint32(len(tables[tag])))
		out = append(out, tables[tag]...)
		out = append(out, make([]byte, -len(out)&3)...)
	}
	return out
}

// tableSum returns the sum that a font keeps of each of its tables.
func tableSum(table []byte) (sum uint32) {
	padded := append(bytes.Clone(table), 0, 0, 0)
	for i := 0; i+4 <= len(padded); i += 4 {
		sum += binary.BigEndian.Uint32(padded[i:])
	}
	return sum
}

func TestCharStrings(t *testing.T) {
	plain, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	glyphs := plain.NumGlyphs()
	parse := func(table []byte) bool {
		remaining := MaxPageBytes
		return Parse(&content.Document{Body: packWOFF(openType(goregular.TTF, table)), MediaType: "font/woff"}, &remaining) != nil
	}
	for _, keyed := range []bool{false, true} {
		// A font that asks for little is drawn, and with as many lines as
		// it asks for, so the count is of what is drawn.
		for fan, lines := range map[int]int{1: 1, 2: 512} {
			table := cffTable(glyphs, 10, fan, keyed)
			f, err := sfnt.Parse(openType(goregular.TTF, table))
			if err != nil {
				t.Fatal(keyed, fan, err)
			}
			var b sfnt.Buffer
			segments, err := f.LoadGlyph(&b, 1, fixed.I(16), nil)
			if err != nil || len(segments) != lines+2 {
				t.Errorf("keyed %v, fan %d: %d segments, %v", keyed, fan, len(segments), err)
			}
			if steps := glyphSteps(table, []byte{139, 139, 21, 139 - 107, map[bool]byte{false: 29, true: 10}[keyed], 14}, subrsOf(t, table, keyed), subrsOf(t, table, !keyed)); steps < lines {
				t.Errorf("keyed %v, fan %d: counted %d steps for %d lines", keyed, fan, steps, lines)
			}
			if !saneCharStrings(table) || !parse(table) {
				t.Errorf("keyed %v, fan %d: font refused", keyed, fan)
			}
		}
		// One that asks for millions of lines, or for more than could be
		// counted, is refused at once.
		start := time.Now()
		for _, fan := range []int{4, 5, 100} {
			if table := cffTable(glyphs, 10, fan, keyed); saneCharStrings(table) || parse(table) {
				t.Errorf("keyed %v, fan %d: font loaded", keyed, fan)
			}
		}
		// Each glyph is within its limit, but the font has too many.
		if saneCharStrings(cffTable(60000, 10, 3, keyed)) {
			t.Errorf("keyed %v: font with too much in all is sane", keyed)
		}
		if time.Since(start) > 3*time.Second {
			t.Errorf("took %v to refuse fonts", time.Since(start))
		}
	}
	for _, table := range [][]byte{nil, {1, 0, 4, 4}, cffTable(4, 3, 1, false)[:40], cffTable(4, 3, 1, true)[:60]} {
		if saneCharStrings(table) {
			t.Errorf("table of %d bytes is sane", len(table))
		}
	}
}

// subrsOf returns the programs of a table made by cffTable, or none if it
// was made to keep them elsewhere.
func subrsOf(t *testing.T, table []byte, has bool) index {
	if !has {
		return index{}
	}
	at := len(table)
	for i := range len(table) - 3 {
		// The list of ten programs is the last thing with this start.
		if table[i] == 0 && table[i+1] == 10 && table[i+2] == 4 {
			at = i
		}
	}
	list, _, ok := readIndex(table, at)
	if !ok || list.count() != 10 {
		t.Fatal("no programs found")
	}
	return list
}
