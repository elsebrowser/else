package gridtrack

import (
	"github.com/elsebrowser/else/internal/render/box/alignment"
)

// BaselineTrack returns the row in which a claim shares its baseline.
func (c Claim) BaselineTrack() int {
	if c.Side == 2 {
		return c.At + c.Span - 1
	}
	return c.At
}

// Join adds a claim to those on the baselines of its row.
func (c Claim) Join(firsts, lasts []alignment.Baseline) {
	switch c.Side {
	case 1:
		firsts[c.BaselineTrack()].Join(c.Baseline, c.Max)
	case 2:
		lasts[c.BaselineTrack()].Join(c.Baseline, c.Max)
	}
}

// Push returns a claim with the room it needs to be on a shared baseline.
func (c Claim) Push(s alignment.Baseline) Claim {
	extra := unit(0)
	switch c.Side {
	case 1:
		extra = s.Rise - c.Baseline
	case 2:
		extra = s.Drop - (c.Max - c.Baseline)
	}
	c.Min, c.Max, c.Word, c.Edge = c.Min+extra, c.Max+extra, c.Word+extra, c.Edge+extra
	return c
}

// ShareBaselines adjusts claims sharing the same row and baseline side.
func ShareBaselines(claims []Claim) {
	type line struct{ index, side int }
	var groups map[line]alignment.Baseline
	for _, a := range claims {
		if a.Side == 0 {
			continue
		}
		if groups == nil {
			groups = make(map[line]alignment.Baseline)
		}
		key := line{a.BaselineTrack(), a.Side}
		g := groups[key]
		g.Join(a.Baseline, a.Max)
		groups[key] = g
	}
	if groups != nil {
		for i, a := range claims {
			if a.Side != 0 {
				claims[i] = a.Push(groups[line{a.BaselineTrack(), a.Side}])
			}
		}
	}
}
