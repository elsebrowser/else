package style

import (
	"fmt"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/font"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Trace only the selected node. Reusing the walk preserves selector budgets,
// media queries, specificity, source order and inline-style precedence.
type ruleTrace struct {
	node             *html.Node
	done             bool
	groups           []cascade.Rule
	vars             *variable.Scope
	parentSize, root float64
	numbers          func(name, value string) (string, bool)
}

func MatchedCSS(root, node *html.Node, sheets sheet.Sheets, width int) string {
	trace := ruleTrace{node: node}
	computePage(root, sheets, width, 0, &trace, nil)
	locations := map[*html.Node]string{}
	index := 0
	for n := range root.Descendants() {
		if n.DataAtom == atom.Style {
			index++
			locations[n] = fmt.Sprintf("<style> #%d", index)
		}
	}
	// Several selectors in one list can match. The last match has the
	// highest specificity and all members share their declaration slice.
	seen := map[*parser.Declaration]bool{}
	var groups []cascade.Rule
	for i := len(trace.groups) - 1; i >= 0; i-- {
		g := trace.groups[i]
		if len(g.Declarations) == 0 || seen[&g.Declarations[0]] {
			continue
		}
		seen[&g.Declarations[0]] = true
		groups = append(groups, g)
	}
	var out strings.Builder
	out.WriteString("/* Matched rules */\n")
	if len(groups) == 0 {
		out.WriteString("/* No matching author rules */\n")
	}
	claimed := map[string]bool{}
	wins := map[*parser.Declaration]string{}
	for _, important := range []bool{true, false} {
		cascade.OrderLayers(groups, important, true)
		for _, g := range groups {
			for i := len(g.Declarations) - 1; i >= 0; i-- {
				d := &g.Declarations[i]
				if d.Important != important {
					continue
				}
				props := trace.properties(d.Name, d.Value, width)
				var won []string
				for _, p := range props {
					if !claimed[p] {
						claimed[p] = true
						won = append(won, p)
					}
				}
				if len(won) > 0 {
					wins[d] = "winner"
					if len(won) < len(props) {
						wins[d] = "wins " + strings.Join(won, ", ")
					}
				}
			}
		}
	}
	for _, g := range groups {
		if g.Sheet == nil {
			out.WriteString("element.style {\n")
		} else {
			location := locations[g.Sheet]
			if g.Sheet == root {
				location = "User stylesheet"
			}
			if sheet := sheets[g.Sheet]; location == "" && sheet != nil && sheet.URL != nil {
				location = sheet.URL.String()
			}
			fmt.Fprintf(&out, "/* %s:%d */\n%s {\n", strings.ReplaceAll(location, "*/", "* /"), g.Line, g.SelectorText)
		}
		for i := range g.Declarations {
			d := &g.Declarations[i]
			fmt.Fprintf(&out, "  %s: %s", d.Name, d.Value)
			if d.Important {
				out.WriteString(" !important")
			}
			out.WriteString(";")
			if status := wins[d]; status != "" {
				fmt.Fprintf(&out, " /* %s */", status)
			}
			out.WriteByte('\n')
		}
		out.WriteString("}\n")
	}
	out.WriteByte('\n')
	return out.String()
}

func (t *ruleTrace) properties(name, value string, width int) []string {
	if strings.HasPrefix(name, "--") {
		return []string{name}
	}
	name = cascade.PhysicalName(name)
	v := strings.ToLower(t.vars.Expand(value))
	if name != "font" && v != "" && t.numbers != nil {
		v, _ = t.numbers(name, v)
	}
	if v == "" {
		return nil
	}
	if v != "inherit" && v != "unset" {
		switch name {
		case "color", "background-color":
			if _, ok := Colour(v); !ok && !(name == "background-color" && v == "currentcolor") {
				return nil
			}
		case "font-size":
			if _, ok := fontSize(v, t.parentSize, t.root, width); !ok {
				return nil
			}
		case "font-weight":
			if _, ok := font.Weight(v); !ok {
				return nil
			}
		case "display", "position", "width", "height", "min-width", "min-height", "max-width", "max-height", "flex-basis", "line-height", "text-align":
			c := Computed{Display: Display(255), viewport: width}
			c.Size = t.parentSize
			apply(&c, name, v, t.root)
			// A rejected value leaves the probe unchanged. The explicit
			// resets for maximum sizes and line height also clear a length.
			size := c.Width.Set || c.Height.Set || c.MinWidth.Set || c.MinHeight.Set ||
				c.MaxWidth.Set || c.MaxHeight.Set || c.Basis.Set
			reset := v == "none" && strings.HasPrefix(name, "max-") || name == "line-height" && v == "normal"
			if !size && !reset && c.Display == Display(255) && c.Position == "" && !c.Line.Set && c.Align == "" {
				return nil
			}
		}
	}
	switch name {
	case "font", "font-variant", "font-synthesis":
		var props []string
		for _, d := range fontLonghands(name, v) {
			props = append(props, d.Name)
		}
		return props
	case "background":
		return []string{"background-color", "background-image", "background-repeat", "background-size", "background-position", "background-origin", "background-clip", "background-attachment"}
	case "grid-row-gap", "grid-column-gap":
		return []string{strings.TrimPrefix(name, "grid-")}
	case "word-wrap":
		return []string{"overflow-wrap"}
	case "text-decoration":
		return []string{"text-decoration-line", "text-decoration-thickness", "text-decoration-style", "text-decoration-color"}
	case "grid-gap", "gap":
		return []string{"row-gap", "column-gap"}
	case "overflow":
		return []string{"overflow-x", "overflow-y"}
	case "flex":
		return []string{"flex-grow", "flex-shrink", "flex-basis"}
	case "flex-flow":
		return []string{"flex-direction", "flex-wrap"}
	case "inset-inline":
		return []string{"left", "right"}
	case "inset-block":
		return []string{"top", "bottom"}
	case "inset-inline-start":
		return []string{"left"}
	case "inset-inline-end":
		return []string{"right"}
	case "inset-block-start":
		return []string{"top"}
	case "inset-block-end":
		return []string{"bottom"}
	case "inset":
		return []string{"top", "right", "bottom", "left"}
	}
	key, side, _ := strings.Cut(name, "-")
	if key == "margin" || key == "padding" {
		var c Computed
		c.Size = t.parentSize
		c.viewport = width
		c.boxProperty(name, v, t.root)
		edges := c.Margin
		if key == "padding" {
			edges = c.Padding
		}
		var props []string
		for i, s := range []string{"top", "right", "bottom", "left"} {
			if edges[i].Set {
				props = append(props, key+"-"+s)
			}
		}
		return props
	}
	if key == "border" {
		side = physicalBorder(side)
		if side != "" {
			name = "border-" + side
		}
		var props []string
		for _, s := range []string{"top", "right", "bottom", "left"} {
			for _, part := range []string{"width", "style", "color"} {
				if side == "" || side == s || side == part {
					props = append(props, "border-"+s+"-"+part)
				}
			}
		}
		if len(props) > 0 {
			return props
		}
	}
	return []string{name}
}

// applyAll carries out the last "all" among the declarations, which are in
// order of rising priority. It undoes what comes before it, and gives back the
// declarations that still count. Custom properties are not among them.
func (c *Computed) applyAll(ordered, own []cascade.Declaration, parent *Computed) []cascade.Declaration {
	for i, d := range slices.Backward(ordered) {
		if d.Name != "all" {
			continue
		}
		from := parent.Inherited
		keyword := syntax.ASCIILower(c.vars.Expand(d.Value))
		switch keyword {
		case "unset", "inherit":
		case "initial":
			from = Initial()
		case "revert": // to the browser's own style, which c still has
			return slices.Concat(own, cascade.WithoutAll(ordered[:i+1]), ordered[i+1:])
		default:
			continue
		}
		plain := defaults(&html.Node{Type: html.ElementNode}, from)
		// These don't come from properties that "all" covers.
		plain.vars, plain.Language = c.vars, c.Language
		plain.RTL = c.RTL
		plain.viewport, plain.viewportHeight = c.viewport, c.viewportHeight
		plain.Illustration = c.Illustration
		plain.NoAppearance, plain.DisplaySet = true, true
		for side := range plain.Margin {
			plain.Margin[side].Set, plain.Padding[side].Set = true, true // so that it gets none by default
		}
		*c = plain
		kept := cascade.WithoutAll(ordered[:i+1])
		if keyword == "inherit" {
			after := slices.Clone(ordered[i+1:])
			for _, name := range ComputedNames() {
				if !cascade.AffectedByAll(name) {
					continue
				}
				each := d
				each.Name, each.Value = name, "inherit"
				kept = append(kept, each)
			}
			return append(kept, after...)
		}
		return append(kept, ordered[i+1:]...)
	}
	return ordered
}
