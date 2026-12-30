package box

import (
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
)

// textEdge is how far above and below its baseline text-box-edge puts the
// edges of text.
func (e *engine) textEdge(s *styles.Inherited) extent {
	size := e.glyphs(s)
	switch s.TextEdge[0] {
	case "ideographic", "ideographic-ink":
		tag := "idtp"
		if s.TextEdge[0] == "ideographic-ink" {
			tag = "icft"
		}
		if y, ok := s.LineStyle().BaselinePosition(tag, s.Sideways); ok {
			size.rise = units(y)
		}
	case "cap":
		size.rise = e.faces.CapHeight(s.Style)
	case "ex":
		size.rise = units(e.faces.XHeight(s.Style))
	}
	switch s.TextEdge[1] {
	case "ideographic", "ideographic-ink":
		tag := "ideo"
		if s.TextEdge[1] == "ideographic-ink" {
			tag = "icfb"
		}
		if y, ok := s.LineStyle().BaselinePosition(tag, s.Sideways); ok {
			size.drop = units(-y)
		}
	case "alphabetic":
		y, _ := s.LineStyle().BaselinePosition("romn", s.Sideways)
		size.drop = -units(y)
	}
	return size
}

// lineTrim measures the removable space on the block-start and
// block-end sides before vertical lines are turned into physical coordinates.
func (e *engine) lineTrim(b *Box, lines []Line) (before, after unit) {
	return e.trimEdges(b, lines, b.trims(false), b.trims(true))
}

func (e *engine) trimEdges(b *Box, lines []Line, start, end bool) (before, after unit) {
	if !start && !end {
		return
	}
	for len(lines) > 0 && lines[len(lines)-1].Empty {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return
	}
	first, last := lines[0], lines[len(lines)-1]
	normal := &b.Style.Inherited
	leading := normal
	if b.Style.FirstLine != nil && b.first() {
		leading = &b.Style.FirstLine.Inherited
	}
	if start {
		edge := e.textEdge(leading)
		before = first.Ascent - edge.rise
		if normal.Sideways && !normal.VerticalRL && !normal.BottomUp {
			before = first.Height - first.Ascent - edge.drop
		}
	}
	if end {
		if len(lines) == 1 {
			normal = leading
		}
		edge := e.textEdge(normal)
		after = last.Height - last.Ascent - edge.drop
		if normal.Sideways && !normal.VerticalRL && !normal.BottomUp {
			after = last.Ascent - edge.rise
		}
	}
	return
}

func (e *engine) trimLines(f *Fragment, tall, lift unit, fs *floats) unit {
	before, after := e.lineTrim(f.Box, f.Lines)
	if lift > 0 && f.Box.trims(false) {
		before += lift
	}
	// Move the float exclusions along with their boxes. Floats placed
	// after the last break follow the shortened block end as well.
	if before != 0 || after != 0 {
		for i, k := range f.Children {
			by := before
			if k.Pos.Y-k.Margin[0] >= tall {
				by += after
			}
			k.Pos.Y -= by
			entry := &fs.list[len(fs.list)-len(f.Children)+i]
			entry.rect = entry.rect.Sub(pt(0, by))
		}
	}
	if before != 0 {
		f.moveDown(-before)
	}
	return max(0, tall-before-after)
}

// trims reports whether the first or last line in a block is trimmed, by the
// block itself or by one around it that starts or ends with the same line.
func (b *Box) trims(end bool) bool {
	for ; b != nil; b = b.Parent {
		if b.Style.TrimStart && !end || b.Style.TrimEnd && end {
			return true
		}
		if b.Parent == nil || b.Parent.Format != Flow || b.Parent.outer(end) != b {
			return false
		}
		side := 0
		if end {
			side = 2
		}
		if b.Style.Sideways {
			side = 3
			if b.Style.VerticalRL != end {
				side = 1
			}
		}
		if b.Style.Borders[side].Width() > 0 || b.Style.Padding[side].Evaluate(1) > 0 || b.Kind == Atomic || floated(b) {
			return false
		}
	}
	return false
}

// outer is the first or last child of a block that is in its flow.
func (b *Box) outer(last bool) *Box {
	for i := range b.Children {
		if last {
			i = len(b.Children) - 1 - i
		}
		if k := b.Children[i]; k.Kind != Placeholder && !floated(k) {
			if k.Node == nil && k.Format == Lines && !slices.ContainsFunc(k.Children, func(c *Box) bool { return !blank(c) && !c.splitPlace }) {
				continue
			}
			return k
		}
	}
	return nil
}

// moveDown moves what is in a block.
func (f *Fragment) moveDown(by unit) {
	for i := range f.Lines {
		f.Lines[i].Top += by
	}
	for i := range f.Inlines {
		f.Inlines[i].Rect = f.Inlines[i].Rect.Add(pt(0, by))
	}
	for i := range f.Pending {
		f.Pending[i].at.Y += by
	}
}

func (e *engine) columnEdges(f *Fragment) {
	// A multicolumn box trims each column. A descendant only
	// repeats its own trim when it clones its decorations.
	startOpen, endOpen := true, true
	var child *Box
	for b := f.Box; b != nil; child, b = b, b.Parent {
		if b.columned() && child != nil && (b.Style.TrimStart || b.Style.TrimEnd) {
			// A spanner separates column rows. Only the outer rows
			// touch the corresponding edges of the multicolumn box.
			seen := false
			for _, k := range b.Children {
				if k == child {
					seen = true
				} else if k.spans() {
					if seen {
						endOpen = false
					} else {
						startOpen = false
					}
				}
			}
		}
		if b.columned() || b.Style.Cloned {
			start, end := e.trimEdges(f.Box, f.Lines, startOpen && b.Style.TrimStart, endOpen && b.Style.TrimEnd)
			f.columnTrim = extent{start, end}
			if b.columned() || start != 0 || end != 0 {
				break
			}
		}
		startOpen = startOpen && !b.Style.TrimStart
		endOpen = endOpen && !b.Style.TrimEnd
		if !startOpen && !endOpen || b.Parent == nil || b.Parent.Format != Flow || floated(b) || b.Kind == Atomic {
			break
		}
	}
}
