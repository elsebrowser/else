// Package opentype reads font tables using offsets relative to each subtable.
package opentype

import (
	"encoding/binary"
	"iter"
	"sort"
)

// Offsets are relative to their containing OpenType subtable. A missing
// or out-of-range reference behaves like an empty table.
type Table []byte

func (t Table) U16(i int) int {
	if i < 0 || i > len(t)-2 {
		return 0
	}
	return int(binary.BigEndian.Uint16(t[i:]))
}

func (t Table) At(i int) Table {
	if i <= 0 || i >= len(t) {
		return nil
	}
	return t[i:]
}

func (t Table) Offset32(i int) Table {
	return t.At(t.U32(i))
}

func (t Table) U32(i int) int {
	if i < 0 || i > len(t)-4 {
		return 0
	}
	return int(binary.BigEndian.Uint32(t[i:]))
}

// At0 is at for an offset that may be zero.
func (t Table) At0(i int) Table {
	if i == 0 {
		return t
	}
	return t.At(i)
}

// Coverage and ClassDef share the same range layout in format 2.
// Missing glyphs have class zero but are absent from coverage.
func (t Table) Index(glyph int, coverage bool) int {
	switch t.U16(0) {
	case 1:
		if coverage {
			n := t.U16(2)
			i := sort.Search(n, func(i int) bool { return t.U16(4+2*i) >= glyph })
			if i < n && t.U16(4+2*i) == glyph {
				return i
			}
		} else if i := glyph - t.U16(2); i >= 0 && i < t.U16(4) {
			return t.U16(6 + 2*i)
		}
	case 2:
		n := t.U16(2)
		i := sort.Search(n, func(i int) bool { return t.U16(6+6*i) >= glyph })
		p := 4 + 6*i
		if i < n && glyph >= t.U16(p) {
			if coverage {
				return t.U16(p+4) + glyph - t.U16(p)
			}
			return t.U16(p + 4)
		}
	}
	if coverage {
		return -1
	}
	return 0
}

// Covered lists the glyphs of a coverage table, each with its place in it.
func (t Table) Covered() iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		at := 0
		for i := range t.U16(2) {
			low, high := t.U16(4+2*i), t.U16(4+2*i)
			if t.U16(0) == 2 {
				low, high = t.U16(4+6*i), t.U16(6+6*i)
			}
			for glyph := low; glyph <= high; glyph++ {
				if !yield(glyph, at) {
					return
				}
				at++
			}
		}
	}
}

// A legacy class table is a contiguous range. Extended tables use the
// AAT lookup encodings with 16-bit byte offsets.
func (t Table) AppleClass(glyph int, extended bool) int {
	if !extended {
		if i := glyph - t.U16(0); i >= 0 && i < t.U16(2) {
			return t.U16(4 + 2*i)
		}
		return 0
	}
	switch kind := t.U16(0); kind {
	case 0:
		return t.U16(2 + glyph*2)
	case 2, 4, 6:
		size, n := t.U16(2), t.U16(4)
		if (kind == 6 && size != 4) || (kind != 6 && size != 6) || 12+size*n > len(t) {
			return 0
		}
		i := sort.Search(n, func(i int) bool { return t.U16(12+size*i) >= glyph })
		if i == n {
			return 0
		}
		at := 12 + i*size
		if kind == 6 {
			if t.U16(at) == glyph {
				return t.U16(at + 2)
			}
			return 0
		}
		first := t.U16(at + 2)
		if glyph < first {
			return 0
		}
		v := t.U16(at + 4)
		if kind == 4 {
			return t.U16(v + 2*(glyph-first))
		}
		return v
	case 8:
		if i := glyph - t.U16(2); i >= 0 && i < t.U16(4) {
			return t.U16(6 + i*2)
		}
	case 10:
		if i := glyph - t.U16(4); t.U16(2) == 2 && i >= 0 && i < t.U16(6) {
			return t.U16(8 + i*2)
		}
	}
	return 0
}
