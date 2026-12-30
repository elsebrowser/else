package selector

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// A cascade can test many :lang() selectors on the same element. Share
// the ancestor walk only for consecutive tests, never across cascades.
type languageCache struct {
	node *html.Node
	tag  string
}

func (c *languageCache) lookup(n *html.Node, budget *int) string {
	if c == nil {
		return state.Language(n, budget)
	}
	if c.node != n {
		c.node, c.tag = n, state.Language(n, budget)
	}
	return c.tag
}

// languageMatches applies the extended filtering of RFC 4647. Subtags may be
// skipped until a single letter begins an extension.
func languageMatches(want, tag string) bool {
	if want == "" || tag == "" {
		return want == tag
	}
	for subtag := range strings.SplitSeq(tag, "-") {
		if len(subtag) > 8 {
			return false
		}
	}
	primary, rest, more := strings.Cut(want, "-")
	first, tail, left := strings.Cut(tag, "-")
	if primary != "*" && syntax.ASCIILower(primary) != syntax.ASCIILower(first) {
		return false
	}
	for more {
		primary, rest, more = strings.Cut(rest, "-")
		if primary == "*" {
			continue
		}
		for {
			if !left {
				return false
			}
			first, tail, left = strings.Cut(tail, "-")
			if syntax.ASCIILower(first) == syntax.ASCIILower(primary) {
				break
			}
			if len(first) == 1 {
				return false
			}
		}
	}
	return true
}
