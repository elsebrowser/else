package grid

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// Subgrid is a template that takes its tracks from the grid around it. It can
// add names to their lines, one set each.
type Subgrid struct {
	before, repeated, after [][]string // repeated fills the lines that the others leave
}

// Lines returns the names given to the lines of n tracks.
func (s *Subgrid) Lines(n int) [][]string {
	out := slices.Clone(s.before)
	for len(s.repeated) > 0 && len(out)+len(s.repeated)+len(s.after) <= n+1 {
		out = append(out, s.repeated...)
	}
	out = append(out, s.after...)
	return append(out, make([][]string, max(0, n+1-len(out)))...)[:n+1]
}

// Span returns how many tracks the subgrid covers if it isn't told.
func (s *Subgrid) Span() int {
	return max(1, min(len(s.before)+len(s.after)-1, maxLine))
}

// ParseSubgrid reads the names after the keyword.
func ParseSubgrid(value string) (*Subgrid, bool) {
	s := &Subgrid{}
	to := &s.before
	add := func(sets [][]string, times int) {
		for range times {
			if len(*to) <= maxLine {
				*to = append(*to, sets...)
			}
		}
	}
	for value = strings.TrimSpace(value); value != ""; value = strings.TrimSpace(value) {
		if value[0] == '[' {
			names, rest, ok := strings.Cut(value[1:], "]")
			if !ok {
				return nil, false
			}
			add([][]string{strings.Fields(names)}, 1)
			value = rest
			continue
		}
		if len(value) < 7 || syntax.ASCIILower(value[:7]) != "repeat(" {
			return nil, false
		}
		body, rest, ok := strings.Cut(value[7:], ")")
		count, list, comma := strings.Cut(body, ",")
		if strings.Contains(list, "(") {
			return nil, false // a repeat can't be inside another
		}
		inner, valid := ParseSubgrid(list)
		if !ok || !comma || !valid || len(inner.before) == 0 || inner.repeated != nil {
			return nil, false
		}
		value = rest
		if count = strings.TrimSpace(count); syntax.ASCIILower(count) == "auto-fill" {
			if s.repeated != nil {
				return nil, false
			}
			s.repeated, to = inner.before, &s.after
			continue
		}
		n, err := cssvalue.WholeNumber(count)
		if err != nil || n < 1 {
			return nil, false
		}
		add(inner.before, min(n, maxLine+1))
	}
	return s, true
}

// WithAreas adds to the names of some lines those that areas give the lines
// at their edges. An area that is partly outside them is cut to fit.
func WithAreas(lines [][]string, areas map[string][2]int) [][]string {
	out, last := slices.Clone(lines), len(lines)-1
	for name, a := range areas {
		from, to := max(0, a[0]), min(a[1], last)
		if from < to {
			out[from], out[to] = append(slices.Clip(out[from]), name+"-start"), append(slices.Clip(out[to]), name+"-end")
		}
	}
	return out
}

// Extents returns the tracks that each area covers along one axis.
func Extents(areas map[string]Area, upright bool) map[string][2]int {
	if len(areas) == 0 {
		return nil
	}
	out := make(map[string][2]int, len(areas))
	for name, a := range areas {
		if out[name] = [2]int{a.X, a.X + a.Cols}; upright {
			out[name] = [2]int{a.Y, a.Y + a.Rows}
		}
	}
	return out
}
