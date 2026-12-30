package style

import (
	"cmp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// measured reports whether any of the queries around a rule needs the layout,
// which the first cascade doesn't have.
func measured(queries string) bool {
	for query := range strings.SplitSeq(queries, "\x00") {
		if strings.Contains(query, "(") && !strings.Contains(syntax.ASCIILower(query), "style(") {
			return true
		}
	}
	return false
}

func (c *Computed) containerType(value string) {
	size, state := "", false
	c.AnchorContainer = false
	for word := range strings.FieldsSeq(value) {
		switch word {
		case "anchored":
			c.AnchorContainer = true
		case "scroll-state":
			state = true
		case "size", "inline-size":
			size = word
		}
	}
	c.SizeContainer, c.BlockContainer, c.StateContainer = size != "", size == "size", state
}

func (c *Computed) containerTypeText() string {
	var words []string
	if c.BlockContainer {
		words = append(words, "size")
	} else if c.SizeContainer {
		words = append(words, "inline-size")
	}
	if c.StateContainer {
		words = append(words, "scroll-state")
	}
	if c.AnchorContainer {
		words = append(words, "anchored")
	}
	return cmp.Or(strings.Join(words, " "), "normal")
}

// containerMatches reports whether all of the queries around a rule match. The
// nearest container that they can be asked of is from up to the root. It has
// the style c if that isn't in styles yet.
func (a *resolver) containerMatches(from *html.Node, c *Computed, queries string, styles Map) bool {
	for query := range strings.SplitSeq(strings.TrimSuffix(queries, "\x00"), "\x00") {
		if !slices.ContainsFunc(syntax.SplitTop(query, ','), func(option string) bool { return a.contained(from, c, option, styles) }) {
			return false
		}
	}
	return true
}

// containerQuery splits a query into the name of a container and a condition.
func containerQuery(query string) (name, condition string) {
	query = strings.TrimSpace(query)
	name, rest := syntax.Identifier(query)
	if strings.HasPrefix(rest, "(") || syntax.ASCIILower(name) == "not" {
		return "", query
	}
	return name, strings.TrimSpace(rest)
}

// ContainerText gives the first query of an @container rule in the form that
// scripts read back, if all of them are valid.
func ContainerText(prelude string) (name, condition string, ok bool) {
	for i, option := range syntax.SplitTop(prelude, ',') {
		n, rest := containerQuery(option)
		if n != "" && (syntax.WideKeyword(n) || slices.Contains([]string{"default", "none", "and", "or", "not"}, syntax.ASCIILower(n))) || n == "" && rest == "" {
			return "", "", false
		}
		if rest != "" {
			if _, valid := media.Condition(rest, func(string, string) (bool, bool) { return false, true }); !valid {
				return "", "", false
			}
		}
		if i == 0 {
			name, condition = n, conditionText(rest, false)
		}
	}
	return name, condition, true
}

// conditionText tidies the spaces and the names of functions in a condition,
// or in the part of one inside style(). What isn't known stays as written.
func conditionText(s string, style bool) string {
	words := syntax.Words(s)
	for i, word := range words {
		open := strings.IndexByte(word, '(')
		if open < 0 {
			words[i] = syntax.ASCIILower(word)
			continue
		}
		name, arg := syntax.ASCIILower(word[:open]), strings.TrimSpace(word[open+1:len(word)-1])
		switch {
		case name == "anchored":
			if _, ok := (ContainerMetrics{}).anchored(arg, nil); !ok {
				continue
			}
			if strings.HasPrefix(arg, "(") || strings.HasPrefix(syntax.ASCIILower(arg), "not ") {
				arg = conditionText(arg, false)
			} else {
				arg = fallbackText(arg)
			}
		case name != "" && name != "style" && name != "scroll-state":
			continue // unknown, so it stays as it is written
		case strings.HasPrefix(arg, "(") || strings.HasPrefix(syntax.ASCIILower(arg), "not "):
			arg = conditionText(arg, style || name == "style")
		case style || name == "style":
			if feature, value, ok := variable.StyleDeclaration(arg); ok {
				arg = feature + ": " + value
			} else if operands, operators, ok := variable.SplitComparison(arg); ok {
				arg = operands[0]
				for i, operator := range operators {
					arg += " " + operator + " " + operands[i+1]
				}
			} else if !strings.HasPrefix(arg, "--") {
				words[i] = name + word[open:]
				continue
			}
		default:
			feature, value, given := strings.Cut(arg, ":")
			if strings.EqualFold(strings.TrimSpace(feature), "fallback") && given {
				arg = fallbackText(arg)
			} else if arg = strings.Join(strings.Fields(syntax.ASCIILower(feature)), " "); given {
				arg += ": " + strings.TrimSpace(value)
			} else if operands, ops, valid := variable.SplitComparison(arg); valid {
				arg = operands[0]
				for i, op := range ops {
					arg += " " + op + " " + operands[i+1]
				}
			}
		}
		words[i] = name + "(" + arg + ")"
	}
	return strings.Join(words, " ")
}

func (a *resolver) contained(from *html.Node, c *Computed, query string, styles Map) bool {
	name, rest := containerQuery(query)
	if name == "" && rest == "" {
		return false
	}
	var width, height, inline, block, state, anchored, unknown bool
	if rest != "" {
		_, valid := media.Condition(rest, func(name, arg string) (bool, bool) {
			switch name {
			case "":
				w, h, i, b := media.ContainerAxes(arg)
				width, height = width || w, height || h
				inline, block = inline || i, block || b
				unknown = unknown || !w && !h && !i && !b
			case "anchored":
				anchored = true
				if _, ok := (ContainerMetrics{}).anchored(arg, nil); !ok {
					unknown = true
				}
			case "scroll-state":
				state = true
			case "style":
				if _, ok := media.Condition("("+arg+")", func(name, arg string) (bool, bool) {
					unknown = unknown || name != "" || !variable.StyleFeature(arg)
					return false, true
				}); !ok {
					unknown = true
				}
			default:
				unknown = true
			}
			return false, true
		})
		if !valid || unknown {
			return false
		}
	}
	// Reuse one working style when searching past non-containers.
	var found Computed
	for n := from; n != nil && a.budget > 0; n, c = n.Parent, nil {
		a.budget--
		if c == nil {
			var ok bool
			found, ok = styles[n]
			if !ok {
				continue
			}
			c = &found
		}
		needsBlock := block || width && c.Sideways || height && !c.Sideways
		if (inline || width || height) && !c.SizeContainer || needsBlock && !c.BlockContainer || anchored && !c.AnchorContainer || state && !c.StateContainer || name != "" && !slices.Contains(strings.Fields(c.ContainerNames), name) {
			continue
		}
		return rest == "" || a.query(n, c, rest, styles)
	}
	return false
}

// query evaluates a condition against a container.
func (a *resolver) query(n *html.Node, c *Computed, condition string, styles Map) bool {
	element, part := a.element, a.part
	// Relative lengths belong to the query container itself, even
	// when the selector targets a pseudo-element.
	a.element, a.part = n, ""
	defer func() { a.element, a.part = element, part }()
	size := c.Size
	if a.root != nil {
		size = a.root.Size
	}
	above := c
	if parent, ok := styles[n.Parent]; ok {
		above = &parent
	}
	var scope variable.Scope
	if c.vars != nil {
		scope = *c.vars
	}
	scope.Dark = c.Dark
	scope.Numbers = func(value string) (string, bool) { return a.numbers(c, above, size, "", value) }
	length := func(unit string) (float64, bool) { return a.relative(unit, c, c, c, size) }
	m, laid := a.metrics[n]
	st := variable.NewSubstitution()
	match, _ := media.Condition(condition, func(name, arg string) (match, known bool) {
		switch name {
		case "":
			if text, ok := scope.Substitute(arg, st); ok && laid && m.Inline {
				if strings.Contains(syntax.ASCIILower(text), "sibling-") {
					if text, ok = scope.Numbers(text); !ok {
						return false, false
					}
				}
				match, known = media.ContainerFeature(text, m.Width, m.Height, c.Sideways, length)
			}
		case "anchored":
			match, known = m.anchored(arg, c)
		case "style":
			match, known = scope.MatchStyle(arg, st)
		case "scroll-state":
			match, known = m.state(arg)
			known = known && laid
		}
		return match, known
	})
	return match
}

// state evaluates a scroll-state() query. A page is painted before anything in
// it scrolls, so nothing is stuck, snapped or scrolled yet.
func (m ContainerMetrics) state(query string) (match, known bool) {
	return media.Condition("("+query+")", func(name, arg string) (bool, bool) {
		feature, value, given := strings.Cut(syntax.ASCIILower(arg), ":")
		feature, value = strings.TrimSpace(feature), strings.TrimSpace(value)
		if name != "" || given && value == "" {
			return false, false
		}
		switch feature {
		case "stuck", "snapped", "scrolled":
			return value == "none", true
		case "scrollable":
			switch value {
			case "", "none":
				return (m.ScrollableX || m.ScrollableY) == (value == ""), true
			case "x", "inline", "right", "inline-end":
				return m.ScrollableX, true
			case "y", "block", "bottom", "block-end":
				return m.ScrollableY, true
			case "left", "top", "inline-start", "block-start":
				return false, true
			}
		}
		return false, false
	})
}

// MatchContainer evaluates a live query against the same ancestor metrics as @container.
func MatchContainer(n *html.Node, query string, styles Map, metrics map[*html.Node]ContainerMetrics, w, h int) bool {
	if n == nil || n.Parent == nil {
		return false
	}
	a := resolver{width: w, height: h, metrics: metrics, budget: 4_000_000, element: n}
	for up := n; up != nil; up = up.Parent {
		if up.Parent != nil && up.Parent.Type == html.DocumentNode {
			root := styles[up]
			a.root = &root
			break
		}
	}
	return a.containerMatches(n.Parent, nil, query, styles)
}
