package reader

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func attr(n *html.Node, name string) string {
	v, _ := state.Attr(n, name)
	return v
}

func class(n *html.Node, name string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), name)
}

func skip(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Template, atom.Noscript, atom.Button, atom.Svg:
		return true
	}
	_, hidden := state.Attr(n, "hidden")
	return hidden || attr(n, "aria-hidden") == "true" || attr(n, "role") == "button"
}

// Read the entire snippet, including text clipped by Google's line clamp.
func searchText(n *html.Node) string {
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if skip(n) || sponsored(n) {
			return
		}
		if n.DataAtom == atom.Br || n.DataAtom == atom.Li || n.DataAtom == atom.P {
			b.WriteByte(' ')
		}
		for child := range n.ChildNodes() {
			visit(child)
		}
	}
	visit(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func destination(base *url.URL, link *html.Node) *url.URL {
	href := attr(link, "href")
	if href == "" || strings.HasPrefix(href, "#") {
		return nil
	}
	u := weburl.Resolve(base, href)
	if weburl.SameOrigin(base, u) && u.Path == "/url" {
		raw := u.Query().Get("q")
		if raw == "" {
			raw = u.Query().Get("url")
		}
		u = weburl.Resolve(nil, raw)
	}
	if u == nil || u.User != nil || weburl.SameOrigin(base, u) && u.Path == "/search" {
		return nil
	}
	switch strings.ToLower(u.Hostname()) {
	case "www.googleadservices.com", "googleadservices.com", "ad.doubleclick.net":
		return nil
	}
	if weburl.SameOrigin(base, u) && (u.Path == "/aclk" || u.Path == "/pagead/aclk") {
		return nil
	}
	return u
}

func sponsored(n *html.Node) bool {
	switch attr(n, "id") {
	case "tads", "tadsb", "bottomads":
		return true
	}
	for _, key := range []string{"data-text-ad", "data-ad-slot", "data-pla-slot"} {
		if _, ok := state.Attr(n, key); ok {
			return true
		}
	}
	return strings.EqualFold(attr(n, "aria-label"), "Sponsored") || class(n, "uEierd")
}

// SearchResults takes a snapshot after initial script execution. No source
// document elements or external resources are copied into the reader.
func SearchResults(root *html.Node, base *url.URL) *content.Search {
	if root == nil {
		return nil
	}
	var s content.Search
	switch content.SearchProvider(base) {
	case "Google Search":
		googleResults(&s, root, base)
	case "DuckDuckGo":
		duckResults(&s, root, base)
	default:
		return nil
	}
	if len(s.Results) == 0 {
		return nil
	}
	// Leave space in the 4 MiB renderer header for CSS and metadata.
	if data, err := json.Marshal(&s); err != nil || len(data) > 1<<20 {
		return nil
	}
	return &s
}

func googleResults(s *content.Search, root *html.Node, base *url.URL) {
	var results, overview *html.Node
	for n := range root.Descendants() {
		switch attr(n, "id") {
		case "rso":
			results = n
		case "search":
			if results == nil {
				results = n
			}
		}
		if overview == nil && (class(n, "CKgc1d") || attr(n, "data-attrid") == "AIOverview" || attr(n, "id") == "ai-overview") {
			overview = n
		}
	}
	if results == nil {
		return
	}
	seen := map[string]bool{}
	// A result card can have several linked headings (e.g. sitelinks).
	// Read its snippet only once and only for the primary link.
	cards := map[*html.Node]bool{}
	for h := range results.Descendants() {
		if h.DataAtom != atom.H3 {
			continue
		}
		var link, card *html.Node
		blocked := false
		for n := h; n != results; n = n.Parent {
			if n == overview || sponsored(n) || skip(n) {
				blocked = true
				break
			}
			if n.DataAtom == atom.A {
				link = n
			}
			if card == nil && (class(n, "tF2Cxc") || class(n, "g") || class(n, "MjjYud") || n.Parent == results) {
				card = n
			}
		}
		if blocked || link == nil || card == nil || cards[card] {
			continue
		}
		u := destination(base, link)
		title := searchText(h)
		if u == nil || title == "" || seen[u.String()] {
			continue
		}
		cards[card] = true
		item := content.SearchResult{Title: title, URL: u.String()}
		for n := range card.Descendants() {
			if class(n, "VuuXrf") {
				item.Site = searchText(n)
			}
			if class(n, "VwiC3b") || class(n, "IsZvec") || class(n, "aCOpRe") || class(n, "ITZIwc") || attr(n, "data-sncf") != "" {
				item.Description = searchText(n)
				break
			}
		}
		seen[item.URL] = true
		s.Results = append(s.Results, item)
	}
	if overview != nil && len(s.Results) > 0 {
		extractOverview(s, overview, base)
	}
}

func extractOverview(s *content.Search, root *html.Node, base *url.URL) {
	seen := map[string]bool{}
	sources := map[string]bool{}
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, inBlock bool) {
		if skip(n) || sponsored(n) {
			return
		}
		if n.DataAtom == atom.A {
			if u := destination(base, n); u != nil && !sources[u.String()] {
				sources[u.String()] = true
				s.Sources = append(s.Sources, content.SearchResult{Title: u.Hostname(), URL: u.String()})
			}
		}
		if !inBlock && (n.DataAtom == atom.P || n.DataAtom == atom.Li || class(n, "n6owBd") || class(n, "hgKElc")) {
			if text := searchText(n); text != "" && !seen[text] {
				s.Overview = append(s.Overview, text)
				seen[text] = true
			}
			inBlock = true
		}
		for child := range n.ChildNodes() {
			visit(child, inBlock)
		}
	}
	visit(root, false)
}
