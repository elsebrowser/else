package selector

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// Keep the key spaces separate so matching doesn't allocate a prefixed
// string for every attribute, ID and class on the page.
type Index struct {
	ids, classes               map[string]string
	tag, attr, href, id, class selectorGroup
}

type selectorGroup map[string][]indexedSelector
type indexedSelector struct {
	text  string
	parts []compound
}

// Split href prefix rules beyond the common https://www. prefix.
const hrefPrefix = 16

func NewIndex(rules []string) *Index {
	idx := &Index{ids: make(map[string]string), classes: make(map[string]string)}
	for _, text := range rules {
		if len(text) > 1 && (text[0] == '.' || text[0] == '#') {
			if _, rest := syntax.IdentPrefix(text[1:]); rest == "" {
				if text[0] == '#' {
					idx.ids[text[1:]] = text
				} else {
					idx.classes[text[1:]] = text
				}
				continue
			}
		}
		for _, part := range syntax.SelectorList(text) {
			sel, ok := parseSelector(part, nil)
			if !ok {
				continue
			}
			last := sel.parts[len(sel.parts)-1]
			group, key := &idx.tag, last.tag
			switch {
			case last.id != "":
				group, key = &idx.id, last.id
			case len(last.classes) > 0:
				group, key = &idx.class, last.classes[0]
			case len(last.attributes) > 0:
				a := last.attributes[0]
				group, key = &idx.attr, a.name
				if a.name == "href" && a.operator == "^=" && !a.fold && len(a.value) >= hrefPrefix {
					group, key = &idx.href, a.value[:hrefPrefix]
				}
			}
			if *group == nil {
				*group = make(selectorGroup)
			}
			(*group)[key] = append((*group)[key], indexedSelector{text, sel.parts})
		}
	}
	return idx
}

type selectorMatcher struct {
	common, site             *Index
	except                   map[string]bool
	commonBudget, siteBudget int
}

// Matcher evaluates both indexes during one traversal. Keep their work
// budgets separate so expensive generic rules cannot starve site rules.
func (idx *Index) Matcher(site *Index, except map[string]bool) func(*html.Node) bool {
	if idx == nil && site == nil {
		return func(*html.Node) bool { return false }
	}
	if idx == nil {
		idx = &Index{}
	}
	if site == nil {
		site = &Index{}
	}
	m := selectorMatcher{idx, site, except, 1_000_000, 1_000_000}
	return m.match
}

func (m *selectorMatcher) test(n *html.Node, rules []indexedSelector, budget *int) bool {
	for _, s := range rules {
		if *budget <= 0 {
			break
		}
		if !m.except[s.text] && matches(s.parts, n, budget) {
			return true
		}
	}
	return false
}

func (m *selectorMatcher) hit(n *html.Node, a, b selectorGroup, key string) bool {
	return m.test(n, a[key], &m.commonBudget) || m.test(n, b[key], &m.siteBudget)
}

func (m *selectorMatcher) enabled(rule string) bool { return rule != "" && !m.except[rule] }

func (m *selectorMatcher) match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	idx, site := m.common, m.site
	if m.hit(n, idx.tag, site.tag, "") || m.hit(n, idx.tag, site.tag, n.Data) {
		return true
	}
	for _, a := range n.Attr {
		if m.hit(n, idx.attr, site.attr, a.Key) {
			return true
		}
		switch a.Key {
		case "href":
			if len(a.Val) >= hrefPrefix && m.hit(n, idx.href, site.href, a.Val[:hrefPrefix]) {
				return true
			}
		case "id":
			if m.enabled(idx.ids[a.Val]) || m.enabled(site.ids[a.Val]) || m.hit(n, idx.id, site.id, a.Val) {
				return true
			}
		case "class":
			for name := range strings.FieldsSeq(a.Val) {
				if m.enabled(idx.classes[name]) || m.enabled(site.classes[name]) || m.hit(n, idx.class, site.class, name) {
					return true
				}
			}
		}
	}
	return false
}
