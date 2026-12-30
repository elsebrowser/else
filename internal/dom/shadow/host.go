package shadow

import (
	"strings"

	"golang.org/x/net/html"
)

// CanHost reports whether an HTML element can host a shadow root.
func CanHost(n *html.Node) bool {
	if n.Type != html.ElementNode || n.Namespace != "" {
		return false
	}
	switch n.Data {
	case "article", "aside", "blockquote", "body", "div", "footer", "h1", "h2", "h3", "h4", "h5", "h6", "header", "main", "nav", "p", "section", "span":
		return true
	}
	return strings.Contains(n.Data, "-")
}
