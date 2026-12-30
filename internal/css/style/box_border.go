package style

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/box"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type Borders = box.Borders
type border = box.Border

// BorderColours returns the colours to paint. As in Chrome, borders in relief
// with no colour of their own are light grey, except on tables.
func (c *Computed) BorderColours(n *html.Node) [4]color.RGBA {
	table := c.Table || c.TableCell || n != nil && (n.DataAtom == atom.Table || n.DataAtom == atom.Td || n.DataAtom == atom.Th)
	out := c.Borders.Colours(c.Colour)
	for i, b := range c.Borders {
		switch b.Style {
		case "inset", "outset", "groove", "ridge":
			if !b.Explicit && !table {
				out[i] = color.RGBA{238, 238, 238, 255}
			}
		}
	}
	return out
}

// Logical edges after turning the declaration to horizontal left-to-right.
func physicalBorder(side string) string {
	for i, key := range []string{"block-start", "inline-end", "block-end", "inline-start"} {
		if side == key || strings.HasPrefix(side, key+"-") {
			return []string{"top", "right", "bottom", "left"}[i] + side[len(key):]
		}
	}
	return side
}

func (c *Computed) borderProperty(name, value string, root float64) {
	if name == "border" {
		c.BorderImage = nil
	}
	prop := strings.TrimPrefix(strings.TrimPrefix(name, "border"), "-")
	prop = physicalBorder(prop)
	// border-inline and border-block set both edges of an axis alike.
	for i, axis := range []string{"inline", "block"} {
		if prop == axis || strings.HasPrefix(prop, axis+"-") {
			for _, edge := range [][]string{{"left", "right"}, {"top", "bottom"}}[i] {
				c.borderProperty("border-"+edge+prop[len(axis):], value, root)
			}
			return
		}
	}
	side := -1
	for i, key := range []string{"top", "right", "bottom", "left"} {
		if prop == key || strings.HasPrefix(prop, key+"-") {
			side = i
			prop = strings.TrimPrefix(strings.TrimPrefix(prop, key), "-")
			break
		}
	}
	fields := syntax.SplitValues(value, false)
	if len(fields) == 0 || len(fields) > 4 || prop == "" && len(fields) > 3 || side >= 0 && prop != "" && len(fields) != 1 {
		return
	}
	next := c.Borders
	for i := range next {
		if side >= 0 && i != side {
			continue
		}
		if prop == "" && side < 0 && i > 0 {
			next[i] = next[0]
			continue
		}
		parts := fields
		b := &next[i]
		if prop == "" {
			*b = border{SpecifiedWidth: 3}
		} else {
			k := box.EdgeOrder[len(fields)-1][i]
			parts = fields[k : k+1]
		}
		seen := map[string]bool{}
		for _, v := range parts {
			var kind string
			switch v {
			case "solid", "none", "hidden", "double", "dashed", "dotted", "ridge", "outset", "groove", "inset":
				kind = "style"
				b.Style = v
			case "hairline", "thin", "medium", "thick":
				kind = "width"
				b.SpecifiedWidth = map[string]int{"hairline": 1, "thin": 1, "medium": 3, "thick": 5}[v]
			default:
				if d, ok := length(v, c.Size, root, c.viewport); ok && !d.Percent {
					kind = "width"
					// A line is a whole number of pixels wide: part of one is
					// dropped, but a thin line still shows.
					if b.SpecifiedWidth = int(math.Floor(max(0, min(16384, d.Evaluate(0))) + 1e-6)); b.SpecifiedWidth == 0 && d.Evaluate(0) > 0 {
						b.SpecifiedWidth = 1
					}
				} else if col, written, ok := colour.ParseWritten(v); ok || v == "currentcolor" {
					kind = "color"
					b.Colour, b.Written, b.Explicit = col, written, ok
				} else {
					return
				}
			}
			if prop != "" && prop != kind || seen[kind] {
				return
			}
			seen[kind] = true
		}
	}
	c.Borders = next
}

// tableRules returns the width of the border that a table's attribute asks for,
// and which lines it rules between its cells, if it says.
func tableRules(table *html.Node) (width int, rules string) {
	if _, ok := state.Attr(table, "border"); ok {
		width = 1
		if length, ok := cascade.CountAttr(table, "border"); ok && length >= 0 {
			width = min(length, 16384)
		}
	}
	rules, _ = state.Attr(table, "rules")
	switch rules = syntax.ASCIILower(rules); rules {
	case "none", "groups", "rows", "cols", "all":
		return width, rules
	}
	return width, ""
}

// tableBorders draws the lines around a table that its attributes ask for.
func (c *Computed) tableBorders(n *html.Node) {
	width, rules := tableRules(n)
	if rules != "" {
		c.CollapseBorders = true
		c.borderProperty("border", "0 hidden", 16)
	}
	if width > 0 {
		c.borderProperty("border", strconv.Itoa(width)+"px outset", 16)
	}
	if frame, ok := state.Attr(n, "frame"); ok {
		edges, known := map[string][4]bool{
			"void": {}, "above": {true}, "below": {2: true}, "hsides": {true, false, true},
			"lhs": {3: true}, "rhs": {1: true}, "vsides": {false, true, false, true},
			"box": {true, true, true, true}, "border": {true, true, true, true},
		}[syntax.ASCIILower(frame)]
		if known {
			for i, show := range edges {
				c.Borders[i].SpecifiedWidth = max(1, width)
				c.Borders[i].Style = "hidden"
				if show {
					c.Borders[i].Style = "outset"
				}
			}
		}
	}
	if _, frame := state.Attr(n, "frame"); width > 0 || !frame {
		c.borderProperty("border-color", "gray", 16)
	}
	c.tableBorderColour(n)
}

func (c *Computed) tableBorderColour(table *html.Node) {
	if v, ok := state.Attr(table, "bordercolor"); ok {
		c.borderProperty("border-color", strings.TrimSpace(v), 16)
	}
}

// HTML rules bypass the CSS cascade that normally maps logical sides.
func (c *Computed) tableRule(inline bool) {
	if inline != c.Sideways {
		c.borderProperty("border-inline", "1px solid", 16)
	} else {
		c.borderProperty("border-block", "1px solid", 16)
	}
}

func (c *Computed) groupBorders(n *html.Node) {
	table := tableOf(n)
	if table == nil {
		return
	}
	_, rules := tableRules(table)
	switch {
	case rules == "groups" && n.DataAtom == atom.Colgroup:
		c.tableRule(true)
	case rules == "rows" && n.DataAtom == atom.Tr, rules == "groups" && n.DataAtom != atom.Tr:
		c.tableRule(false)
	}
}

// tableOf returns the table element that a cell is in, or nil.
func tableOf(cell *html.Node) *html.Node {
	table := cell.Parent
	for table != nil && table.DataAtom != atom.Table {
		table = table.Parent
	}
	return table
}

// tableNumber reads a whole number of pixels from an attribute of a table.
func tableNumber(table *html.Node, name string, otherwise float64) float64 {
	if table == nil {
		return otherwise
	}
	v, _ := state.Attr(table, name)
	n, err := value.WholeNumber(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return otherwise
	}
	return float64(min(n, 16384))
}

// cellBorders draws the lines around a cell that the attributes of its table
// ask for.
func (c *Computed) cellBorders(table *html.Node) {
	if table == nil {
		return
	}
	switch width, rules := tableRules(table); rules {
	case "all":
		c.borderProperty("border", "1px solid", 16)
	case "cols":
		c.tableRule(true)
	case "", "groups":
		if width > 0 {
			c.borderProperty("border", "1px inset", 16)
		}
	}
	if width, rules := tableRules(table); width > 0 || rules == "all" {
		c.borderProperty("border-color", "gray", 16)
	}
	c.tableBorderColour(table)
}
