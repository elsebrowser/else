package grid

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// TidyAreas writes each row of named areas with one space between its cells
// and one dot for an empty cell, or nothing if the rows are not valid.
func TidyAreas(v string) string {
	if v == "none" {
		return v
	}
	rows, _, _ := ParseAreas(v)
	return strings.Join(rows, " ")
}

// ParseAreas reads the rows of a grid-template-areas value, which must be the
// same length and name only rectangles.
func ParseAreas(v string) (rows []string, areas map[string]Area, ok bool) {
	areas = map[string]Area{}
	cols := 0
	for y := 0; v != ""; y++ {
		row, rest, quoted := syntax.Quoted(v)
		if y >= MaxTracks || !quoted {
			return nil, nil, false
		}
		v = strings.TrimSpace(rest)
		// A cell is a run of the characters a name can have, or a run of dots.
		var cells []string
		for i := 0; i < len(row); {
			at := i
			switch c := row[i]; {
			case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
				i++
				continue
			case c == '.':
				for i < len(row) && row[i] == '.' {
					i++
				}
				cells = append(cells, ".")
				continue
			}
			for i < len(row) && (row[i] == '-' || row[i] >= '0' && row[i] <= '9' || syntax.NameStart(row[i])) {
				i++
			}
			if i == at {
				return nil, nil, false
			}
			cells = append(cells, row[at:i])
		}
		if len(cells) == 0 || len(cells) > MaxTracks || y > 0 && len(cells) != cols {
			return nil, nil, false
		}
		cols = len(cells)
		rows = append(rows, syntax.StringText(strings.Join(cells, " ")))
		for x := 0; x < cols; {
			name := cells[x]
			end := x + 1
			for end < cols && cells[end] == name {
				end++
			}
			if name != "." {
				a, exists := areas[name]
				if !exists {
					a = Area{x, y, end - x, 0}
				}
				if a.X != x || a.Y+a.Rows != y || a.Cols != end-x {
					return nil, nil, false
				}
				a.Rows++
				areas[name] = a
			}
			x = end
		}
	}
	return rows, areas, len(rows) > 0
}
