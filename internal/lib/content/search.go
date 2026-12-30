package content

import (
	"net/url"
	"strings"
)

// Search is the local reader view of a search results page. Retain only
// text and destinations, never markup or scripts from the original page.
type Search struct {
	Results  []SearchResult
	Overview []string
	Sources  []SearchResult
}

type SearchResult struct {
	Title, URL, Site, Description string
}

func SearchProvider(u *url.URL) string {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Query().Get("q") == "" || (u.Port() != "" && u.Port() != "443") {
		return ""
	}
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "google.com", "google.co.uk":
		if u.Path == "/search" {
			return "Google Search"
		}
	case "duckduckgo.com", "html.duckduckgo.com":
		if u.Path == "/" || u.Path == "" || u.Path == "/html" || u.Path == "/html/" {
			return "DuckDuckGo"
		}
	}
	return ""
}
