package selector

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/shadow"
	dom "github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

func (a attribute) matchesNode(n *html.Node) bool {
	folds := !a.strict && !a.fold && n.Namespace == "" && foldedAttributes[a.name]
	for _, attr := range n.Attr {
		// Only elements outside HTML documents have attributes in mixed case.
		if (attr.Key == a.written || attr.Key == a.name && n.Namespace == "") && (a.namespace == nil || attr.Namespace == *a.namespace) {
			// Only HTML's own attributes ignore case without being asked to.
			own := a
			own.fold = a.fold || folds && attr.Namespace == ""
			if own.matches(attr.Val) {
				return true
			}
		}
	}
	return false
}

func (a attribute) matches(value string) bool {
	want := a.value
	if a.fold {
		value, want = syntax.ASCIILower(value), syntax.ASCIILower(want)
	}
	switch a.operator {
	case "":
		return true
	case "=":
		return value == want
	case "|=":
		return value == want || strings.HasPrefix(value, want+"-")
	case "^=":
		return want != "" && strings.HasPrefix(value, want)
	case "$=":
		return want != "" && strings.HasSuffix(value, want)
	case "*=":
		return want != "" && strings.Contains(value, want)
	case "~=":
		for token := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f' }) {
			if token == want {
				return true
			}
		}
	}
	return false
}

func (p *compound) classValue(n *html.Node) string {
	value, _ := dom.Attr(n, "class")
	return value
}

func (p *compound) matchesClasses(n *html.Node) bool {
	if p.classLists != nil {
		names, ok := p.classLists.lookup(n)
		if !ok {
			names = strings.Fields(p.classValue(n))
			p.classLists.store(n, names)
		}
		for _, class := range p.classes {
			if !slices.Contains(names, class) {
				return false
			}
		}
		return true
	}
	// Standalone queries and shared selector indexes have no cascade cache.
	value := p.classValue(n)
	for _, class := range p.classes {
		if !hasClass(value, class) {
			return false
		}
	}
	return true
}

func hasClass(value, class string) bool {
	// For a single test, split only to verify a possible word match.
	if !strings.Contains(value, class) {
		return false
	}
	for name := range strings.FieldsSeq(value) {
		if name == class {
			return true
		}
	}
	return false
}

func (p *compound) matches(n *html.Node, budget *int) bool {
	return p.matchLink(n, budget, true)
}

func (p *compound) matchLink(n *html.Node, budget *int, allowVisited bool) bool {
	if t := p.tree; t != nil {
		if n == t.host() {
			return p.featureless(n, budget) > 0
		}
		if !t.any && t.queryHost == nil && t.of[n] != t.root {
			return false
		}
	}
	if n.Type == html.DocumentNode {
		// It can only be the root of a scope.
		return len(p.hosts) == 0 && p.featureless(n, budget) > 0
	}
	if n.Type != html.ElementNode || p.namespace != nil && *p.namespace != n.Namespace || p.tag != "" && !(n.Data == p.tag || syntax.ASCIILower(n.Data) == syntax.ASCIILower(p.tag)) {
		return false
	}
	if p.inactive || len(p.hosts) > 0 {
		return false
	}
	for _, state := range p.states {
		if !stateMatches(n, state, budget) {
			return false
		}
	}
	if p.checked && !formstate.Matches(n, "checked", budget) {
		return false
	}
	if p.link || p.visited || p.unvisited {
		href, ok := dom.Attr(n, "href")
		if !ok || (n.Data != "a" && n.Data != "area" && n.Data != "link") {
			return false
		}
		// Only a link to the page itself is known to have been visited.
		// History must not affect styles.
		if self := allowVisited && strings.TrimSpace(href) == ""; p.visited && !self || p.unvisited && self {
			return false
		}
	}
	if p.scoped && p.scope != nil && p.scope != n {
		return false
	}
	if (p.root || p.scoped && p.scope == nil) && (n.Parent == nil || n.Parent.Type != html.DocumentNode) {
		return false
	}
	if p.id != "" && p.id != dom.ElementID(n) {
		return false
	}
	for _, a := range p.attributes {
		if !a.matchesNode(n) {
			return false
		}
	}
	if len(p.classes) > 0 && !p.matchesClasses(n) {
		return false
	}
	for _, prefix := range p.prefixes {
		value := p.classValue(n)
		found := false
		for name := range strings.FieldsSeq(value) {
			// What follows the prefix must not be another separator.
			rest, ok := strings.CutPrefix(name, prefix)
			found = found || ok && rest != "" && rest[0] != '-'
		}
		if !found {
			return false
		}
	}
	for _, levels := range p.headings {
		level := HeadingLevel(n, budget)
		if level == 0 || levels != nil && !slices.Contains(levels, level) {
			return false
		}
	}
	for _, ranges := range p.languages {
		tag := p.lang.lookup(n, budget)
		if !slices.ContainsFunc(ranges, func(want string) bool { return languageMatches(want, tag) }) {
			return false
		}
	}
	for _, dir := range p.directions {
		if dom.Direction(n, budget) != dir {
			return false
		}
	}
	for i := range p.positions {
		if !p.positions[i].matches(n, budget) {
			return false
		}
	}
	for i := range p.functions {
		fn := &p.functions[i]
		if found, known := fn.cache.lookup(n); known {
			if !found {
				return false
			}
			continue
		}
		var found bool
		for _, opt := range fn.options {
			if fn.name == "has" {
				found = relative(opt.parts, n, budget)
			} else if fn.name == "has-slotted" {
				for c := range shadow.FlattenedNodes(n) {
					if found = opt.Matches(c, budget); found {
						break
					}
				}
			} else {
				found = opt.Matches(n, budget)
			}
			if *budget < 0 {
				return false
			}
			if found {
				break
			}
		}
		if *budget > 0 {
			fn.cache.store(n, found)
		}
		if found == (fn.name == "not") {
			return false
		}
	}
	return true
}

// :has() starts at the subject and follows each combinator forwards.
func relative(parts []compound, n *html.Node, budget *int) bool {
	p := &parts[0]
	test := func(candidate *html.Node) bool {
		*budget--
		return *budget >= 0 && p.matches(candidate, budget) && (len(parts) == 1 || relative(parts[1:], candidate, budget))
	}
	if p.relation == '+' || p.relation == '~' {
		for next := n.NextSibling; next != nil && *budget > 0; next = next.NextSibling {
			if test(next) {
				return true
			}
			if p.relation == '+' && next.Type == html.ElementNode {
				break
			}
		}
		return false
	}
	nodes := n.Descendants()
	if p.relation == '>' && p.tree == nil {
		nodes = n.ChildNodes()
	}
	for child := range nodes {
		// A child may sit deeper, inside the slot of another tree.
		if p.relation == '>' && p.tree != nil && p.tree.parent(child) != n {
			continue
		}
		if p.tree != nil && p.tree.any && p.tree.of[child] != p.tree.of[n] {
			continue
		}
		if test(child) {
			return true
		}
		if *budget <= 0 {
			break
		}
	}
	return false
}

func (s selector) Matches(n *html.Node, budget *int) bool {
	return matches(s.parts, n, budget)
}

func matches(parts []compound, n *html.Node, budget *int) bool {
	return matchLinks(parts, n, budget, true)
}

// Only the closest link to the subject may match as visited.
func isLink(n *html.Node) bool {
	if n.Data != "a" && n.Data != "area" && n.Data != "link" {
		return false
	}
	_, ok := dom.Attr(n, "href")
	return ok
}

func matchLinks(parts []compound, n *html.Node, budget *int, allowVisited bool) bool {
	last := len(parts) - 1
	*budget--
	if *budget < 0 || n == nil || !parts[last].matchLink(n, budget, allowVisited) {
		return false
	}
	if last == 0 {
		return true
	}
	if parts[last].relation == '+' || parts[last].relation == '~' {
		for prev := n.PrevSibling; prev != nil && *budget > 0; prev = prev.PrevSibling {
			*budget--
			if prev.Type == html.ElementNode {
				if matchLinks(parts[:last], prev, budget, false) {
					return true
				}
				if parts[last].relation == '+' {
					break
				}
			}
		}
		return false
	}
	switch parts[last].relation {
	case 'p':
		t := parts[last-1].tree
		return t != nil && t.part(parts[:last], parts[last].names, n, budget)
	case 's':
		slot := parts[last-1].tree.slot(n)
		return slot != nil && matches(parts[:last], slot, budget)
	}
	up := func(n *html.Node) *html.Node {
		if t := parts[last].tree; t != nil {
			return t.parent(n)
		}
		return n.Parent
	}
	for parent := up(n); parent != nil && *budget > 0; parent = up(parent) {
		allowVisited = allowVisited && !isLink(n)
		n = parent
		if matchLinks(parts[:last], parent, budget, allowVisited) {
			return true
		}
		if parts[last].relation == '>' {
			break
		}
	}
	return false
}

// HeadingLevel is a heading's level, or 0 for any other element. Attributes
// on it and around it can move it down.
func HeadingLevel(n *html.Node, budget *int) int {
	if n.Namespace != "" || len(n.Data) != 2 || n.Data[0] != 'h' || n.Data[1] < '1' || n.Data[1] > '6' {
		return 0
	}
	level := int(n.Data[1] - '0')
	for p := n; p != nil && *budget > 0; p = dom.TreeParent(p) {
		*budget--
		offset, _ := dom.Attr(p, "headingoffset")
		if by, err := value.WholeNumber(strings.TrimSpace(offset)); err == nil {
			level += min(max(by, 0), 8)
		}
		if _, reset := dom.Attr(p, "headingreset"); reset {
			break
		}
	}
	return min(level, 9)
}
