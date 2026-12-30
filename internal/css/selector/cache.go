package selector

import (
	"slices"

	"golang.org/x/net/html"
)

// Cache owns the answers valid for one pass over an unchanged DOM.
// Queries get a fresh cache. Compiled rules reuse theirs between passes.
type Cache struct {
	classes nodeCache[[]string]
	lang    languageCache
	tables  []interface{ reset() }
}

func (c *Cache) Reset() {
	c.lang = languageCache{}
	for _, table := range c.tables {
		table.reset()
	}
}

// Each test owns its table, so the node alone identifies a result. Register
// it on the first write, leaving untested selectors allocation-free.
type nodeCache[V any] struct {
	owner  *Cache
	values map[*html.Node]V
}

func (c *nodeCache[V]) reset() { clear(c.values) }

func (c *nodeCache[V]) lookup(n *html.Node) (V, bool) {
	if c.values == nil {
		var zero V
		return zero, false
	}
	v, ok := c.values[n]
	return v, ok
}

func (c *nodeCache[V]) store(n *html.Node, value V) {
	if c.owner == nil {
		return
	}
	if c.values == nil {
		c.values = make(map[*html.Node]V)
		c.owner.tables = append(c.owner.tables, c)
	}
	c.values[n] = value
}

// needsTreePreparation reports whether a shared shadow rule would need
// different function options or cached matches in another tree.
func (s selector) needsTreePreparation() bool {
	found := false
	s.compounds(func(p *compound) {
		for _, fn := range p.functions {
			found = found || fn.name == "has" || p.tree == nil || p.tree.host() == nil
		}
	})
	return found
}

func usesScope(options []selector) bool {
	for _, opt := range options {
		found := false
		opt.compounds(func(p *compound) { found = found || p.scoped })
		if found {
			return true
		}
	}
	return false
}

// prepare binds retained selectors to this pass's caches. The caller
// records missing document keys so later edits can invalidate the sheet.
func (c *Cache) prepare(s selector, missing func(string) bool) {
	s.compounds(func(p *compound) {
		// Rules in this cascade share the DOM and its case matching mode.
		if len(p.classes) > 0 {
			c.classes.owner = c
			p.classLists = &c.classes
		}
		if len(p.languages) > 0 {
			p.lang = &c.lang
		}
		for i := range p.positions {
			test := &p.positions[i]
			// Filters can change when :scope moves or a shared shadow rule
			// is rebound to another tree.
			if len(test.of) == 0 || p.tree == nil && !usesScope(test.of) {
				test.cache.owner = c
			}
		}
		for i := range p.functions {
			fn := &p.functions[i]
			// Specificity is already fixed. A branch requiring a tag,
			// class or ID absent from the document can never match.
			// Keep unmatched options for a featureless shadow host:
			// :not(.absent) must not match the host either.
			if p.tree == nil || p.tree.host() == nil {
				fn.options = slices.DeleteFunc(fn.options, func(opt selector) bool {
					for j := range opt.parts {
						if missing(opt.parts[j].indexKey()) {
							return true
						}
					}
					return false
				})
			}
			ancestorList := p.tree == nil && p != &s.parts[len(s.parts)-1] && (fn.name == "is" || fn.name == "where")
			if fn.name != "has" && !ancestorList {
				continue
			}
			if !usesScope(fn.options) {
				fn.cache.owner = c
			}
		}
	})
}
