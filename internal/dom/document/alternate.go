package document

import (
	"mime"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

// AddAlternate keeps the first advertised URL for each supported type.
// RSS opens as a link. Inline representations must share the page origin.
func (p *Page) AddAlternate(base *url.URL, rel, typ, href string) {
	if p.URL == nil || strings.TrimSpace(href) == "" {
		return
	}
	for _, token := range strings.Fields(rel) {
		if !strings.EqualFold(token, "alternate") {
			continue
		}
		media, _, _ := mime.ParseMediaType(typ)
		var format string
		switch media {
		case "application/rss+xml", "application/atom+xml":
			format = "RSS"
		case "text/markdown":
			format = "MD"
		case "application/json":
			format = "JSON"
		default:
			return
		}
		if p.Alternates[format] != "" {
			return
		}
		u := weburl.Resolve(base, href)
		if u == nil || u.User != nil || (format != "RSS" && !weburl.SameOrigin(p.URL, u)) {
			return
		}
		if p.Alternates == nil {
			p.Alternates = make(map[string]string)
		}
		p.Alternates[format] = u.String()
		return
	}
}

// Formats lists the original representation first, followed by available views.
func (p *Page) Formats() []string {
	if p == nil || p.URL == nil {
		return nil
	}
	if content.FeedType(p.MediaType) {
		return []string{"RSS"}
	}
	switch p.MediaType {
	case "text/markdown":
		return []string{"MD", "TXT"}
	case "text/plain":
		return []string{"TXT"}
	case "text/html":
	default:
		return nil
	}
	formats := []string{"HTML", "MD", "TXT"}
	if p.Alternates["JSON"] != "" {
		formats = append(formats, "JSON")
	}
	if p.Alternates["RSS"] != "" {
		formats = append(formats, "RSS")
	}
	return formats
}

// AddLinkHeader resolves HTTP Link targets against the response URL,
// independent of a base element. Commas inside URLs and quotes are data.
func (p *Page) AddLinkHeader(field string) {
	for field != "" {
		rest, ok := strings.CutPrefix(strings.TrimSpace(field), "<")
		if !ok {
			return
		}
		href, params, ok := strings.Cut(rest, ">")
		if !ok {
			return
		}
		field = ""
		quoted := false
		for i := 0; i < len(params); i++ {
			switch params[i] {
			case '\\':
				if quoted {
					i++
				}
			case '"':
				quoted = !quoted
			case ',':
				if !quoted {
					field, params = params[i+1:], params[:i]
				}
			}
		}
		_, attrs, err := mime.ParseMediaType("link" + params)
		if _, anchor := attrs["anchor"]; err == nil && !anchor {
			p.AddAlternate(p.URL, attrs["rel"], attrs["type"], href)
		}
	}
}
