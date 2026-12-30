package opentype

import (
	"iter"
	"math"
)

// Within reports whether every condition of a set holds: that an axis, from -1
// to 1, is in a range.
func (t Table) Within(coords []float64) bool {
	for i := range t.U16(0) {
		c := t.Offset32(2 + 4*i)
		axis := c.U16(2)
		if c.U16(0) != 1 || axis >= len(coords) {
			return false
		}
		at := int(math.Round(coords[axis] * 16384))
		if at < int(int16(c.U16(4))) || at > int(int16(c.U16(6))) {
			return false
		}
	}
	return true
}

// Lookups lists the subtables of a feature's lookups of one kind, in the order
// of the font. extension is the kind that points to another with a long offset.
func (g Table) Lookups(tag string, kind, extension int) (out []Table) {
	list, lookups := g.At(g.U16(6)), g.At(g.U16(8))
	for i := range list.U16(0) {
		p := 2 + i*6
		if p+6 > len(list) {
			break
		}
		if string(list[p:p+4]) != tag {
			continue
		}
		feature := list.At(list.U16(p + 4))
		for j := range min(feature.U16(2), 128) {
			index := feature.U16(4 + 2*j)
			if index >= lookups.U16(0) {
				break
			}
			for is, sub := range g.subtables(index, extension) {
				if is == kind {
					out = append(out, sub)
				}
			}
		}
		break
	}
	return out
}

// Subtables lists those of a lookup, and what kind each is.
func (g Table) Subtables(index int) iter.Seq2[int, Table] {
	return g.subtables(index, 7)
}

func (g Table) subtables(index, extension int) iter.Seq2[int, Table] {
	return func(yield func(int, Table) bool) {
		lookups := g.At(g.U16(8))
		if index >= lookups.U16(0) {
			return
		}
		lookup := lookups.At(lookups.U16(2 + 2*index))
		for k := range min(lookup.U16(4), 128) {
			kind, sub := lookup.U16(0), lookup.At(lookup.U16(6+2*k))
			if kind == extension && sub.U16(0) == 1 {
				kind, sub = sub.U16(2), sub.Offset32(4)
			}
			if !yield(kind, sub) {
				return
			}
		}
	}
}

// Script marks the features of a script in a language, or in its usual one when
// the font has no others for that.
func (g Table) Script(tag, language string) []bool {
	list := g.At(g.U16(4))
	for i := range list.U16(0) {
		p := 2 + i*6
		if p+6 > len(list) || string(list[p:p+4]) != tag {
			continue
		}
		script := list.At(list.U16(p + 4))
		usual := script.At(script.U16(0))
		for j := range script.U16(2) {
			if p := 4 + 6*j; language != "" && p+6 <= len(script) && string(script[p:p+4]) == language {
				usual = script.At(script.U16(p + 4))
				break
			}
		}
		some := make([]bool, g.At(g.U16(6)).U16(0))
		for j := range usual.U16(4) {
			if n := usual.U16(6 + 2*j); n < len(some) {
				some[n] = true
			}
		}
		return some
	}
	return nil
}
