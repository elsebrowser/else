package grid

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// GridStyle holds the grid properties of a container or item.
type GridStyle struct {
	ColumnFlow            bool
	Areas                 map[string]Area
	Dense                 bool
	Lanes                 Lanes
	Columns, AutoColumns  []Track
	Rows, AutoRows        []Track
	SubColumns, SubRows   *Subgrid // in place of Columns or Rows
	ColumnsText, RowsText string   // the track lists as written, with their lengths worked out
	GridColumn, GridRow   Range
}

// Lanes is how a grid-lanes container packs its items, which are placed in the
// tracks of one axis and stacked along the other.
type Lanes struct {
	On                        bool // from display
	Row, Column               bool // which axis has the tracks, or neither for normal
	FillReverse, TrackReverse bool
	Dense, InOrder            bool
	Tolerance                 cssvalue.Length // how much further along a track can be and still tie
}

// RowLanes reports whether the tracks of a grid-lanes container are rows. It
// follows the template if it isn't told.
func (c *GridStyle) RowLanes() bool {
	return c.Lanes.Row || !c.Lanes.Column && len(c.Columns) == 0 && c.SubColumns == nil && (len(c.Rows) > 0 || c.SubRows != nil)
}

func (c *GridStyle) lanes(name, value string, em, root float64, viewport int, standardValue func(string, string) (string, bool, bool)) {
	text, ok, _ := standardValue(name, value)
	if value == "initial" || value == "unset" {
		text, ok = "normal", true
	}
	if !ok {
		return
	}
	l := &c.Lanes
	switch name {
	case "grid-lanes-direction":
		l.Row, l.Column = strings.HasPrefix(text, "row"), strings.HasPrefix(text, "column")
		l.FillReverse, l.TrackReverse = strings.Contains(text, "fill-reverse"), strings.Contains(text, "track-reverse")
	case "grid-lanes-pack":
		l.Dense = text == "dense"
	case "fit-tolerance":
		l.InOrder, l.Tolerance = text == "infinite", cssvalue.Length{}
		if v, ok := cssvalue.ParseLength(text, em, root, viewport); ok {
			l.Tolerance = v
		}
	}
}

// FoldKeywords lowers the keywords of a grid property and leaves the names of
// its lines and areas as they were written.
func FoldKeywords(name, raw string) string {
	switch name {
	case "grid-row", "grid-column", "grid-area", "grid-row-start", "grid-row-end", "grid-column-start", "grid-column-end":
		words := strings.Fields(raw)
		for i, word := range words {
			if lower := syntax.ASCIILower(word); lower == "span" || lower == "auto" || lower == "/" {
				words[i] = lower
			}
		}
		return strings.Join(words, " ")
	}
	out := []byte(raw)
	var quote byte
	named := 0
	for i, ch := range out {
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '[':
			named++
		case ch == ']':
			named = max(0, named-1)
		case named == 0 && ch >= 'A' && ch <= 'Z':
			out[i] = ch + 'a' - 'A'
		}
	}
	return string(out)
}

// Apply handles one grid property and reports whether it recognized the name.
func (c *GridStyle) Apply(name, value string, em, root float64, viewport int, standardValue func(string, string) (string, bool, bool)) bool {
	switch name {
	case "grid-template-areas":
		c.areas(value)
	case "grid-area":
		c.area(value)
	case "grid-auto-flow":
		switch value {
		case "row", "column", "dense", "row dense", "dense row", "column dense", "dense column":
			c.Dense = strings.Contains(value, "dense")
			c.ColumnFlow = strings.Contains(value, "column")
		}
	case "grid-lanes-direction", "grid-lanes-pack", "fit-tolerance":
		c.lanes(name, value, em, root, viewport, standardValue)
	case "grid-row-start", "grid-row-end", "grid-column-start", "grid-column-end":
		target := &c.GridRow
		if strings.HasPrefix(name, "grid-column") {
			target = &c.GridColumn
		}
		target.SetLine(value, strings.HasSuffix(name, "start"))
	case "grid-column":
		c.GridColumn.Parse(value)
	case "grid-row":
		c.GridRow.Parse(value)
	case "grid-template-rows", "grid-auto-rows", "grid-template-columns", "grid-auto-columns":
		c.tracks(name, value, em, root, viewport)
	default:
		return false
	}
	return true
}

// Copy applies a CSS-wide keyword from the selected source style.
func (c *GridStyle) Copy(name string, from *GridStyle) bool {
	switch name {
	case "grid-template-columns":
		c.Columns, c.SubColumns, c.ColumnsText = from.Columns, from.SubColumns, from.ColumnsText
	case "grid-template-rows":
		c.Rows, c.SubRows, c.RowsText = from.Rows, from.SubRows, from.RowsText
	case "grid-template-areas":
		c.Areas = from.Areas
	case "grid-auto-columns":
		c.AutoColumns = from.AutoColumns
	case "grid-auto-rows":
		c.AutoRows = from.AutoRows
	case "grid-auto-flow":
		c.ColumnFlow, c.Dense = from.ColumnFlow, from.Dense
	case "grid-lanes-direction":
		c.Lanes.Row, c.Lanes.Column = from.Lanes.Row, from.Lanes.Column
		c.Lanes.FillReverse, c.Lanes.TrackReverse = from.Lanes.FillReverse, from.Lanes.TrackReverse
	case "grid-lanes-pack":
		c.Lanes.Dense = from.Lanes.Dense
	case "fit-tolerance":
		c.Lanes.Tolerance, c.Lanes.InOrder = from.Lanes.Tolerance, from.Lanes.InOrder
	case "grid-column":
		c.GridColumn = from.GridColumn
	case "grid-row":
		c.GridRow = from.GridRow
	case "grid-area":
		c.GridColumn, c.GridRow = from.GridColumn, from.GridRow
	case "grid-column-start":
		c.GridColumn.Start = from.GridColumn.Start
	case "grid-column-end":
		c.GridColumn.End = from.GridColumn.End
	case "grid-row-start":
		c.GridRow.Start = from.GridRow.Start
	case "grid-row-end":
		c.GridRow.End = from.GridRow.End
	default:
		return false
	}
	return true
}

// Parse bounded row and column track lists.
func (c *GridStyle) tracks(name, value string, em, root float64, viewport int) {
	dst, sub := &c.Columns, &c.SubColumns
	if name == "grid-template-rows" {
		dst, sub = &c.Rows, &c.SubRows
	} else if name == "grid-auto-rows" {
		dst = &c.AutoRows
	} else if name == "grid-auto-columns" {
		dst = &c.AutoColumns
	}
	text := &c.ColumnsText
	if name == "grid-template-rows" {
		text = &c.RowsText
	}
	explicit := !strings.HasPrefix(name, "grid-auto-")
	if value == "none" {
		if explicit {
			*dst, *sub, *text = nil, nil, ""
		}
		return
	}
	if explicit {
		if names, ok := strings.CutPrefix(value, "subgrid"); ok {
			if s, ok := ParseSubgrid(names); ok {
				*dst, *sub, *text = nil, s, strings.Join(strings.Fields(value), " ")
			}
			return
		}
	}

	if tracks, written := ParseTracks(value, explicit, em, root, viewport); len(tracks) > 0 {
		*dst = tracks
		if explicit {
			*sub, *text = nil, written
		}
	}
}

func (c *GridStyle) areas(v string) {
	if v == "none" {
		c.Areas = nil
		return
	}
	if rows, areas, ok := ParseAreas(v); ok {
		// The whole template is kept under a name no area can have, as cells
		// without a name make tracks too.
		areas["."] = Area{Cols: len(strings.Fields(rows[0])), Rows: len(rows)}
		c.Areas = areas
	}
}

func (c *GridStyle) area(value string) {
	if l, ok := ParseLines(value, 4); ok {
		c.GridRow, c.GridColumn = Range{Start: l[0], End: l[2]}, Range{Start: l[1], End: l[3]}
	}
}
