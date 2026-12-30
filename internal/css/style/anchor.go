package style

import (
	"maps"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/anchor"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

// Anchoring holds the declarations that need the geometry of another box.
// It is shared by style copies and replaced on change.
type Anchoring struct {
	TryList                                         string
	overrides                                       []parser.Declaration
	NamesTree, ScopeTree, TargetTree                *html.Node
	NoOverflow, AnchorValid, IgnoreAnchorVisibility bool
	reversed                                        [2]bool
	transposed                                      bool
	Tries                                           []PositionTry
	Order                                           string
	Names, Scope                                    []string
	Target                                          string
	Area                                            [2]string // horizontal and vertical regions
	Center                                          [2]bool
	queries                                         map[string]anchorQuery
	root                                            float64
}

type anchorQuery struct {
	raw  string
	tree *html.Node
}

// Names belong to the tree of the declaring rule, which can differ from
// the element's tree for ::part(), ::slotted() and :host.
func (a *resolver) anchorTree(sheet *html.Node) *html.Node {
	if sheet == nil {
		sheet = a.element
	}
	return a.scopes[sheet]
}

// HasQueries reports whether this box has declarations that depend on measured anchor geometry.
func (a *Anchoring) HasQueries() bool { return a != nil && len(a.queries) > 0 }

// QueriesProperty reports whether layout supplies the value for this property.
func (a *Anchoring) QueriesProperty(name string) bool {
	if a == nil {
		return false
	}
	_, ok := a.queries[name]
	return ok
}

func (a *Anchoring) Queries() bool {
	return a != nil && (a.Target != "" && a.Target != "none" || a.NoOverflow || len(a.Tries) > 0 || len(a.queries) > 0 || a.Area[0] != "" || a.Center[0] || a.Center[1])
}

func anchorNames(raw string, scope bool) ([]string, bool) {
	if raw == "none" {
		return nil, true
	}
	if scope && raw == "all" {
		return []string{"all"}, true
	}
	var out []string
	for _, part := range syntax.SplitTop(raw, ',') {
		name, rest := syntax.Identifier(strings.TrimSpace(part))
		if rest != "" || !strings.HasPrefix(name, "--") || len(name) == 2 {
			return nil, false
		}
		out = append(out, name)
	}
	return out, len(out) > 0
}

func (c *Computed) anchorProperty(name, raw string, root float64, tree *html.Node) bool {
	var a Anchoring
	if c.Anchor != nil {
		a = *c.Anchor
	}
	switch name {
	case "anchor-name", "anchor-scope":
		names, ok := anchorNames(raw, name == "anchor-scope")
		if !ok {
			return true
		}
		if name == "anchor-name" {
			a.Names, a.NamesTree = names, tree
		} else {
			a.Scope, a.ScopeTree = names, tree
		}
	case "position-visibility":
		a.NoOverflow, a.AnchorValid, a.IgnoreAnchorVisibility = false, false, true
		for keyword := range strings.FieldsSeq(raw) {
			switch keyword {
			case "no-overflow":
				a.NoOverflow = true
			case "anchor-visible", "anchors-visible":
				a.IgnoreAnchorVisibility = false
			case "anchor-valid":
				a.AnchorValid = true
			case "initial", "unset":
				a.IgnoreAnchorVisibility = false
			case "always":
			default:
				return true
			}
		}
	case "position-area":
		if area, ok := anchor.Parse(syntax.ASCIILower(raw)); ok {
			a.Area = area
		} else {
			return true
		}
	case "justify-self", "align-self", "place-self":
		parts := strings.Fields(syntax.ASCIILower(raw))
		if len(parts) > 0 {
			if name != "align-self" {
				a.Center[0] = parts[len(parts)-1] == "anchor-center"
			}
			if name != "justify-self" {
				a.Center[1] = parts[0] == "anchor-center" || len(parts) > 1 && (parts[0] == "safe" || parts[0] == "unsafe") && parts[1] == "anchor-center"
			}
			c.Anchor = &a
		}
		return false
	case "position-anchor":
		a.TargetTree = tree
		if raw == "normal" || raw == "initial" || raw == "unset" {
			a.Target = ""
		} else if raw == "auto" || raw == "none" || raw == "match-parent" {
			a.Target = raw
		} else if names, ok := anchorNames(raw, false); ok && len(names) == 1 {
			a.Target = names[0]
		} else {
			return true
		}
	default:
		name = cascade.PhysicalName(name)
		switch name {
		case "inset", "margin", "inset-inline", "inset-block", "margin-inline", "margin-block":
			list, ok := longhands(name, raw)
			if !ok {
				return false
			}
			for _, d := range list {
				if !c.anchorProperty(d.Name, d.Value, root, tree) {
					apply(c, d.Name, syntax.ASCIILower(d.Value), root)
				}
			}
			return true
		case "inset-inline-start":
			name = "left"
		case "inset-inline-end":
			name = "right"
		case "inset-block-start":
			name = "top"
		case "inset-block-end":
			name = "bottom"
		case "top", "right", "bottom", "left", "width", "height", "min-width", "min-height", "max-width", "max-height", "margin-top", "margin-right", "margin-bottom", "margin-left":
		default:
			return false
		}
		if !strings.Contains(raw, "anchor(") && !strings.Contains(raw, "anchor-size(") {
			if _, exists := a.queries[name]; exists {
				a.queries = maps.Clone(a.queries)
				delete(a.queries, name)
				c.Anchor = &a
			}
			return false
		}
		c.setAnchorQuery(name, raw, root, tree)
		return true
	}
	c.Anchor = &a
	return true
}

func (c *Computed) setAnchorQuery(name, raw string, root float64, tree *html.Node) {
	var a Anchoring
	if c.Anchor != nil {
		a = *c.Anchor
	}
	a.queries = maps.Clone(a.queries)
	if a.queries == nil {
		a.queries = make(map[string]anchorQuery)
	}
	a.queries[name] = anchorQuery{raw, tree}
	a.root = root
	c.Anchor = &a
}

// WithInheritedAnchors copies measured values, leaving the child's own
// anchor functions to resolve against its own position-anchor.
func (c *Computed) WithInheritedAnchors(parent *Computed) *Computed {
	if c.Anchor == nil {
		return c
	}
	out := c
	for property, q := range c.Anchor.queries {
		if q.raw == "inherit" {
			if out == c {
				copy := *c
				out = &copy
			}
			out.wide(property, "inherit", parent, nil)
		}
	}
	return out
}

// ResolveAnchors substitutes measured lengths before evaluating calc(), min()
// and max() in the normal property parser. Report references to the default
// anchor even when a fallback supplied the value.
func (c *Computed) ResolveAnchors(lookup func(property, name, side string, size bool, tree *html.Node) (float64, bool)) (usesDefault bool) {
	a := c.Anchor
	for property, q := range a.queries {
		if q.raw == "inherit" {
			continue
		}
		resolve := func(prop, name, side string, size bool) (float64, bool) {
			tree := q.tree
			if name == "" {
				usesDefault = true
				name, tree = a.Target, a.TargetTree
			}
			if a.transposed || a.reversed[0] || a.reversed[1] {
				side = a.flippedSide(prop, side, size)
			}
			return lookup(prop, name, side, size, tree)
		}
		if resolved, ok := anchorValue(q.raw, property, resolve, 0); ok {
			apply(c, property, syntax.ASCIILower(resolved), a.root)
		} else {
			// An invalid query without a fallback invalidates the winning
			// declaration even if a lower cascade layer supplied a length.
			c.wide(property, "unset", nil, nil)
		}
	}
	return usesDefault
}

func anchorValue(raw, property string, lookup func(string, string, string, bool) (float64, bool), depth int) (string, bool) {
	if depth > 32 {
		return "", false
	}
	var out strings.Builder
	for {
		at, fn := -1, ""
		variable.EachFunction(raw, func(name string, i int) bool {
			if name == "anchor" || name == "anchor-size" {
				at, fn = i, name
				return false
			}
			return true
		})
		if at < 0 {
			out.WriteString(raw)
			return out.String(), true
		}
		out.WriteString(raw[:at])
		args, rest, ok := syntax.FunctionArgs(raw[at+len(fn):])
		if !ok {
			args, rest = raw[at+len(fn)+1:], ""
		}
		scan := syntax.Scanner{Rest: args}
		first, comma := scan.Take(",")
		// With both the name and dimension omitted, anchor-size takes
		// its fallback without a leading comma.
		if fn == "anchor-size" && comma != ',' {
			if parts := syntax.SplitValues(first, false); len(parts) == 1 && !strings.HasPrefix(parts[0], "--") {
				switch syntax.ASCIILower(parts[0]) {
				case "width", "height", "block", "inline", "self-block", "self-inline":
				default:
					scan.Rest, first, comma = first, "", ','
				}
			}
		}
		var name, side string
		for _, part := range syntax.SplitValues(first, false) {
			if strings.HasPrefix(part, "--") && name == "" {
				name = part
			} else if side == "" {
				side = syntax.ASCIILower(part)
			} else {
				return "", false
			}
		}
		if strings.Contains(side, "(") {
			side, _ = value.ResolveNumbers(side, nil, value.Numeric{Kinds: []int{value.KindPercent}})
		}
		if x, found := lookup(property, name, side, fn == "anchor-size"); found {
			out.WriteString(value.FormatNumber(x))
			out.WriteString("px")
		} else {
			if comma != ',' {
				return "", false
			}
			fallback, ok := anchorValue(strings.TrimSpace(scan.Rest), property, lookup, depth+1)
			if !ok {
				return "", false
			}
			out.WriteString(fallback)
		}
		raw = rest
	}
}

// AnchorAxes gives the directions against which logical position areas resolve.
func (c *Computed) AnchorAxes() anchor.Axes {
	axes := anchor.Axes{Vertical: c.Sideways, Right: c.RTL, Bottom: c.Sideways && c.RTL != c.BottomUp}
	if c.Sideways {
		axes.Right = c.VerticalRL
	}
	if c.Physical {
		axes.Bottom = c.InlineUp
	}
	return axes
}
