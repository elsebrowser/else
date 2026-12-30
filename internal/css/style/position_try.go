package style

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/anchor"
	short "github.com/elsebrowser/else/internal/css/style/shorthand"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

type PositionTry struct {
	name         string
	tree         *html.Node
	flips        []string
	declarations []parser.Declaration
	area         [2]string
}

// SameRule checks the effective descriptors as well as the scope of
// the rule. Editing a named rule can leave the fallback list unchanged.
func (p PositionTry) SameRule(other PositionTry) bool {
	return p.name == other.name && p.tree == other.tree && p.area == other.area && slices.Equal(p.flips, other.flips) && slices.Equal(p.declarations, other.declarations)
}

func (c *Computed) positionTry(name, raw string, root float64, styles *resolver, tree *html.Node) {
	var a Anchoring
	if c.Anchor != nil {
		a = *c.Anchor
	}
	a.root = root
	if name != "position-try-fallbacks" {
		a.Order = ""
		first, _ := syntax.Identifier(raw)
		if short.TryOrder(first) {
			if first != "normal" {
				a.Order = first
			}
			raw = strings.TrimSpace(raw[len(first):])
		}
		if name == "position-try-order" {
			c.Anchor = &a
			return
		}
	}
	a.TryList = raw
	a.Tries = nil
options:
	for _, part := range syntax.SplitTop(raw, ',') {
		part = strings.TrimSpace(part)
		if part == "" || part == "none" {
			continue
		}
		var option PositionTry
		if area, ok := anchor.Parse(part); ok {
			option.area = area
		} else {
			for _, word := range strings.Fields(part) {
				switch word {
				case "flip-block", "flip-inline", "flip-start", "flip-x", "flip-y":
					if slices.Contains(option.flips, word) {
						continue options
					}
					option.flips = append(option.flips, word)
				default:
					rule, scope, ok := styles.tryRule(word, tree)
					if !ok || option.declarations != nil {
						continue options
					}
					option.name = word
					option.declarations, option.tree = rule.Declarations, scope
				}
			}
		}
		a.Tries = append(a.Tries, option)
	}
	c.Anchor = &a
}

// ApplyPositionTry starts from a copy of the original style for each option.
// Only placement and sizing declarations can participate in a try rule.
func (c *Computed) ApplyPositionTry(option PositionTry, axes *Computed) {
	a := *c.Anchor
	if option.area[0] != "" {
		a.Area = option.area
	}
	c.Anchor = &a
	for _, d := range option.declarations {
		if !d.Important {
			c.tryDeclaration(d, option.tree)
		}
	}
	for _, flip := range option.flips {
		if axes.Sideways {
			switch flip {
			case "flip-inline":
				flip = "flip-y"
			case "flip-block":
				flip = "flip-x"
			}
		}
		c.flipPosition(flip, axes.Sideways)
		// A start corner at top-right or bottom-left reverses both
		// physical axes after transposing across the main diagonal.
		if flip == "flip-start" && axes.RTL != (axes.Sideways && axes.VerticalRL != axes.BottomUp) {
			c.flipPosition("flip-x", axes.Sideways)
			c.flipPosition("flip-y", axes.Sideways)
		}
	}
	for _, d := range a.overrides {
		c.tryDeclaration(d, a.TargetTree)
	}
}

var tryProperties = []string{
	"inset", "inset-inline", "inset-block", "inset-inline-start", "inset-inline-end", "inset-block-start", "inset-block-end", "top", "right", "bottom", "left",
	"width", "height", "min-width", "min-height", "max-width", "max-height", "inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size",
	"margin", "margin-top", "margin-right", "margin-bottom", "margin-left", "margin-inline", "margin-block", "margin-inline-start", "margin-inline-end", "margin-block-start", "margin-block-end",
	"position-area", "position-anchor", "align-self", "justify-self", "place-self",
}

func tryProperty(name string) bool { return slices.Contains(tryProperties, name) }

func (c *Computed) tryDeclaration(d parser.Declaration, tree *html.Node) {
	a := c.Anchor
	name, raw := d.Name, c.vars.Expand(d.Value)
	if !tryProperty(name) || raw == "revert-layer" {
		return
	}
	if raw == "revert" || raw == "initial" || raw == "unset" {
		switch {
		case strings.HasPrefix(name, "margin"):
			raw = "0px"
		case name == "position-area":
			raw = "none"
		default:
			raw = "auto"
		}
	}
	if c.RTL && !(c.Sideways && c.UprightText && !c.SidewaysMode) {
		name, raw = turned(name, raw)
	}
	if c.Sideways {
		name, raw = c.verticalProperty(name, raw)
	}
	if !c.anchorProperty(name, raw, a.root, tree) {
		apply(c, name, syntax.ASCIILower(raw), a.root)
	}
}

// Mirror the insets, margins and alignment together. Delay transforming
// anchor sides until query evaluation so names and fallback text stay intact.
func (c *Computed) flipPosition(flip string, vertical bool) {
	a := *c.Anchor
	c.Anchor = &a
	switch flip {
	case "flip-start":
		c.Left, c.Top = c.Top, c.Left
		c.Right, c.Bottom = c.Bottom, c.Right
		c.Margin[3], c.Margin[0] = c.Margin[0], c.Margin[3]
		c.Margin[1], c.Margin[2] = c.Margin[2], c.Margin[1]
		c.Width, c.Height = c.Height, c.Width
		c.MinWidth, c.MinHeight = c.MinHeight, c.MinWidth
		c.MaxWidth, c.MaxHeight = c.MaxHeight, c.MaxWidth
		if c.JustifySelf == "left" || c.JustifySelf == "right" {
			if (c.JustifySelf == "left") == c.RTL {
				c.JustifySelf = "self-end"
			} else {
				c.JustifySelf = "self-start"
			}
		}
		c.JustifySelf, c.AlignSelf = c.AlignSelf, c.JustifySelf
		a.Center[0], a.Center[1] = a.Center[1], a.Center[0]
		a.Area[0], a.Area[1] = transpose(a.Area[1]), transpose(a.Area[0])
		a.reversed[0], a.reversed[1] = a.reversed[1], a.reversed[0]
		a.transposed = !a.transposed
	case "flip-inline", "flip-x":
		c.Left, c.Right = c.Right, c.Left
		c.Margin[3], c.Margin[1] = c.Margin[1], c.Margin[3]
		if vertical {
			c.AlignSelf = reverseSide(c.AlignSelf)
		} else {
			c.JustifySelf = reverseSide(c.JustifySelf)
		}
		a.Area[0] = reverseSide(a.Area[0])
		a.reversed[0] = !a.reversed[0]
	default:
		c.Top, c.Bottom = c.Bottom, c.Top
		c.Margin[0], c.Margin[2] = c.Margin[2], c.Margin[0]
		if vertical {
			c.JustifySelf = reverseSide(c.JustifySelf)
		} else {
			c.AlignSelf = reverseSide(c.AlignSelf)
		}
		a.Area[1] = reverseSide(a.Area[1])
		a.reversed[1] = !a.reversed[1]
	}
	if len(a.queries) > 0 {
		next := make(map[string]anchorQuery, len(a.queries))
		for prop, raw := range a.queries {
			if flip == "flip-start" {
				prop = transpose(prop)
			} else if x := strings.HasSuffix(prop, "left") || strings.HasSuffix(prop, "right"); x == (flip == "flip-inline" || flip == "flip-x") {
				prop = reverseSide(prop)
			}
			next[prop] = raw
		}
		a.queries = next
	}
}

var swapAxes = strings.NewReplacer("top", "left", "left", "top", "bottom", "right", "right", "bottom", "height", "width", "width", "height", "inline", "block", "block", "inline", "x-start", "y-start", "x-end", "y-end", "y-start", "x-start", "y-end", "x-end")
var swapEnds = strings.NewReplacer("top", "bottom", "bottom", "top", "left", "right", "right", "left", "start", "end", "end", "start")

func transpose(s string) string   { return swapAxes.Replace(s) }
func reverseSide(s string) string { return swapEnds.Replace(s) }

func (a *Anchoring) flippedSide(property, side string, size bool) string {
	if a.transposed {
		side = transpose(side)
	}
	if size {
		return side
	}
	axis := 1
	if property == "left" || property == "right" {
		axis = 0
	}
	if a.reversed[axis] {
		if v, u, ok := value.Dimension(side); ok && u == "%" {
			return value.FormatNumber(100-v) + "%"
		}
		return reverseSide(side)
	}
	return side
}

// A reference can see a rule in its own tree or an enclosing tree.
func (a *resolver) tryRule(name string, tree *html.Node) (parser.PositionTry, *html.Node, bool) {
	if a.scopes == nil {
		rule, ok := a.sheetState.PositionTries[name]
		return rule, nil, ok
	}
	for ; ; tree = a.scopes[tree.Parent] {
		if rule, ok := a.tryTrees[tree][name]; ok || tree == nil || tree.Parent == nil {
			return rule, tree, ok
		}
	}
}

func tidyTry(raw string) string {
	t, ok := syntax.Tokens(raw)
	if !ok {
		return ""
	}
	v, ok := shorthandNames["position-try"].Split(t)
	if !ok {
		return ""
	}
	return shorthandNames["position-try"].Join(v, false)
}

func tidyFallbacks(raw string) string {
	if strings.EqualFold(raw, "none") {
		return "none"
	}
	var out []string
	for _, part := range syntax.SplitTop(raw, ',') {
		part = strings.TrimSpace(part)
		if part == "" || strings.EqualFold(part, "none") {
			return ""
		}
		if area := anchor.Specified(part); area != "" {
			out = append(out, area)
			continue
		}
		words := syntax.SplitValues(part, false)
		var name string
		var flips []string
		for i, word := range words {
			switch keyword := syntax.ASCIILower(word); keyword {
			case "flip-start", "flip-inline", "flip-block", "flip-x", "flip-y":
				if slices.Contains(flips, keyword) {
					return ""
				}
				flips = append(flips, keyword)
			default:
				ident, ok := CustomName(word)
				if !ok || name != "" || i != 0 && i != len(words)-1 {
					return ""
				}
				name = Identifier(ident)
			}
		}
		out = append(out, strings.TrimSpace(name+" "+strings.Join(flips, " ")))
	}
	return strings.Join(out, ", ")
}

func computedArea(_ *Computed, raw string) string { return anchor.Computed(raw) }
