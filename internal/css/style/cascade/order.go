// Package cascade orders matched rules and selects declarations before style computation.
package cascade

import (
	"cmp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

type Rule struct {
	Layer        int
	Query        string
	Measured     bool
	SelectorText string
	Line         int
	Sheet        *html.Node
	Pseudo       string
	selector.Bound
	Declarations []parser.Declaration
	Ancestor     *Bucket
	Depth        int // of the tree that holds the rule, or the inline style
	Hops         int // from the scope's root to the element that matched
	Starting     bool
}

type Bucket struct {
	Depth, Occurrences int
	Indices            []int
	Shadow             map[*html.Node][]int // the same for the rules of each shadow root
	Last               *html.Node
}

type Declaration struct {
	parser.Declaration
	Sheet *html.Node
	Layer int
	Rule  *parser.Declaration // the first declaration of the source rule
}

// With preserves the origin of an expanded shorthand or animation value.
func (d Declaration) With(value parser.Declaration) Declaration {
	d.Declaration = value
	return d
}

// Declared attaches a declaration to its rule for rollback and URL resolution.
func (r *Rule) Declared(d parser.Declaration) Declaration {
	return Declaration{d, r.Sheet, r.Layer, &r.Declarations[0]}
}

// OrderScopes puts the rules whose scope root is nearest last among those of
// equal specificity. Rules outside every scope are the furthest away.
func OrderScopes(groups []Rule) {
	if !slices.ContainsFunc(groups, func(r Rule) bool { return r.Scoped() }) {
		return
	}
	slices.SortStableFunc(groups, func(x, y Rule) int {
		if order := cmp.Compare(x.Specificity(), y.Specificity()); order != 0 {
			return order
		}
		if !x.Scoped() || !y.Scoped() {
			if x.Scoped() == y.Scoped() {
				return 0
			} else if !x.Scoped() {
				return -1
			}
			return 1
		}
		return cmp.Compare(y.Hops, x.Hops)
	})
}

func userSheet(n *html.Node) bool { return n != nil && n.Type == html.DocumentNode }

// Normal rules outside layers outrank layered rules. Important rules
// reverse layer priority. Inline styles win in either importance tier.
// Keep specificity and document order intact within each layer.
// Before any of that, a tree's rules outrank those of the shadow trees
// inside it, unless they are important.
func OrderLayers(groups []Rule, important, descending bool) {
	if !slices.ContainsFunc(groups, func(r Rule) bool { return r.Layer != 0 || r.Depth != 0 || userSheet(r.Sheet) }) {
		return
	}
	slices.SortStableFunc(groups, func(x, y Rule) int {
		if descending {
			x, y = y, x
		}
		// Normal author declarations win over user defaults. Important
		// user declarations outrank even important inline styles.
		if userSheet(x.Sheet) != userSheet(y.Sheet) {
			if userSheet(x.Sheet) == important {
				return 1
			}
			return -1
		}
		if order := cmp.Compare(y.Depth, x.Depth); order != 0 {
			if important {
				order = -order
			}
			return order
		}
		if x.Sheet == nil && y.Sheet != nil {
			return 1
		}
		if y.Sheet == nil && x.Sheet != nil {
			return -1
		}
		order := cmp.Compare(x.Layer, y.Layer)
		if (x.Layer == 0 || y.Layer == 0) != important {
			order = -order
		}
		return order
	})
}

// Starting returns the declarations of an element, with those from
// @starting-style, in the order of the cascade.
func Starting(groups []Rule) (out []Declaration) {
	for _, important := range []bool{false, true} {
		OrderLayers(groups, important, false)
		for _, r := range groups {
			for _, d := range r.Declarations {
				if d.Important != important {
					continue
				}
				item := r.Declared(d)
				switch keyword := syntax.ASCIILower(d.Value); {
				case keyword == "revert-rule" || keyword == "revert-layer":
					out = rollback(out, item, keyword)
				case d.Name == "all":
					out = WithoutAll(out)
				default:
					out = append(out, item)
				}
			}
		}
	}
	return out
}

// AffectedByAll is whether "all" sets a property. It stands for its properties
// until one is set by a later declaration.
func AffectedByAll(name string) bool {
	return name != "all" && name != "direction" && name != "unicode-bidi" && !strings.HasPrefix(name, "--")
}

func WithoutAll(list []Declaration) []Declaration {
	return slices.DeleteFunc(list, func(d Declaration) bool { return d.Name == "all" || AffectedByAll(d.Name) })
}
