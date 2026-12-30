package selector

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Scope is an @scope rule of one sheet, with its selectors parsed.
type Scope struct {
	start, end []selector
	scoped     []*compound // each :scope in start, which is the outer root
	limits     []*compound // each :scope in end, which is this rule's root
	outer      *Scope
	owner      *html.Node // the root when there is no start
	tree       *Tree

	node  *html.Node // the element that roots was found for
	roots []scopeRoot
}

// scopeRoot is one element that an @scope rule applies below.
type scopeRoot struct {
	node *html.Node
	hops int
}

// collectScopes finds each :scope in a selector.
func (s selector) collectScopes(out *[]*compound) {
	s.compounds(func(p *compound) {
		if p.scoped {
			*out = append(*out, p)
		}
	})
}

func setScopes(scoped []*compound, root *html.Node) {
	for _, p := range scoped {
		p.scope = root
	}
}

// Scope prepares an @scope rule and those around it. It is nil when a
// selector is not valid, which drops the rules inside.
func (sheet *Sheet) Scope(s *parser.Scope, n *html.Node) *Scope {
	r := &Scope{tree: sheet.tree}
	if s.Parent != nil {
		if r.outer = sheet.Scope(s.Parent, n); r.outer == nil {
			return nil
		}
	}
	list := func(src string, scoped *[]*compound) (out []selector, ok bool) {
		if src == "" {
			return nil, true
		}
		for _, part := range syntax.SelectorList(src) {
			p := selectorParser{remaining: maxComponents, namespaces: sheet.namespaces}
			sel, ok := p.argument(part, false, false)
			if !ok {
				return nil, false
			}
			sheet.bind(sel)
			if sheet.Unvisited {
				sel.HideVisited()
			}
			sel.collectScopes(scoped)
			sheet.cache.prepare(sel, sheet.missing)
			out = append(out, sel)
		}
		return out, true
	}
	var ok bool
	if r.start, ok = list(s.Start, &r.scoped); !ok {
		return nil
	}
	if r.end, ok = list(s.End, &r.limits); !ok {
		return nil
	}
	if r.start == nil && state.Flagged(n, state.AdoptedState) && n.Parent.DataAtom != atom.Template && sheet.tree.ShadowRoot() == nil {
		// A document that adopts a sheet is the root itself, though no selector
		// matches it.
		for r.owner = n; r.owner.Parent != nil; r.owner = r.owner.Parent {
		}
	} else if r.start == nil {
		for r.owner = state.TreeParent(n); r.owner != nil && r.owner.Parent != nil && r.owner.Type != html.ElementNode; {
			r.owner = r.owner.Parent
		}
	}
	return r
}

func (r *Scope) Reset() {
	for ; r != nil; r = r.outer {
		r.node = nil
	}
}

// above is the parent of a node as the rule's tree sees it.
func (r *Scope) above(n *html.Node) *html.Node {
	if r.tree != nil {
		return r.tree.parent(n)
	}
	return n.Parent
}

// find lists the roots with an element in their scope, the nearest first.
func (r *Scope) find(n *html.Node, budget *int) []scopeRoot {
	if r.node == n {
		return r.roots
	}
	var roots []scopeRoot
	hops := 0
	allowVisited := true
	for root := n; root != nil && *budget > 0; root = r.above(root) {
		*budget--
		if (root.Type == html.ElementNode || root == r.owner) && r.starts(root, budget, allowVisited) && !r.limited(n, root, budget) {
			roots = append(roots, scopeRoot{root, hops})
		}
		allowVisited = allowVisited && !isLink(root)
		hops++
	}
	r.node, r.roots = n, roots
	return roots
}

func (r *Scope) starts(root *html.Node, budget *int, allowVisited bool) bool {
	match := func() bool {
		return r.start == nil && root == r.owner ||
			slices.ContainsFunc(r.start, func(s selector) bool { return matchLinks(s.parts, root, budget, allowVisited) })
	}
	if r.outer == nil {
		return match()
	}
	// Check a simple subject before walking up through enclosing scopes.
	// Otherwise a chain of nested scopes retries every ancestor at every
	// level even when just one element has the required class.
	if len(r.start) == 1 {
		parts := r.start[0].parts
		last := &parts[len(parts)-1]
		if !last.scoped && len(last.functions) == 0 && len(last.positions) == 0 && len(last.hosts) == 0 && !last.matchLink(root, budget, allowVisited) {
			return false
		}
	}
	for _, outer := range r.outer.find(root, budget) {
		if setScopes(r.scoped, outer.node); match() {
			return true
		}
	}
	return false
}

// limited reports whether a limit lies between a root and an element.
func (r *Scope) limited(n, root *html.Node, budget *int) bool {
	if len(r.end) == 0 {
		return false
	}
	setScopes(r.limits, root)
	for ; n != nil && *budget > 0; n = r.above(n) {
		for _, s := range r.end {
			if s.Matches(n, budget) {
				return true
			}
		}
		if n == root {
			break
		}
	}
	return false
}

// ScopeText gives the selectors of an @scope rule in the form scripts read.
// It fails when either is not valid.
func ScopeText(prelude string) (start, end string, ok bool) {
	start, end, ok = parser.ScopePrelude(prelude)
	text := func(src string, relative bool) string {
		if src == "" {
			return ""
		}
		var out []string
		for _, part := range syntax.SelectorList(src) {
			sel := syntax.TrimSelector(part)
			if relative && sel != "" && strings.ContainsAny(sel[:1], ">+~") {
				sel = sel[1:]
			}
			p := selectorParser{remaining: maxComponents}
			if parsed, valid := p.argument(sel, false, false); !valid || len(parsed.parts) == 0 {
				ok = false
				return ""
			}
			out = append(out, complexText(part, selectorParser{}))
		}
		return strings.Join(out, ", ")
	}
	return text(start, false), text(end, true), ok
}
