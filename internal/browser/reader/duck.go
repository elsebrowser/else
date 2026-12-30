package reader

import (
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Else's address bar uses the HTML site. The full site marks the same
// fields with data-testid attributes.
func duckResults(s *content.Search, root *html.Node, base *url.URL) {
	seen := map[string]bool{}
	for card := range root.Descendants() {
		kind := attr(card, "data-testid")
		if skip(card) || sponsored(card) || class(card, "result--ad") {
			continue
		}
		if kind == "ai-answer" || kind == "duckassist" || class(card, "duckassist") {
			extractOverview(s, card, base)
			continue
		}
		if !class(card, "result") && kind != "result" {
			continue
		}
		var item content.SearchResult
		for n := range card.Descendants() {
			switch {
			case n.DataAtom == atom.A && (class(n, "result__a") || attr(n, "data-testid") == "result-title-a"):
				u := weburl.ResolveLink(base, base, attr(n, "href"))
				if u == nil || u.User != nil || weburl.SameOrigin(u, base) {
					continue
				}
				if strings.EqualFold(u.Hostname(), "duckduckgo.com") && (u.Path == "/y.js" || u.Path == "/l/") {
					continue
				}
				item.URL, item.Title = u.String(), searchText(n)
			case class(n, "result__snippet") || attr(n, "data-result") == "snippet" || attr(n, "data-testid") == "result-snippet":
				item.Description = searchText(n)
			}
		}
		if item.URL != "" && item.Title != "" && !seen[item.URL] {
			seen[item.URL] = true
			s.Results = append(s.Results, item)
		}
	}
}
