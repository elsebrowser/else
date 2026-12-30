// Package selector parses, serializes and matches CSS selectors for stylesheets,
// DOM queries and content blocking.
package selector

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

type compound struct {
	states                   []string
	root, inactive, checked  bool
	link, visited, unvisited bool
	scoped, universal        bool
	hosts                    []hostTest
	names                    []string // ::part() names, on the compound after a 'p' relation
	tree                     *Tree    // nil when the page has no shadow tree
	namespace                *string  // nil matches every namespace
	languages                [][]string
	lang                     *languageCache
	directions               []string
	scope                    *html.Node
	tag, id                  string
	classes                  []string
	classLists               *nodeCache[[]string]
	prefixes                 []string // .name-* matches a class that goes on from the prefix
	headings                 [][]int  // each :heading, with the levels it lists if any
	functions                []selectorFunction
	positions                []positionTest
	attributes               []attribute
	// child (>), sibling (+ or ~), descendant (zero), or into another tree:
	// from a host to its parts (p) or from a slot to its assigned nodes (s)
	relation byte
}

// hostTest is a :host or :host-context(), with the argument if it has one.
type hostTest struct {
	arg     *selector
	context bool
}

type selector struct {
	parts       []compound
	specificity int
}

type attribute struct {
	name, value string
	written     string // the name in the case it was written, for foreign elements
	operator    string
	fold        bool
	strict      bool    // written with the s flag
	namespace   *string // nil matches every namespace
}

// No node has this namespace.
const unknownNamespace = "?"

// HTML compares the values of these attributes without regard to case, on
// its own elements, unless the selector says otherwise.
var foldedAttributes = map[string]bool{}

func init() {
	for name := range strings.FieldsSeq(`accept accept-charset align alink axis bgcolor charset checked clear codetype color
		compact declare defer dir direction disabled enctype face frame hreflang http-equiv lang language link media method
		multiple nohref noresize noshade nowrap readonly rel rev rules scope scrolling selected shape target text type valign
		valuetype vlink`) {
		foldedAttributes[name] = true
	}
}

type selectorFunction struct {
	name    string
	options []selector
	cache   nodeCache[bool]
}

type argumentKind byte

const (
	localArgument argumentKind = iota
	relativeArgument
	otherArgument
)

// arguments visits nested selectors. A local argument tests the same
// subject. Relative selectors, position filters and host tests may affect
// other elements even when the argument is a single compound.
func (p *compound) arguments(visit func(opt selector, kind argumentKind)) {
	for _, h := range p.hosts {
		if h.arg != nil {
			visit(*h.arg, otherArgument)
		}
	}
	for _, test := range p.positions {
		for _, opt := range test.of {
			visit(opt, otherArgument)
		}
	}
	for _, fn := range p.functions {
		kind := localArgument
		switch fn.name {
		case "has":
			kind = relativeArgument
		case "has-slotted":
			kind = otherArgument
		}
		for _, opt := range fn.options {
			visit(opt, kind)
		}
	}
}

// compounds visits each compound of a selector and of those in its arguments.
func (s selector) compounds(visit func(*compound)) {
	for i := range s.parts {
		p := &s.parts[i]
		visit(p)
		p.arguments(func(opt selector, _ argumentKind) { opt.compounds(visit) })
	}
}

func (s selector) Inactive() bool {
	return slices.ContainsFunc(s.parts, func(p compound) bool { return p.inactive })
}
