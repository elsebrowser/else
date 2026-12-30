package text

import (
	"strings"
	"unicode"

	"github.com/elsebrowser/else/internal/dom/document"
	"golang.org/x/text/width"
)

// Terminal sanitizes page data before inserting any trusted ANSI sequences.
func Terminal(page document.Page, columns int, style bool) string {
	var refs references
	var parts []string
	heading := func(s string) string {
		if style {
			return "\033[1m" + s + "\033[0m"
		}
		return s
	}
	if page.Title != "" {
		parts = append(parts, heading(wrap(sanitize(page.Title, true), columns)))
	}
	tables := map[int]*document.Table{}
	for _, t := range page.Tables {
		if t.BodyEnd > t.BodyStart {
			tables[t.BodyStart] = t
		}
	}
	// Bound padding across the entire page, including many sparse tables.
	gridBudget := MaxOutputBytes
	for i := 0; i < len(page.Body); {
		if t := tables[i]; t != nil {
			if grid, ok := refs.grid(t, columns, gridBudget); ok {
				gridBudget -= len(grid)
				parts = append(parts, grid)
				i = t.BodyEnd
				continue
			}
		}
		b := page.Body[i]
		s := sanitize(refs.block(b), true)
		if b.HorizontalRule {
			s = "---"
		}
		if !b.Preformatted {
			s = wrap(s, columns)
		}
		if b.Heading > 0 {
			s = heading(s)
		}
		parts = append(parts, s)
		i++
	}
	if len(refs.lines) > 0 {
		parts = append(parts, wrap(strings.Join(refs.lines, "\n"), columns))
	}
	return strings.Join(parts, "\n\n")
}

// Keep the original block order for complex tables. Trial numbering is
// committed only when every row fits the terminal.
func (refs *references) grid(t *document.Table, columns, budget int) (string, bool) {
	trial := *refs
	var rows [][]string
	var widths []int
	count := 0
	for _, row := range t.Rows {
		if len(row.Cells) == 0 || (widths != nil && len(row.Cells) != len(widths)) {
			return "", false
		}
		if widths == nil {
			widths = make([]int, len(row.Cells))
		}
		cells := make([]string, len(widths))
		for i, c := range row.Cells {
			if len(c.Blocks) > 1 {
				return "", false
			}
			if len(c.Blocks) == 1 {
				count++
				cells[i] = sanitize(trial.block(c.Blocks[0]), true)
				if strings.Contains(cells[i], "\n") {
					return "", false
				}
				widths[i] = max(widths[i], cellsWide(cells[i]))
			}
		}
		rows = append(rows, cells)
	}
	total := 3 * (len(widths) - 1)
	for _, w := range widths {
		total += w
	}
	if count != t.BodyEnd-t.BodyStart || (columns > 0 && total > columns) || total > budget/max(1, len(rows)) {
		return "", false
	}
	var out strings.Builder
	for j, row := range rows {
		if j > 0 {
			out.WriteByte('\n')
		}
		for i, s := range row {
			out.WriteString(s)
			if i < len(row)-1 {
				out.WriteString(strings.Repeat(" ", widths[i]-cellsWide(s)) + " | ")
			}
		}
	}
	*refs = trial
	return out.String(), true
}

func cellWidth(r rune) int {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

func cellsWide(s string) int {
	n := 0
	for _, r := range s {
		n += cellWidth(r)
	}
	return n
}

func wrap(s string, columns int) string {
	if columns <= 0 {
		return s
	}
	var out strings.Builder
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			out.WriteByte('\n')
		}
		if cellsWide(line) <= columns {
			out.WriteString(line)
			continue
		}
		used := 0
		for _, word := range strings.Fields(line) {
			if used > 0 {
				if used+1+cellsWide(word) > columns {
					out.WriteByte('\n')
					used = 0
				} else {
					out.WriteByte(' ')
					used++
				}
			}
			for _, r := range word {
				w := cellWidth(r)
				if used > 0 && w > 0 && used+w > columns {
					out.WriteByte('\n')
					used = 0
				}
				out.WriteRune(r)
				used += w
			}
		}
	}
	return out.String()
}
