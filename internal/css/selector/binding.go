package selector

import (
	"slices"

	"golang.org/x/net/html"
)

// Sheet prepares selectors for one stylesheet and its tree.
type Sheet struct {
	tree       *Tree
	namespaces map[string]string
	cache      *Cache
	missing    func(string) bool
	buffer     selectorBuffer
	shared     *Shared
	// Unvisited is for a sheet whose styles scripts read, to which every link
	// is unvisited.
	Unvisited bool
}

// Shared holds selectors reused by shadow sheets in one document.
type Shared struct {
	rules map[string]*sharedSelector
}

// NewSheet prepares selectors for a stylesheet. Only shadow sheets without
// namespaces can reuse selectors across trees.
func NewSheet(tree *Tree, namespaces map[string]string, cache *Cache, missing func(string) bool, shared *Shared) Sheet {
	sheet := Sheet{tree: tree, namespaces: namespaces, cache: cache, missing: missing, shared: shared}
	if tree == nil {
		sheet.buffer = newSelectorBuffer()
	}
	return sheet
}

// A sharedSelector belongs to repeated copies of a shadow stylesheet.
// Its compounds are bound to the tree that used it most recently.
type sharedSelector struct {
	selector
	tree *Tree
}

// Bound associates a selector with a stylesheet tree and optional @scope.
type Bound struct {
	selector
	tree   *Tree
	shared *sharedSelector
	scope  *Scope
	scoped []*compound // each :scope in the selector
}

func (sheet *Sheet) bind(sel selector) {
	if sheet.tree != nil {
		sel.bindTree(sheet.tree)
	}
}

// Parse borrows scratch space until the next call. Call Retain for each
// selector that survives document filtering.
func (sheet *Sheet) Parse(text string, scope *Scope) (Bound, bool) {
	if sheet.shared != nil && scope == nil {
		if known := sheet.shared.rules[text]; known != nil {
			return Bound{selector: known.selector, tree: sheet.tree, shared: known}, true
		}
	}
	sel, ok := sheet.buffer.parse(text, sheet.namespaces)
	if !ok {
		return Bound{}, false
	}
	sheet.bind(sel)
	b := Bound{selector: sel, tree: sheet.tree, scope: scope}
	// Shared sheets use independent storage even before candidate filtering.
	if sheet.shared != nil && scope == nil && !sel.needsTreePreparation() {
		b.shared = &sharedSelector{sel, sheet.tree}
		if sheet.shared.rules == nil {
			sheet.shared.rules = make(map[string]*sharedSelector)
		}
		sheet.shared.rules[text] = b.shared
	}
	return b, true
}

// Retain detaches the selector from scratch storage before taking pointers
// to its :scope tests or binding its caches.
func (sheet *Sheet) Retain(b *Bound) {
	b.selector = sheet.buffer.retain(b.selector)
	if b.scope != nil {
		b.collectScopes(&b.scoped)
	}
	sheet.cache.prepare(b.selector, sheet.missing)
}

// ForTree binds shared compounds for pointer checks. The result is valid
// until another tree uses the same selector.
func (b *Bound) ForTree() selector {
	if b.shared != nil && b.shared.tree != b.tree {
		b.selector.bindTree(b.tree)
		b.shared.tree = b.tree
	}
	return b.selector
}

// Match returns the distance to the nearest matching scope root.
// Unscoped selectors skip the ancestor walk.
func (b *Bound) Match(n *html.Node, budget *int) (int, bool) {
	sel := b.ForTree()
	if b.scope == nil {
		return 0, sel.Matches(n, budget)
	}
	for _, root := range b.scope.find(n, budget) {
		setScopes(b.scoped, root.node)
		if sel.Matches(n, budget) {
			return root.hops, true
		}
	}
	return 0, false
}

// AddPseudoElement counts a non-universal pseudo-element selector.
func (b *Bound) AddPseudoElement() { b.specificity++ }

// AddPseudoClass counts a pseudo-class matched on a generated box.
func (b *Bound) AddPseudoClass() { b.specificity += 1 << 8 }

func (b Bound) Specificity() int { return b.specificity }

// PointerParts is that of the selector. A scope that depends on the pointer
// can change what any part matches.
func (b Bound) PointerParts() (at []int, scan bool) {
	at, scan = b.selector.PointerParts()
	for s := b.scope; s != nil; s = s.outer {
		for _, sel := range slices.Concat(s.start, s.end) {
			if parts, _ := sel.PointerParts(); parts != nil {
				return []int{len(b.parts) - 1}, true
			}
		}
	}
	return at, scan || b.scope != nil && at != nil
}

func (b Bound) Scoped() bool           { return b.scope != nil }
func (b Bound) ShadowRoot() *html.Node { return b.tree.ShadowRoot() }
