package selector

import (
	"errors"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
)

// nthList separates the An+B formula from the selectors after an of keyword.
func nthList(s string) (formula, list string, filtered bool) {
	for i := 1; i+2 <= len(s); i++ {
		if strings.IndexByte(" \t\f\n\r", s[i-1]) < 0 || !strings.EqualFold(s[i:i+2], "of") {
			continue
		}
		// The keyword ends at the first byte that cannot continue a name.
		if name, rest := syntax.Identifier(s[i:]); len(name) == 2 {
			return s[:i], rest, true
		}
	}
	return s, "", false
}

type positionTest struct {
	cache           nodeCache[int]
	of              []selector
	step, base      int
	reverse, ofType bool
}

func (p *positionTest) parse(raw string) bool {
	s := syntax.ASCIILower(syntax.TrimSelector(raw))
	switch s {
	case "odd":
		s = "2n+1"
	case "even":
		s = "2n"
	}
	a, b, hasN := strings.Cut(s, "n")
	if !hasN {
		a, b = "0", a
	} else {
		switch a {
		case "", "+":
			a = "1"
		case "-":
			a = "-1"
		}
		// Spaces are only allowed around the sign between the two terms.
		if b = syntax.TrimSelector(b); b == "" {
			b = "0"
		} else if b[0] != '+' && b[0] != '-' {
			return false
		} else {
			b = b[:1] + syntax.TrimSelector(b[1:])
		}
	}
	// A number out of range is parsed as the nearest in it.
	step, e1 := strconv.ParseInt(a, 10, 32)
	base, e2 := strconv.ParseInt(b, 10, 32)
	p.step, p.base = int(step), int(base)
	return (e1 == nil || errors.Is(e1, strconv.ErrRange)) && (e2 == nil || errors.Is(e2, strconv.ErrRange))
}

// Keep one position per group of siblings. Short walks (in particular
// :first-child and :last-child) never need to allocate a map.
const positionStride = 8

func (p *positionTest) matches(n *html.Node, budget *int) bool {
	eligible := func(node *html.Node) bool {
		if node.Type != html.ElementNode || p.ofType && (node.Data != n.Data || node.Namespace != n.Namespace) {
			return false
		}
		for _, sel := range p.of {
			if sel.Matches(node, budget) {
				return true
			}
		}
		return len(p.of) == 0
	}
	if !eligible(n) {
		return false
	}
	// Record the start of each complete group we walk. Backfilling also
	// amortises reverse counts when candidates arrive in document order.
	var starts []*html.Node
	start := n
	index := 1
	for sibling := n; ; {
		if p.reverse {
			sibling = sibling.NextSibling
		} else {
			sibling = sibling.PrevSibling
		}
		if sibling == nil {
			break
		}
		*budget--
		if *budget < 0 {
			return false
		}
		if eligible(sibling) {
			if prev, ok := p.cache.lookup(sibling); ok {
				index += prev
				break
			}
			if p.cache.owner != nil && index%positionStride == 0 {
				starts = append(starts, start)
				start = sibling
			}
			index++
			if p.step <= 0 && index > p.base {
				return false
			}
		}
	}
	if *budget >= 0 {
		for i, node := range starts {
			p.cache.store(node, index-i*positionStride)
		}
	}
	diff := index - p.base
	return diff == 0 || p.step != 0 && diff%p.step == 0 && diff/p.step >= 0
}
