package text

import (
	"iter"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/dom/document"
)

// RankedRows finds a rank and linked title in separate cells, optionally
// followed by a detail line aligned beneath the title. Ignore empty controls.
func RankedRows(page document.Page) iter.Seq2[document.Row, document.Row] {
	return func(yield func(document.Row, document.Row) bool) {
		for _, table := range page.Tables {
			for i, row := range table.Rows {
				if len(row.Cells) < 2 || row.BodyStart < 0 {
					continue
				}
				first := row.Cells[0].Blocks
				if len(first) != 1 || len(first[0].Links) != 0 {
					continue
				}
				digits, ok := strings.CutSuffix(first[0].Text, ".")
				if !ok {
					continue
				}
				if _, err := strconv.ParseUint(digits, 10, 32); err != nil {
					continue
				}
				if !linkedColumn(row.Cells[1:]) {
					continue
				}
				var detail document.Row
				if i+1 < len(table.Rows) {
					next := table.Rows[i+1]
					if len(next.Cells) >= 2 && next.BodyStart == row.BodyStart+2 && linkedColumn(next.Cells) {
						detail = next
					}
				}
				if !yield(row, detail) {
					return
				}
			}
		}
	}
}

// Only the last cell contains text. Leave multi-paragraph cells alone.
func linkedColumn(cells []document.Cell) bool {
	for _, c := range cells[:len(cells)-1] {
		if len(c.Blocks) != 0 {
			return false
		}
	}
	b := cells[len(cells)-1].Blocks
	return len(b) == 1 && len(b[0].Links) > 0 && !b[0].Preformatted && b[0].Heading == 0 && !strings.Contains(b[0].Text, "\n")
}
