package typography

import (
	"sort"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font/opentype"
)

// Apple horizontal pair positioning. Keep immutable views of the font
// tables, without expanding class matrices into individual glyph pairs.
// https://developer.apple.com/fonts/TrueType-Reference-Manual/RM06/Chap6kern.html
// https://developer.apple.com/fonts/TrueType-Reference-Manual/RM06/Chap6kerx.html
type applePairs []appleSubtable
type appleSubtable struct {
	table    ot.Table
	format   int
	extended bool
}

// NewStaticFont reads the selected SFNT directory. Offsets in a collection
// remain relative to the beginning of the entire file.
func NewStaticFont(f *opentype.Font, data []byte, index int) *WebFont {
	w := &WebFont{Static: f}
	file := ot.Table(data)
	dir := file
	if len(file) >= 4 && string(file[:4]) == "ttcf" {
		if index < 0 || index >= file.U32(8) {
			return w
		}
		dir = file.Offset32(12 + 4*index)
	}
	var kern, kerx, vhea, vmtx, gsub, colr, cpal ot.Table
	gpos := false
	for i := 12; i+16 <= len(dir) && i < 12+16*dir.U16(4); i += 16 {
		off, n := dir.U32(i+8), dir.U32(i+12)
		if off < 0 || n < 0 || off > len(file)-n {
			continue
		}
		table := file[off : off+n]
		switch string(dir[i : i+4]) {
		case "BASE":
			w.baselines = readBaselines(table, int(f.UnitsPerEm()))
		case "GSUB":
			gsub = table
		case "COLR":
			colr = table
		case "CPAL":
			cpal = table
		case "vhea":
			vhea = table
		case "vmtx":
			vmtx = table
		case "GPOS":
			w.halves = &halves{gpos: table}
			pairs, singles := table.KernLookups()
			gpos = len(pairs)+len(singles) != 0
		case "kern":
			kern = table
		case "kerx":
			kerx = table
		case "morx":
			if RelaxedWPTFonts {
				w.ligatures = staticLigatures(f, table)
			}
		case "OS/2":
			if len(table) >= 72 {
				w.em = [2]int16{int16(table.U16(68)), int16(table.U16(70))}
			}
		}
	}
	if len(colr) > 0 && len(cpal) > 0 {
		w.colours = newColourTables(colr, cpal)
	}
	if len(vhea) > 0 {
		w.setVertical(vhea, vmtx, gsub, int(f.UnitsPerEm()))
	}
	if !gpos {
		w.apple = readApplePairs(kern, kerx)
	}
	return w
}

func readApplePairs(kern, kerx ot.Table) applePairs {
	if v := kerx.U32(0); v == 0x20000 || v == 0x30000 {
		if pairs := appleSubtables(kerx, true); len(pairs) > 0 {
			return pairs
		}
	}
	if kern.U32(0) == 0x10000 {
		return appleSubtables(kern, false)
	}
	if kern.U16(0) == 0 {
		return windowsSubtables(kern)
	}
	return nil
}

// windowsSubtables reads the sorted pairs of a version zero kern table. Its
// Subtables have a header two bytes shorter than Apple's, so that each is
// read from two bytes before it.
func windowsSubtables(t ot.Table) applePairs {
	var pairs applePairs
	off := 4
	for range min(t.U16(2), 128) {
		if off+14 > len(t) {
			break
		}
		// Horizontal pairs that add to the advance. The length is too short
		// for a long list, which goes on to the end of the table.
		if t.U16(off+4)&0xff07 == 1 {
			pairs = append(pairs, appleSubtable{table: t[off-2:]})
		}
		n := t.U16(off + 2)
		if n < 14 {
			break
		}
		off += n
	}
	return pairs
}

func appleSubtables(t ot.Table, extended bool) applePairs {
	count := t.U32(4)
	if count <= 0 || count > 128 {
		return nil
	}
	var pairs applePairs
	header := 8
	if extended {
		header = 12
	}
	for off := 8; count > 0; count-- {
		n := t.U32(off)
		if n < header || n > len(t)-off {
			return nil
		}
		sub := t[off : off+n]
		off += n
		coverage := sub.U16(4)
		if extended {
			coverage = sub.U32(4)
		}
		// Skip vertical, cross-stream, variation and state-machine subtables.
		if coverage != 0 && coverage != 2 && !(coverage == 3 && !extended) {
			continue
		}
		if extended && sub.U32(8) != 0 {
			continue
		}
		pairs = append(pairs, appleSubtable{sub, coverage, extended})
	}
	return pairs
}

func (pairs applePairs) adjustment(left, right int) int {
	if left == 0 || right == 0 {
		return 0
	}
	sum := 0
	for _, s := range pairs {
		sum += s.value(left, right)
	}
	return sum
}

func (s appleSubtable) value(left, right int) int {
	t := s.table
	switch s.format {
	case 0: // Sorted records of two glyph IDs and a signed advance.
		start, n := 16, t.U16(8)
		if s.extended {
			start, n = 28, t.U32(12)
		}
		if n <= 0 || n > (len(t)-start)/6 {
			return 0
		}
		key := left<<16 | right
		i := sort.Search(n, func(i int) bool { return t.U32(start+i*6) >= key })
		if i < n && t.U32(start+i*6) == key {
			return int(int16(t.U16(start + i*6 + 4)))
		}
	case 2:
		width, l, r, base := t.U16(8), t.U16(10), t.U16(12), t.U16(14)
		if s.extended {
			width, l, r, base = t.U32(12), t.U32(16), t.U32(20), t.U32(24)
		}
		if width <= 0 || base <= 0 || base >= len(t) {
			return 0
		}
		row, col := t.At(l).AppleClass(left, s.extended), t.At(r).AppleClass(right, s.extended)
		// kern includes the array offset in the row. kerx uses offsets
		// relative to the first byte of the array.
		if !s.extended {
			row -= base
		}
		if row < 0 || row%width != 0 || col >= width || col%2 != 0 {
			return 0
		}
		return int(int16(t.U16(base + row + col)))
	case 3: // Compact byte classes with a palette of signed adjustments.
		if len(t) < 14 || max(left, right) >= t.U16(8) {
			return 0
		}
		n, values, rows, cols := t.U16(8), int(t[10]), int(t[11]), int(t[12])
		start := 14 + values*2
		if start+2*n+rows*cols > len(t) {
			return 0
		}
		a, b := int(t[start+left]), int(t[start+n+right])
		if a >= rows || b >= cols {
			return 0
		}
		k := int(t[start+2*n+a*cols+b])
		if k < values {
			return int(int16(t.U16(14 + k*2)))
		}
	}
	return 0
}
