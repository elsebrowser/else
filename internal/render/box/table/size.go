// Package table distributes space between table columns.
package table

import (
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/render/box/alignment"
	"github.com/elsebrowser/else/internal/render/box/coord"
	"golang.org/x/image/math/fixed"
)

type unit = fixed.Int26_6

// Column holds intrinsic widths and constraints for one table column.
type Column struct {
	Min, Max unit
	Percent  float64
	Extra    unit // on top of the percentage
	Fixed    bool
}

// Spread widens columns to fit a cell across all of them. Its smallest width
// is shared as the width of a table is, and the rest of what it would like
// goes to the columns with no width of their own if there are any.
func Spread(cols []Column, lo, hi unit) {
	for i, v := range Share(cols, lo) {
		cols[i].Min = max(cols[i].Min, v)
		cols[i].Max = max(cols[i].Max, cols[i].Min)
	}
	open := make([]*Column, 0, len(cols))
	for i := range cols {
		hi -= cols[i].Max
		if !cols[i].Fixed && cols[i].Percent == 0 {
			open = append(open, &cols[i])
		}
	}
	if len(open) == 0 {
		for i := range cols {
			open = append(open, &cols[i])
		}
	}
	weights := make([]float64, len(open))
	for i, t := range open {
		weights[i] = float64(t.Max)
	}
	for i, v := range alignment.Portions(max(0, hi), weights) {
		open[i].Max += v
	}
}

// Share chooses the column widths that fill a table. Columns grow from
// their smallest widths, first those with percentages, then those with fixed
// widths, then the rest to their content. Space beyond that goes to the
// columns nothing has been said about.
func Share(cols []Column, w unit) []unit {
	sizes := make([]float64, len(cols))
	total := 0.
	for i, t := range cols {
		sizes[i] = float64(t.Min)
		total += sizes[i]
	}
	for step := range 3 {
		next, sum := slices.Clone(sizes), 0.
		for i, t := range cols {
			switch {
			case step == 0 && t.Percent > 0:
				next[i] = max(float64(t.Min), float64(w)*t.Percent/100+float64(t.Extra))
			case step == 1 && t.Percent == 0 && t.Fixed, step == 2 && t.Percent == 0:
				next[i] = float64(t.Max)
			}
			sum += next[i]
		}
		if sum > float64(w) {
			if sum > total {
				part := max(0, float64(w)-total) / (sum - total)
				for i := range sizes {
					sizes[i] += (next[i] - sizes[i]) * part
				}
			}
			return alignment.Round(sizes)
		}
		sizes, total = next, sum
	}
	for step := range 5 {
		weights, sum := make([]float64, len(cols)), 0.
		for i, t := range cols {
			free := t.Percent == 0 && !t.Fixed
			switch {
			case step == 0 && free, step == 2 && t.Percent == 0:
				weights[i] = float64(t.Max)
			case step == 1 && free, step == 4:
				weights[i] = 1
			case step == 3:
				weights[i] = t.Percent
			}
			sum += weights[i]
		}
		if sum > 0 {
			for i := range sizes {
				sizes[i] += (float64(w) - total) * weights[i] / sum
			}
			break
		}
	}
	return alignment.Round(sizes)
}

// LimitPercentages allocates the available percentage in document order.
func LimitPercentages(out []Column) {
	left := 100.
	for i := range out {
		out[i].Percent = min(out[i].Percent, left)
		left -= out[i].Percent
	}

}

// Bounds returns intrinsic widths, optionally scaling to satisfy percentage columns.
func Bounds(cols []Column, scaled bool) (lo, hi unit) {
	whole, rest, left := 0., unit(0), 100.
	for _, t := range cols {
		lo, hi = lo+t.Min, hi+t.Max
		if scaled && t.Percent > 0 {
			whole = max(whole, float64(t.Max)*100/t.Percent)
			left -= t.Percent
		} else {
			rest += t.Max
		}
	}
	if left < 100 && rest > 0 {
		whole = max(whole, min(float64(coord.Unbounded), float64(rest)*100/max(left, .01)))
	}
	hi = max(hi, unit(math.Round(min(whole, float64(coord.Unbounded)))))
	return lo, hi
}
