package opentype

import (
	"github.com/coalaura/fonts"
)

// GDEF ItemVariationStore regions use the same normalised axes as the outlines.
func (store Table) Scalars(coords []float64) []float64 {
	if store.U16(0) != 1 || len(coords) == 0 {
		return nil
	}
	list := store.Offset32(2)
	n := list.U16(2)
	if n > 4096 || list.U16(0) != len(coords) || 4+6*n*len(coords) > len(list) {
		return nil
	}
	scales := make([]float64, n)
	region := make(fonts.Region, len(coords))
	value := func(i int) float64 { return float64(int16(list.U16(i))) / 16384 }
	for i := range scales {
		for j := range region {
			p := 4 + 6*(i*len(coords)+j)
			region[j] = fonts.RegionAxis{Start: value(p), Peak: value(p + 2), End: value(p + 4)}
		}
		scales[i] = region.Scalar(coords)
	}
	return scales
}

// Delta returns what a variation adds to a value, by the value's place in an
// ItemVariationStore.
func (store Table) Delta(outer, row int, scalars []float64) float64 {
	if outer >= store.U16(6) {
		return 0
	}
	data := store.Offset32(8 + outer*4)
	words, n := data.U16(2), data.U16(4)
	if n > 256 || row >= data.U16(0) || words > n || words >= 0x8000 {
		return 0
	}
	p := 6 + 2*n + row*(words+n)
	if p < 0 || p+words+n > len(data) {
		return 0
	}
	total := 0.
	for i := range n {
		region := data.U16(6 + i*2)
		if region >= len(scalars) {
			return 0
		}
		var d int
		if i < words {
			d = int(int16(data.U16(p)))
			p += 2
		} else {
			d = int(int8(data[p]))
			p++
		}
		total += float64(d) * scalars[region]
	}
	return total
}
