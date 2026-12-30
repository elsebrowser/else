package selector

import (
	"iter"

	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// hideVisited makes every link unvisited, as scripts see them.
func (p *compound) hideVisited() {
	if p.visited {
		p.inactive = true
	} else if p.unvisited {
		p.link, p.unvisited = true, false
	}
}

func (s selector) HideVisited() { s.compounds((*compound).hideVisited) }

// Visited reports whether a selector is about links that have been visited.
func (s selector) Visited() (found bool) {
	s.compounds(func(p *compound) { found = found || p.visited })
	return found
}

// Bind :scope once per query, including nested selector lists.
// A document scope defaults to the document element, as in stylesheets.
func (s selector) bind(root *html.Node, cache *Cache) {
	s.compounds(func(p *compound) {
		if p.scoped && root.Type == html.ElementNode {
			p.scope = root
		}
		p.hideVisited()
		for i := range p.positions {
			p.positions[i].cache.owner = cache
		}
	})
}

// Query evaluates a selector list against candidate nodes in iteration order.
// The second result distinguishes unsupported selectors from an empty match.
func Query(root *html.Node, query string, candidates iter.Seq[*html.Node], first bool) ([]*html.Node, bool) {
	return QueryInTree(root, nil, nil, query, candidates, first)
}

// QueryInTree gives DOM queries inside a detached shadow root a virtual
// parent for :host without connecting the trees seen by script.
func QueryInTree(root, shadow, host *html.Node, query string, candidates iter.Seq[*html.Node], first bool) ([]*html.Node, bool) {
	var selectors []selector
	var cache Cache
	query, balanced := closeSelector(query)
	if !balanced {
		return nil, false
	}
	for _, part := range syntax.SelectorList(query) {
		sel, ok := parseSelector(part, nil)
		if !ok {
			return nil, false
		}
		sel.bind(root, &cache)
		if host != nil {
			tree := NewTree(shadow, nil, 1)
			tree.queryHost = host
			sel.bindTree(tree)
		}
		selectors = append(selectors, sel)
	}
	var found []*html.Node
	budget := 1_000_000
	for n := range candidates {
		if budget <= 0 {
			break
		}
		for _, sel := range selectors {
			if sel.Matches(n, &budget) {
				found = append(found, n)
				if first {
					return found, true
				}
				break
			}
		}
	}
	return found, true
}

func QueryAll(root *html.Node, query string) []*html.Node {
	found, _ := Query(root, query, root.Descendants(), false)
	return found
}
