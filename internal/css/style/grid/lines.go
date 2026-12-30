package grid

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/lib/resource"
)

// Line is one side of an item in a grid: a line by number, by name or by
// both, or how far the item spans from its other side. It is empty for auto.
type Line struct {
	N    int // zero for a name alone
	Name string
	Span bool
}

// Range is where an item is on one axis.
type Range struct{ Start, End Line }

// Area stores the rectangular extent of a named area in track coordinates.
type Area struct{ X, Y, Cols, Rows int }

// MaxTracks is the most explicit tracks a grid can have along one axis.
const MaxTracks = resource.MaxGridTracks

// Lines and spans further out than this are brought in.
const maxLine = MaxTracks

func gridLine(v string) (l Line, ok bool) {
	fields, ok := syntax.Tokens(v)
	if !ok {
		return l, false
	}
	if len(fields) == 1 && fields[0].Folded == "auto" {
		return l, true
	}
	counted := false
	for _, f := range fields {
		if f.Folded == "span" {
			if l.Span {
				return l, false
			}
			l.Span = true
		} else if n, err := value.WholeNumber(f.Text); err == nil {
			if counted {
				return l, false
			}
			l.N, counted = max(-maxLine-1, min(n, maxLine+1)), true
		} else if id, rest := syntax.Identifier(f.Text); id == "" || rest != "" || l.Name != "" || f.Function {
			return l, false
		} else {
			l.Name = id
		}
	}
	return l, (l.N != 0 || l.Name != "") && !(counted && l.N == 0) && !(l.Span && l.N < 0)
}

// WholeSpans makes one of each span that was worked out as less than one.
func WholeSpans(v string) string {
	fields := strings.Fields(v)
	for i, f := range fields {
		if n, err := value.WholeNumber(f); err == nil && n < 1 && (i > 0 && syntax.ASCIILower(fields[i-1]) == "span" || i+1 < len(fields) && syntax.ASCIILower(fields[i+1]) == "span") {
			fields[i] = "1"
		}
	}
	return strings.Join(fields, " ")
}

// LineText writes a line as its computed value, with a name as CSSOM writes
// an identifier.
func LineText(v string) string {
	t, ok := syntax.Tokens(v)
	if !ok {
		return v
	}
	out := make([]string, len(t))
	for i, f := range t {
		out[i] = f.Text
		if _, err := value.WholeNumber(f.Text); err != nil {
			if id, rest := syntax.Identifier(f.Text); id != "" && rest == "" {
				out[i] = syntax.IdentText(id)
			}
		}
	}
	return strings.Join(out, " ")
}

func (g *Range) SetLine(v string, start bool) {
	l, ok := gridLine(v)
	if !ok {
		return
	}
	if start {
		g.Start = l
	} else {
		g.End = l
	}
}

// ParseLines reads several lines. One left out is as the line it is opposite
// when that is a name alone, and otherwise automatic.
func ParseLines(value string, count int) ([]Line, bool) {
	parts := strings.Split(value, "/")
	if len(parts) > count {
		return nil, false
	}
	out := make([]Line, count)
	for i := range out {
		if i < len(parts) {
			l, ok := gridLine(parts[i])
			if !ok {
				return nil, false
			}
			out[i] = l
		} else if from := out[max(i-2, 0)]; from.N == 0 && !from.Span {
			out[i] = from
		}
	}
	return out, true
}

func (g *Range) Parse(value string) {
	if l, ok := ParseLines(value, 2); ok {
		*g = Range{l[0], l[1]}
	}
}

// LineNames returns the names that a template gives each line of its tracks.
func LineNames(tracks []Track) [][]string {
	names := make([][]string, len(tracks)+1)
	for i, t := range tracks {
		names[i] = append(names[i], strings.Fields(t.Lead+" "+t.Before)...)
		names[i+1] = append(names[i+1], strings.Fields(t.After+" "+t.Trail)...)
	}
	return names
}

// find returns the line that has a name for the nth time, counted from the end
// if n is negative. All the lines beyond the explicit ones have every name.
func find(names [][]string, name string, n int) int {
	step, at := 1, 0
	if n < 0 {
		step, at, n = -1, len(names)+1, -n
	}
	for n > 0 {
		at += step
		if at < 1 || at > len(names) || slices.Contains(names[at-1], name) {
			n--
		}
	}
	return at
}

// Lines returns the numbers of the lines that a range names, given the names
// of the explicit ones. The first is 1, and those before it are zero and
// below. A side that is automatic is reported as not set.
func (g Range) Lines(names [][]string) (start, end int, hasStart, hasEnd bool) {
	line := func(l Line, suffix string) (int, bool) {
		switch {
		case l.Span || l == Line{}:
			return 0, false
		case l.Name != "" && l.N == 0:
			// The edge of an area is preferred to a line of the same name.
			for i, on := range names {
				if slices.Contains(on, l.Name+suffix) {
					return i + 1, true
				}
			}
			return find(names, l.Name, 1), true
		case l.Name != "":
			return find(names, l.Name, l.N), true
		case l.N < 0:
			return len(names) + 1 + l.N, true
		}
		return l.N, true
	}
	start, hasStart = line(g.Start, "-start")
	end, hasEnd = line(g.End, "-end")
	// away is the line a span reaches from another.
	away := func(l Line, from, step int) int {
		n := max(1, l.N)
		if l.Name == "" {
			return from + step*n
		}
		for n > 0 {
			from += step
			// Only the lines beyond the last one it could reach have the name.
			if step < 0 && from < 1 || step > 0 && from > len(names) || from >= 1 && from <= len(names) && slices.Contains(names[from-1], l.Name) {
				n--
			}
		}
		return from
	}
	switch {
	case hasStart && hasEnd && start > end:
		start, end = end, start
	case hasStart && hasEnd && start == end:
		end++ // it covers one track
	case hasStart && g.End.Span:
		end, hasEnd = away(g.End, start, 1), true
	case hasEnd && g.Start.Span:
		start, hasStart = away(g.Start, end, -1), true
	}
	return start, end, hasStart, hasEnd
}

// On returns the first track that a range covers, from zero, and how many. The
// track can be below zero. It is false when the item is to be placed
// automatically. One that doesn't say how many it spans has the span given.
func (g Range) On(names [][]string, span int) (at, n int, placed bool) {
	start, end, hasStart, hasEnd := g.Lines(names)
	switch {
	case !hasStart && !hasEnd:
		for _, l := range []Line{g.Start, g.End} {
			if l.Span {
				if l.Name != "" {
					return 0, 1, false
				}
				return 0, min(l.N, maxLine), false
			}
		}
		return 0, span, false
	case !hasEnd:
		end = start + span
	case !hasStart:
		start = end - span
	}
	start = max(-maxLine, min(start, maxLine))
	end = max(start+1, min(end, maxLine+1))
	return start - 1, end - start, true
}
