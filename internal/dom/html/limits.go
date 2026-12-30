package html

import (
	"bytes"
	"fmt"
	"io"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/resource"
	"golang.org/x/net/html"
)

// Provisional budgets for a single document.
var (
	MaxNodes = resource.MaxNodes
	MaxDepth = 256
	MaxLinks = 10_000
)

// A few MiB of short tags can allocate a much larger DOM before checkTree
// gets a chance to run. Only tokenise separately if the input could exceed
// the budget. Literal '<' characters in raw text do not count as tags.
const maxMarkupTokens = resource.MaxNodes

func checkMarkup(body []byte) error {
	if len(body) <= maxMarkupTokens || bytes.Count(body, []byte("<")) <= maxMarkupTokens {
		return nil
	}
	z := html.NewTokenizer(bytes.NewReader(body))
	remaining := maxMarkupTokens
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return nil
			}
			return z.Err()
		case html.TextToken:
			continue
		default:
			if remaining == 0 {
				return fmt.Errorf("document exceeds %d HTML markup tokens", maxMarkupTokens)
			}
			remaining--
		}
	}
}

// CheckTree verifies document limits before extraction or script-driven layout.
// Count all descendants of the document, with the html element at depth one.
func CheckTree(doc *html.Node) error {
	nodes := 0
	var visit func(*html.Node, int, int, int) error
	visit = func(parent *html.Node, depth, light, composed int) error {
		for n := range parent.ChildNodes() {
			nodes++
			if nodes > MaxNodes {
				return fmt.Errorf("document exceeds %d DOM nodes", MaxNodes)
			}
			// Composition represents each shadow root with an internal
			// wrapper. It counts toward the node budget but adds no element.
			next, host := depth+1, light
			if n.Type == html.ElementNode && n.Data == state.ShadowRoot {
				next, host = depth, depth
			} else if n.Type == html.ElementNode && (depth > MaxDepth || composed > 3*MaxDepth) {
				return fmt.Errorf("document exceeds %d nested elements", MaxDepth)
			}
			// Assigned children are the host's own light children. Bound
			// traversal too, allowing a root and slot per host.
			if host > 0 && (state.HasAssignedNodes(n) || state.IsUnassignedContainer(n)) {
				next = host
			}
			if err := visit(n, next, host, composed+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(doc, 1, 0, 1)
}
