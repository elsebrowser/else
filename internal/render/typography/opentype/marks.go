package opentype

// MarkBases returns the tables of a GPOS table that place marks on letters,
// for every script.
func (g Table) MarkBases() (out []Table) {
	features := g.At(g.U16(6))
	seen := map[int]bool{}
	for i := range features.U16(0) {
		p := 2 + i*6
		if p+6 > len(features) {
			break
		}
		if string(features[p:p+4]) != "mark" {
			continue
		}
		feature := features.At(features.U16(p + 4))
		for j := range min(feature.U16(2), 128) {
			index := feature.U16(4 + 2*j)
			if seen[index] {
				continue
			}
			seen[index] = true
			for kind, sub := range g.subtables(index, 9) {
				if kind == 4 && len(out) < 256 {
					out = append(out, sub)
				}
			}
		}
	}
	return out
}

// Anchors returns the points of a letter and of a mark that go together, from
// one of the tables of MarkBases.
func (t Table) Anchors(base, mark int) (on, of Table, ok bool) {
	m, b := t.At(t.U16(2)).Index(mark, true), t.At(t.U16(4)).Index(base, true)
	marks, bases := t.At(t.U16(8)), t.At(t.U16(10))
	if t.U16(0) != 1 || m < 0 || b < 0 || m >= marks.U16(0) || b >= bases.U16(0) {
		return nil, nil, false
	}
	class, classes := marks.U16(2+4*m), t.U16(6)
	if class >= classes {
		return nil, nil, false
	}
	on, of = bases.At(bases.U16(2+2*(b*classes+class))), marks.At(marks.U16(4+4*m))
	return on, of, len(on) >= 6 && len(of) >= 6
}
