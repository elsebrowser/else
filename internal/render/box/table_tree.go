package box

import (
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box/gridtrack"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// part returns the table role from CSS, falling back to the HTML element.
func part(n *html.Node, c *styles.Computed) Part {
	switch {
	case c.Table:
		return ""
	case c.TablePart == "header" || c.TablePart == "footer":
		return TableGroup
	case c.TablePart != "":
		return Part(c.TablePart)
	case c.TableCell:
		return TableCell
	case c.TableCaption:
		return TableCaption
	case c.DisplaySet:
		return ""
	}
	switch n.DataAtom {
	case atom.Caption:
		return TableCaption
	case atom.Thead, atom.Tbody, atom.Tfoot:
		return TableGroup
	case atom.Tr:
		return TableRow
	case atom.Td, atom.Th:
		return TableCell
	case atom.Col, atom.Colgroup:
		return TableColumn
	}
	return ""
}

// parts returns the children of a table, row group or row. Anything that
// cannot go there directly is wrapped in the row or cell that is missing.
func (g *generator) parts(b *Box, kids []*Box) []*Box {
	missing := TableRow
	if b.Part == TableRow {
		missing = TableCell
	}
	return g.wrap(b, kids, missing, func(k *Box) bool {
		return k.Part == missing || b.Format == Table && k.Part != "" && k.Part != TableCell
	})
}

// orphans puts an anonymous table around table parts that are not in one.
func (g *generator) orphans(b *Box, kids []*Box) []*Box {
	stray := func(k *Box) bool { return k.Part != "" }
	if !slices.ContainsFunc(kids, stray) {
		return kids
	}
	return g.wrap(b, kids, "", func(k *Box) bool { return !stray(k) && !blank(k) })
}

// wrap puts anonymous boxes of the given part around each run of children
// that are not kept. No part makes a table.
func (g *generator) wrap(b *Box, kids []*Box, part Part, keep func(*Box) bool) []*Box {
	var out, run []*Box
	// Space between the parts of a table never shows, even where it is kept.
	blank := func(k *Box) bool { return blank(k) || part != "" && k.Kind == Text && collapses(k.Text) }
	flush := func() {
		if first := slices.IndexFunc(run, func(k *Box) bool { return !blank(k) }); first >= 0 {
			var after []*Box
			if part == "" {
				// The space around a table's parts stays outside it.
				last := len(run)
				for blank(run[last-1]) {
					last--
				}
				out = append(out, run[:first]...)
				run, after = run[first:last:last], run[last:]
			}
			anon := &Box{Part: part, Children: run, Style: unnamed(b)}
			if part == "" {
				anon.Format = Table
				if b.Kind == Inline {
					anon.Kind, anon.Style.Display = Atomic, styles.InlineBlock
				}
			}
			g.arrange(anon)
			out = append(append(out, anon), after...)
		} else if part == "" {
			out = append(out, run...)
		}
		run = nil
	}
	for _, k := range kids {
		if k.Kind == Placeholder {
			out = append(out, k)
			continue
		}
		if keep(k) {
			flush()
			out = append(out, k)
			continue
		}
		run = append(run, k)
	}
	flush()
	return out
}

// span is the run of columns that a col or colgroup element stands for.
type span struct {
	box      *Box
	first, n int
}

// tableGrid is where a table's cells go.
type tableGrid struct {
	lines  []int // original row boundaries when measuring runs of identical rows
	rows   []*Box
	cells  []cell
	widths []styles.Length // of each column, from its col element
	spans  []span          // of the col and colgroup elements, a group after its columns
	gap    [2]unit         // border spacing, across and down
}

func (g *tableGrid) collapsed() bool {
	return slices.ContainsFunc(g.rows, func(k *Box) bool { return k.Style.Collapsed })
}

// tabulate gives every cell of a table its place, then settles the styles
// that depend on the table: spacing and shared borders.
func (b *Box) tabulate(repeats map[*html.Node]int) {
	g := &tableGrid{}
	b.grid = g
	c := b.Style
	if !c.CollapseBorders {
		g.gap = [2]unit{resolve(c.BorderSpacing[0], 0), resolve(c.BorderSpacing[1], 0)}
	}
	// The first header goes first and the first footer last, wherever they
	// were written.
	var header, footer *Box
	for _, k := range b.Children {
		if k.Part != TableGroup || k.Node == nil {
			continue
		}
		role := k.Style.TablePart
		if !k.Style.DisplaySet {
			role = map[atom.Atom]string{atom.Thead: "header", atom.Tfoot: "footer"}[k.Node.DataAtom]
		}
		if role == "header" && header == nil {
			header = k
		} else if role == "footer" && footer == nil {
			footer = k
		}
	}
	order := func(k *Box) int {
		switch k {
		case header:
			return -1
		case footer:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(b.Children, func(x, y *Box) int { return order(x) - order(y) })
	var taken []int // the row each column is free again from
	add := func(rows []*Box) {
		first, end := len(g.rows), len(g.rows)+len(rows)
		if len(repeats) != 0 {
			if g.lines == nil {
				g.lines = []int{0}
			}
			for _, row := range rows {
				g.lines = append(g.lines, g.lines[len(g.lines)-1]+max(1, repeats[row.Node]))
			}
		}
		for r, row := range rows {
			at := 0
			for _, k := range row.Children {
				for at < len(taken) && taken[at] > first+r {
					at++
				}
				span := columnSpan(k.Node, "colspan")
				down := 1
				if g.lines == nil {
					down = rowSpan(k.Node, end-first-r)
				} else if repeats[row.Node] == 0 {
					// Runs end at every span boundary, so neither the
					// column assignments nor the HTML span limit changes.
					y := first + r
					stop := g.lines[y] + rowSpan(k.Node, g.lines[end]-g.lines[y])
					down, _ = slices.BinarySearch(g.lines[y:end+1], stop)
				}
				for len(taken) < at+span {
					taken = append(taken, 0)
				}
				for i := at; i < at+span; i++ {
					taken[i] = first + r + down
				}
				g.cells = append(g.cells, cell{box: k, Cell: gridtrack.Cell{X: at, Y: first + r, Cols: span, Rows: down}})
				at += span
			}
			g.rows = append(g.rows, row)
		}
	}
	// Consecutive rows without an explicit row group share one
	// rowspan boundary, including in XML where no tbody is inserted.
	for i := 0; i < len(b.Children); {
		k := b.Children[i]
		i++
		switch k.Part {
		case TableRow:
			first := i - 1
			for i < len(b.Children) && b.Children[i].Part == TableRow {
				i++
			}
			add(b.Children[first:i])
		case TableGroup:
			// A collapsed group removes even explicitly visible rows.
			if k.Style.Collapsed {
				for _, row := range k.Children {
					row.Style.Collapsed = true
				}
			}
			add(k.Children)
		}
	}
	g.widths = make([]styles.Length, len(taken))
	b.columnWidths()
	if !b.fixedLayout() {
		g.mergeColumns()
	}
	for _, i := range g.cells {
		i.box.Style.Margin = [4]styles.Length{}
	}
	if c.CollapseBorders {
		b.collapseBorders()
	}
}

// mergeColumns coalesces anonymous tracks when no cell starts or
// ends between them. Explicit columns keep their own spacing.
func (g *tableGrid) mergeColumns() {
	if !slices.ContainsFunc(g.cells, func(c cell) bool { return c.Cols > 1 }) {
		return
	}
	lines := make([]int, len(g.widths)+1)
	for _, s := range g.spans {
		for i := s.first; i < s.first+s.n; i++ {
			lines[i+1] = 1
		}
	}
	for _, c := range g.cells {
		lines[c.X] = 1
		lines[c.X+c.Cols] = 1
	}
	lines[0] = 0
	for i := 1; i < len(lines); i++ {
		lines[i] += lines[i-1]
	}
	for i := range g.cells {
		c := &g.cells[i]
		c.X, c.Cols = lines[c.X], lines[c.X+c.Cols]-lines[c.X]
	}
	g.widths = g.widths[:lines[len(lines)-1]]
}

// columnWidths reads the widths that column elements give the columns.
func (b *Box) columnWidths() {
	g := b.grid
	g.spans = nil
	clear(g.widths)
	at, left := 0, 100. // the percentages of a table's columns stop at 100
	var columns func(k *Box)
	columns = func(k *Box) {
		first := at
		defer func() { g.spans = append(g.spans, span{k, first, at - first}) }()
		for _, x := range k.Children {
			columns(x)
		}
		if len(k.Children) > 0 {
			return
		}
		w, c := k.width(), k.Style
		if automatic(w) && k.Parent != nil && k.Parent.Part == TableColumn {
			w = k.Parent.width()
		}
		if definite(w) && definite(c.MaxWidth) && resolve(w, 0) > resolve(c.MaxWidth, 0) {
			w = c.MaxWidth
		}
		if definite(c.MinWidth) && !w.Percent && resolve(c.MinWidth, 0) > resolve(w, 0) {
			w = c.MinWidth
		}
		for range columnSpan(k.Node, "span") {
			percent := 0.
			if w.Percent {
				percent = max(0, min(left, w.Value))
				left -= percent
			}
			if at == len(g.widths) {
				// Fixed layout keeps explicit columns. Auto layout only
				// keeps trailing columns with a positive width.
				if len(g.rows) == 0 || !b.fixedLayout() && percent == 0 && (!definite(w) || resolve(w, 0) <= 0) {
					break
				}
				g.widths = append(g.widths, w)
			} else {
				g.widths[at] = w
			}
			at++
		}
	}
	for _, k := range b.Children {
		if k.Part == TableColumn {
			columns(k)
		}
	}
}

func columnSpan(n *html.Node, key string) int {
	return min(1000, max(1, number(n, key, 1)))
}

const maxRowSpan = 65534

// A zero rowspan reaches the end of the row group, even when it has
// more rows than an explicit span can cover.
func rowSpan(n *html.Node, remaining int) int {
	rows := number(n, "rowspan", 1)
	if rows == 0 {
		return remaining
	}
	return min(rows, maxRowSpan, remaining)
}

func number(n *html.Node, key string, otherwise int) int {
	if n == nil {
		return otherwise
	}
	v, ok := state.Attr(n, key)
	if !ok {
		return otherwise
	}
	x, err := value.WholeNumber(strings.TrimSpace(v))
	if err != nil || x < 0 {
		return otherwise
	}
	return x
}

// width returns a box's width from its style or its width attribute.
func (b *Box) width() styles.Length {
	if b.Style.Width.Set || b.Style.Width.Keyword != 0 || b.Node == nil {
		return b.Style.Width
	}
	v, _ := state.Attr(b.Node, "width")
	x, u, ok := value.Dimension(strings.TrimSpace(v))
	return styles.Length{Set: ok && (u == "" || u == "%") && x > 0, Value: x, Percent: u == "%"}
}
