package graphics

import (
	"fmt"
	"html"
	"image"
	"maps"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	xhtml "golang.org/x/net/html"
)

// marginBoxes uses the normal layout engine for the sixteen generated boxes.
// Opposite edges have opposite cross-axis defaults. The three boxes along an
// edge share its variable dimension, while each corner has two fixed axes.
func (s sheetBox) marginBoxes(buf *strings.Builder) {
	if len(s.boxes) == 0 {
		return
	}
	fmt.Fprintf(buf, `<div style="%s">`, html.EscapeString(s.inherited))
	edge := func(area image.Rectangle, side string, corner bool) {
		if area.Empty() {
			return
		}
		vertical := side == "left" || side == "right"
		axis, dimension, cross := "row", "width", "height"
		names := []string{"left", "center", "right"}
		if vertical {
			axis, dimension, cross = "column", "height", "width"
			names = []string{"top", "middle", "bottom"}
		}
		// Margin boxes paint clockwise starting in the top left.
		reverse := side == "bottom" || side == "left"
		if reverse {
			axis += "-reverse"
		}
		if corner {
			names = []string{""}
		}
		fmt.Fprintf(buf, `<div style="position:absolute;left:%dpx;top:%dpx;width:%dpx;height:%dpx;display:flex;flex-direction:%s;justify-content:space-between">`, area.Min.X, area.Min.Y, area.Dx(), area.Dy(), axis)
		for ordinal := range names {
			i := ordinal
			if reverse {
				i = len(names) - 1 - i
			}
			suffix := names[i]
			name := side
			if suffix != "" {
				name += "-" + suffix
			}
			align, valign := "center", "middle"
			if !vertical && !corner {
				align = suffix
			}
			if vertical && suffix != "middle" {
				valign = suffix
			}
			if corner {
				if strings.Contains(side, "-left-") {
					align = "right"
				} else {
					align = "left"
				}
			}
			var content, style, reset, increment, set string
			if s.writingMode != "" {
				style = "writing-mode:" + s.writingMode + ";"
			}
			fixed, sized := false, false
			for _, d := range parser.Declarations(s.boxes["@"+name]) {
				switch d.Name {
				case "counter-reset":
					reset = d.Value
				case "counter-increment":
					increment = d.Value
				case "counter-set":
					set = d.Value
				case "content":
					content = d.Value
				case "vertical-align":
					if d.Value == "top" || d.Value == "middle" || d.Value == "bottom" {
						valign = d.Value
					}
				case "text-align":
					align = d.Value
				case "float", "position", "display", "columns", "column-rule", "rotate", "scale", "translate", "transform", "overflow", "inset", "left", "top", "right", "bottom":
					continue
				default:
					if d.Name == dimension {
						fixed = d.Value != "auto"
					}
					if d.Name == cross {
						sized = d.Value != "auto"
					}
					style += d.Name + ":" + d.Value + ";"
				}
			}
			if content == "" || content == "normal" || content == "none" {
				continue
			}
			if reset == "inherit" {
				reset = s.reset
			}
			style += s.counterStyle(reset, increment, set)
			if !fixed {
				style += "flex:1 1 auto;"
			} else {
				style += "flex:none;"
				if !corner {
					switch i {
					case 0:
						style += "margin-" + map[bool]string{true: "bottom", false: "right"}[vertical] + ":auto;"
					case 1:
						if vertical {
							style += "margin-top:auto;margin-bottom:auto;"
						} else {
							style += "margin-left:auto;margin-right:auto;"
						}
					case 2:
						style += "margin-" + map[bool]string{true: "top", false: "left"}[vertical] + ":auto;"
					}
				}
			}
			if sized {
				switch {
				case side == "top" || side == "left":
					style += "align-self:flex-end;"
				case corner:
					if strings.HasPrefix(side, "top-") {
						style += "align-self:flex-end;"
					} else {
						style += "align-self:flex-start;"
					}
				default:
					style += "align-self:flex-start;"
				}
			}
			switch valign {
			case "middle":
				style += "align-content:center;"
			case "bottom":
				style += "align-content:unsafe end;"
			}
			// Generated content (including quotes and counters) is evaluated in
			// the same cascade as ordinary pseudo-elements on the page.
			fmt.Fprintf(buf, `<style>#%s::before{content:%s}</style><div id="%s" style="text-align:%s;%s"></div>`, name, strings.ReplaceAll(content, "<", `\3c `), name, html.EscapeString(align), html.EscapeString(style))
		}
		buf.WriteString("</div>")
	}
	x, y := s.frame.Min.X, s.frame.Min.Y
	r, b := s.frame.Max.X, s.frame.Max.Y
	w, h := s.size.X, s.size.Y
	edge(image.Rect(0, 0, x, y), "top-left-corner", true)
	edge(image.Rect(x, 0, r, y), "top", false)
	edge(image.Rect(r, 0, w, y), "top-right-corner", true)
	edge(image.Rect(r, y, w, b), "right", false)
	edge(image.Rect(r, b, w, h), "bottom-right-corner", true)
	edge(image.Rect(x, b, r, h), "bottom", false)
	edge(image.Rect(0, b, x, h), "bottom-left-corner", true)
	edge(image.Rect(0, y, x, b), "left", false)
	buf.WriteString("</div>")
}

func (s sheetBox) counterStyle(reset, increment, set string) string {
	values := maps.Clone(s.counters).Apply(reset, increment, set, false)
	values["pages"] = s.total
	var buf strings.Builder
	buf.WriteString("counter-reset:")
	for _, key := range slices.Sorted(maps.Keys(values)) {
		fmt.Fprintf(&buf, " %s %d", style.Identifier(key), values[key])
	}
	return buf.String() + ";"
}

// marginMeasure includes the margins, padding and borders of an edge box.
type marginMeasure struct {
	node              *xhtml.Node
	low, high, margin float64
	fixed             bool
}

// Divide available space in proportion to max-content sizes when growing,
// min-content sizes below the minimum, and flexibility in between.
func divideMargin(a, b marginMeasure, space float64) float64 {
	if a.fixed {
		return a.high
	}
	if b.fixed {
		return max(0, space-b.high)
	}
	hi, lo := a.high+b.high, a.low+b.low
	if hi == 0 {
		return space / 2
	}
	if space >= hi {
		return space * a.high / hi
	}
	if space <= lo {
		return space * a.low / lo
	}
	return a.low + (space-lo)*(a.high-a.low)/(hi-lo)
}

func (s sheetBox) sizeMargins(p *layout.Prepared) error {
	p.ViewportHeight = s.size.Y
	// Keep the prepared generated resources for a lone flexible box.
	if len(s.boxes) == 1 {
		p.EnsureViewport(s.size.X, s.size.Y)
	} else {
		p.EnsureStyles(s.size.X)
	}
	type edge struct {
		vertical  bool
		available int
		boxes     [3]marginMeasure
	}
	edges := map[string]*edge{}
	original := p.Styles
	p.Styles = maps.Clone(original)
	for n, c := range original {
		id, _ := state.Attr(n, "id")
		side, suffix, ok := strings.Cut(id, "-")
		if !ok {
			continue
		}
		corner := strings.HasSuffix(suffix, "-corner")
		vertical := side == "left" || side == "right"
		// Unlike normal blocks the vertical percentages here resolve
		// against the height of the margin area.
		height := s.frame.Dy()
		if side == "top" {
			height = s.frame.Min.Y
		} else if side == "bottom" {
			height = s.size.Y - s.frame.Max.Y
		}
		for _, i := range []int{0, 2} {
			for _, l := range []*style.Length{&c.Margin[i], &c.Padding[i]} {
				if !l.Auto && l.DependsOnBase() {
					*l = style.Length{Set: true, Value: l.Evaluate(float64(height))}
				}
			}
		}
		// A fixed axis with two auto margins centers its box. With
		// insufficient room, preserve the margin next to the page area.
		fit := func(first, last int, l style.Length, space int) {
			if !l.Set || l.Auto && l.Keyword == 0 {
				for _, i := range []int{first, last} {
					if c.Margin[i].Auto {
						c.Margin[i] = style.Length{Set: true}
					}
				}
				return
			}
			if l.Auto || c.Margin[first].Auto {
				return
			}
			if !c.Margin[last].Auto {
				c.Margin[first] = style.Length{Set: true, Auto: true}
				return
			}
			widths := c.Borders.Widths()
			outer := l.Pixels(space) + widths[first] + widths[last] + c.Padding[first].Pixels(space) + c.Padding[last].Pixels(space)
			if gap := space - outer; gap < c.Margin[first].Pixels(space) {
				c.Margin[first] = style.Length{Set: true, Value: float64(gap)}
			}
		}
		if vertical || corner {
			if side == "left" || strings.Contains(id, "-left-") {
				fit(3, 1, c.Width, s.frame.Min.X)
			} else {
				fit(1, 3, c.Width, s.size.X-s.frame.Max.X)
			}
		}
		if !vertical || corner {
			if strings.HasPrefix(side, "top") {
				fit(0, 2, c.Height, s.frame.Min.Y)
			} else {
				fit(2, 0, c.Height, s.size.Y-s.frame.Max.Y)
			}
		}
		if !corner {
			for _, i := range []int{0, 1, 2, 3} {
				if (i%2 == 0) != vertical || !c.Margin[i].Auto {
					continue
				}
				start := suffix == "top" || suffix == "left"
				end := suffix == "right" || suffix == "bottom"
				if c.Grow > 0 || start && (i == 0 || i == 3) || end && (i == 1 || i == 2) {
					c.Margin[i] = style.Length{Set: true}
				}
			}
		}
		original[n], p.Styles[n] = c, c
		if corner {
			continue
		}
		available := s.frame.Dx()
		first, last := 3, 1
		if vertical {
			available = s.frame.Dy()
			first, last = 0, 2
		}
		if edges[side] == nil {
			edges[side] = &edge{vertical: vertical, available: available}
		}
		idx := map[string]int{"center": 1, "middle": 1, "right": 2, "bottom": 2}[suffix]
		box := &edges[side].boxes[idx]
		box.node = n
		box.fixed = c.Grow == 0
		box.margin = c.Margin[first].Evaluate(float64(available)) + c.Margin[last].Evaluate(float64(available))
		c.Grow, c.Shrink = 0, 0
		if !box.fixed && vertical && c.Sideways {
			// Measure the vertical inline size before flex distribution.
			c.Height = style.Length{Set: true, Auto: true, Keyword: value.MinContent}
		}
		if !box.fixed && !vertical {
			c.Width = style.Length{Set: true, Auto: true, Keyword: value.MinContent}
		}
		p.Styles[n] = c
	}
	// A single edge box can use the ordinary flex layout directly.
	for side, e := range edges {
		count := 0
		for _, m := range e.boxes {
			if m.node != nil {
				count++
			}
		}
		if count < 2 {
			delete(edges, side)
		}
	}
	if len(edges) == 0 {
		p.Styles = original
		return nil
	}
	for pass := range 2 {
		g, err := p.Measure(s.size.X, s.size.Y)
		if err != nil {
			return err
		}
		for _, e := range edges {
			for i := range e.boxes {
				m := &e.boxes[i]
				if m.node == nil {
					continue
				}
				rect := g[m.node].Bounds
				size := rect.Dx()
				if e.vertical {
					size = rect.Dy()
				}
				outer := max(0, float64(size)+m.margin)
				if pass == 0 {
					m.low = outer
					if !m.fixed {
						c := p.Styles[m.node]
						if e.vertical && c.Sideways {
							c.Height.Keyword = value.MaxContent
						} else if !e.vertical {
							c.Width.Keyword = value.MaxContent
						}
						p.Styles[m.node] = c
					}
				} else {
					m.high = max(outer, m.low)
				}
			}
		}
	}
	p.Styles = original
	for _, e := range edges {
		a, b, c := e.boxes[0], e.boxes[1], e.boxes[2]
		space := float64(e.available)

		assign := func(m marginMeasure, size float64) {
			if m.node == nil || m.fixed {
				return
			}
			styleBox := p.Styles[m.node]
			styleBox.Grow, styleBox.Shrink = 0, 0
			length := style.Length{Set: true, Value: max(0, size-m.margin)}
			if !styleBox.BorderBox {
				first, last := 3, 1
				if e.vertical {
					first, last = 0, 2
				}
				border := styleBox.Borders.Widths()
				length.Value = max(0, length.Value-float64(border[first]+border[last])-styleBox.Padding[first].Evaluate(space)-styleBox.Padding[last].Evaluate(space))
			}
			if e.vertical {
				styleBox.Height = length
				styleBox.MinHeight = style.Length{Set: true}
			} else {
				styleBox.Width = length
				styleBox.MinWidth = style.Length{Set: true}
			}
			p.Styles[m.node] = styleBox
		}
		if b.node != nil {
			center := space
			if b.fixed {
				center = b.high
			} else {
				for _, side := range []marginMeasure{a, c} {
					if side.node == nil {
						continue
					}
					side.low *= 2
					side.high *= 2
					share := divideMargin(b, side, space)
					if !side.fixed && side.high+b.high == 0 {
						share = space / 3
					}
					center = min(center, share)
				}
			}
			center = max(0, center)
			// Fixed boxes may overlap. Keep the middle box centered
			// and the two outer boxes flush with their respective ends.
			for i, side := range []marginMeasure{a, c} {
				if !side.fixed || side.high <= (space-center)/2 {
					continue
				}
				look := p.Styles[side.node]
				index := 1 + 2*i
				if e.vertical {
					index = 2 - 2*i
				}
				look.Margin[index] = style.Length{Set: true, Value: (space-center)/2 - side.high}
				p.Styles[side.node] = look
			}
			assign(b, center)
			assign(a, (space-center)/2)
			assign(c, (space-center)/2)
		} else if a.node != nil && c.node != nil {
			left := divideMargin(a, c, space)
			assign(a, left)
			assign(c, space-left)
		}
	}
	return nil
}
