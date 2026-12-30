package content

import (
	"net/url"
	"strings"
)

// Search is the local reader view of a Google results page. Retain only
// text and destinations, never markup or scripts from the original page.
type Search struct {
	Results  []SearchResult
	Overview []string
	Sources  []SearchResult
}

type SearchResult struct {
	Title, URL, Site, Description string
}

func GoogleQuery(u *url.URL) string {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Path != "/search" || (u.Port() != "" && u.Port() != "443") {
		return ""
	}
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "google.com", "google.co.uk":
		return strings.TrimSpace(u.Query().Get("q"))
	}
	return ""
}
