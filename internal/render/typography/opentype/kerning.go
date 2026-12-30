package opentype

import (
	"sort"
)

// Use the first horizontal kern feature. Keep its lookup
// order: adjustments accumulate across lookups, but only the first
// matching subtable within each lookup applies.
func (g Table) KernLookups() (pairs, singles [][]Table) {
	features, lookups := g.At(g.U16(6)), g.At(g.U16(8))
	var feature Table
	for i := range features.U16(0) {
		p := 2 + i*6
		if p+6 <= len(features) && string(features[p:p+4]) == "kern" {
			feature = features.At(features.U16(p + 4))
			break
		}
	}
	// Fonts may repeat offsets. Bound the lookup work per glyph pair
	// independently of the size of the decoded table.
	budget := 128
	for j := range feature.U16(2) {
		index := feature.U16(4 + 2*j)
		if index >= lookups.U16(0) || 6+2*j > len(feature) {
			return nil, nil
		}
		lookup := lookups.At(lookups.U16(2 + 2*index))
		budget -= 1 + lookup.U16(4)
		if budget < 0 {
			return nil, nil
		}
		var subs, alone []Table
		for k := range lookup.U16(4) {
			sub := lookup.At(lookup.U16(6 + 2*k))
			kind := lookup.U16(0)
			if kind == 9 && sub.U16(0) == 1 { // Extension positioning
				kind, sub = sub.U16(2), sub.Offset32(4)
			}
			// XAdvance, optionally followed by an XAdvDevice variation index.
			if kind == 2 && (sub.U16(4) == 4 || sub.U16(4) == 0x44) && sub.U16(6) == 0 {
				subs = append(subs, sub)
			}
			if kind == 1 {
				alone = append(alone, sub)
			}
		}
		if len(subs) > 0 {
			pairs = append(pairs, subs)
		}
		if len(alone) > 0 {
			singles = append(singles, alone)
		}
	}
	return pairs, singles
}

func (t Table) Pair(a, b int) (int, Table, bool) {
	idx := t.At(t.U16(2)).Index(a, true)
	if idx < 0 {
		return 0, nil, false
	}
	size := 2
	if t.U16(4) == 0x44 {
		size = 4
	}
	var p int
	switch t.U16(0) {
	case 1: // Explicit pairs sorted by second glyph.
		if idx >= t.U16(8) {
			return 0, nil, false
		}
		t = t.At(t.U16(10 + idx*2))
		n := t.U16(0)
		i := sort.Search(n, func(i int) bool { return t.U16(2+i*(size+2)) >= b })
		p = 2 + i*(size+2)
		if i == n || t.U16(p) != b {
			return 0, nil, false
		}
		p += 2
	case 2: // Matrix indexed by left and right glyph classes.
		row := t.At(t.U16(8)).Index(a, false)
		col := t.At(t.U16(10)).Index(b, false)
		if row >= t.U16(12) || col >= t.U16(14) {
			return 0, nil, false
		}
		p = 16 + size*(row*t.U16(14)+col)
	default:
		return 0, nil, false
	}
	if p < 0 || p > len(t)-size {
		return 0, nil, false
	}
	var variation Table
	if size == 4 {
		variation = t.At(t.U16(p + 2))
	}
	return int(int16(t.U16(p))), variation, true
}
