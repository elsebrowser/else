package style

import (
	"github.com/elsebrowser/else/internal/lib/memo"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// During the initial cascade, note the elements whose selectors match
// layout-dependent rules, lengths or scroll timelines. Descendants inherit
// from those elements, so only the outermost affected subtrees need a visit.
type containerProbe struct {
	hints     *memo.Hints
	inventory [32]byte
	page      *Moving
	nodes     map[*html.Node][]queryResult // nil list for lengths, scroll timelines and pseudos
	root      *Computed
	full      bool
	remeasure bool
	markers   bool
	limited   bool
	budget    int
}

// queryResult records a condition on an ancestor, evaluated before the
// element gets its own style.
type queryResult struct {
	query   string
	matched bool
}

func (p *containerProbe) add(n *html.Node) {
	p.record(n, "", false)
}

func (p *containerProbe) record(n *html.Node, query string, matched bool) {
	if p.nodes == nil {
		p.nodes = make(map[*html.Node][]queryResult)
	}
	if query == "" {
		p.nodes[n] = nil
	} else if list, ok := p.nodes[n]; !ok || list != nil {
		p.nodes[n] = append(list, queryResult{query, matched})
	}
}

// EndProbe releases the initial render's dependency list before the compiled
// rules can be shared by other layouts.
func (cache *RenderCache) EndProbe() {
	if p := cache.probe; p != nil {
		p.page.a.probe = nil
		cache.probe = nil
	}
}

// RestyleContainers applies fresh measurements before committing motion.
// If ok is false the caller must replace the map with a full cascade.
// Otherwise changed reports whether another measurement might be needed.
func (cache *RenderCache) RestyleContainers(styles Map, metrics map[*html.Node]ContainerMetrics) (changed, ok bool) {
	p := cache.probe
	if p == nil {
		return false, false
	}
	a := p.page.a
	// Clearance and padding belong to ancestors, even when only a
	// descendant matches a query.
	for n, m := range metrics {
		if m.PaddingBasis != a.metrics[n].PaddingBasis || m.FloatBands != a.metrics[n].FloatBands {
			cache.EndProbe()
			return false, false
		}
	}
	if p.full || p.budget <= 0 || a.initials != nil || a.budget <= 0 {
		cache.EndProbe()
		return false, false
	}
	// An element can query its own size for a pseudo-element. During
	// nested measurements, skip branches whose entire chain is unchanged.
	dirty := make(map[*html.Node]bool)
	if a.metrics == nil {
		p.root = a.root
	}
	check := resolver{metrics: metrics, root: p.root, width: a.width, height: a.height, useSystem: a.useSystem, budget: p.budget}
	defer func() { check.faces.Close() }()
	for n, queries := range p.nodes {
		if _, ok := styles[n]; !ok {
			continue
		}
		if !metricsChanged(n, a.metrics, metrics) {
			continue
		}
		// A width can change without crossing a breakpoint. If an
		// ancestor changes style, its whole subtree runs anyway.
		if queries == nil {
			dirty[n] = true
			continue
		}
		for _, q := range queries {
			matched := check.containerMatches(n.Parent, nil, q.query, styles)
			if check.budget <= 0 {
				cache.EndProbe()
				return false, false
			}
			if matched != q.matched {
				dirty[n] = true
				break
			}
		}
	}
	var again []Restyle
nodes:
	for n := range dirty {
		if n.Parent == nil || n.Parent.Type != html.ElementNode {
			cache.EndProbe()
			return false, false
		}
		for up := range n.Ancestors() {
			if dirty[up] {
				continue nodes
			}
			if up.Namespace == "svg" && styles[up].Display == None {
				cache.EndProbe()
				return false, false
			}
		}
		// A branch wholly inside one tree can reuse its existing selector
		// scope. Keep the full walk for nested roots and slot assignments.
		if a.scopes != nil {
			scope := a.scopes[n]
			for child := range n.Descendants() {
				if child.Type == html.ElementNode && a.scopes[child] != scope {
					cache.EndProbe()
					return false, false
				}
			}
		}
		again = append(again, Restyle{Node: n})
	}
	a.metrics = metrics
	if len(again) == 0 {
		return false, true
	}
	// A new display value can hide an entire branch. Remove the old
	// descendants, pseudo-elements and tentative animation state first.
	// Removing an unmarked item can still renumber a later marker.
	var items map[*html.Node]bool
	if p.markers || len(a.counterContent) != 0 {
		items = make(map[*html.Node]bool)
	}
	// Detached branches cannot resize their ancestors, but their
	// overflow can change scroll queries and timelines.
	p.remeasure = false
	for n := range metrics {
		if styles[n].AnchorContainer || styles[n].StateContainer || styles[n].SelfScrollTimeline {
			p.remeasure = true
			break
		}
	}
	for _, r := range again {
		if !detachedBranch(styles[r.Node]) {
			p.remeasure = true
		}
		for n := range r.Node.Descendants() {
			p.remove(styles, n, items)
		}
		p.remove(styles, r.Node, items)
	}
	if !p.full {
		p.page.run(styles, again)
		for _, r := range again {
			if !detachedBranch(styles[r.Node]) {
				p.remeasure = true
			}
			p.check(styles, r.Node, items)
			for n := range r.Node.Descendants() {
				p.check(styles, n, items)
			}
		}
	}
	if p.full || a.budget <= 0 || a.initials != nil {
		cache.EndProbe()
		return false, false
	}
	return p.remeasure, true
}

func detachedBranch(c Computed) bool {
	return c.Display == None || c.Detached() && !c.Contents
}

func metricsChanged(n *html.Node, old, current map[*html.Node]ContainerMetrics) bool {
	if old == nil {
		return true
	}
	for up := n; up != nil; up = up.Parent {
		before, had := old[up]
		after, has := current[up]
		if had != has || before != after {
			return true
		}
	}
	return false
}

// Counter and quote changes can affect later siblings outside the subtree.
func (p *containerProbe) check(m Map, n *html.Node, items map[*html.Node]bool) {
	c, ok := m[n]
	// A container inside the branch or an anchor used outside it
	// can change measurements even when the branch stays out of flow.
	if c.SizeContainer || c.AnchorContainer || c.StateContainer || c.SelfScrollTimeline || c.Anchor != nil {
		p.remeasure = true
	}
	if items != nil && items[n] != (ok && countsItem(c, n)) {
		p.full = true
	}
	if m.numbered(n) || m[n].Behind != nil || n.DataAtom == atom.Q {
		p.full = true
	}
}

func countsItem(c Computed, n *html.Node) bool {
	return c.Display != None && !c.Contents && (c.ListItem || n.DataAtom == atom.Ol || n.DataAtom == atom.Ul || n.DataAtom == atom.Dir || n.DataAtom == atom.Menu)
}

func (p *containerProbe) remove(m Map, n *html.Node, items map[*html.Node]bool) {
	c, ok := m[n]
	if !ok {
		return
	}
	if items != nil && countsItem(c, n) {
		items[n] = true
	}
	p.check(m, n, nil)
	for _, pseudo := range []*html.Node{c.Before, c.After} {
		if pseudo != nil {
			for child := range pseudo.ChildNodes() {
				delete(m, child)
			}
		}
	}
	delete(p.nodes, n)
	m.forget(n)
	delete(m, n)
	a := p.page.a
	delete(a.boxless, n)
	if clock := a.motion; clock != nil {
		for _, pseudo := range movingParts {
			delete(clock.next, part{clock.node(n), pseudo})
		}
	}
}
