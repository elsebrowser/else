package reader

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/dom/document"
	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"golang.org/x/net/html"
)

type feedText struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
	Inner string `xml:",innerxml"`
}

func (s feedText) plain(rich bool) string {
	if s.Type == "xhtml" {
		return feedHTML(s.Inner)
	}
	if rich || s.Type == "html" {
		return feedHTML(s.Value)
	}
	return strings.TrimSpace(s.Value)
}

// Keep article text, never markup, embedded media or active content.
func feedHTML(raw string) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	var out strings.Builder
	for {
		kind := z.Next()
		switch kind {
		case html.ErrorToken:
			return strings.Join(strings.Fields(out.String()), " ")
		case html.TextToken:
			out.Write(z.Text())
		case html.StartTagToken, html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "iframe":
				if kind == html.StartTagToken {
					z.Next()
				}
			case "br", "p", "div", "li", "h1", "h2", "h3", "blockquote":
				out.WriteByte(' ')
			}
		}
	}
}

type feedEntry struct {
	ID          string   `xml:"id"`
	GUID        string   `xml:"guid"`
	Title       feedText `xml:"title"`
	Description feedText `xml:"description"`
	Encoded     feedText `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	Content     feedText `xml:"http://www.w3.org/2005/Atom content"`
	Summary     feedText `xml:"summary"`
	Published   string   `xml:"published"`
	Updated     string   `xml:"updated"`
	PubDate     string   `xml:"pubDate"`
	Links       []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
}

func firstText(values ...string) string {
	for _, value := range values {
		if s := strings.TrimSpace(value); s != "" {
			return s
		}
	}
	return ""
}

func (e feedEntry) article(base *url.URL) content.Article {
	a := content.Article{Title: e.Title.plain(false), Text: firstText(e.Encoded.plain(true), e.Content.plain(false), e.Description.plain(true), e.Summary.plain(false))}
	for _, link := range e.Links {
		if link.Rel != "" && link.Rel != "alternate" {
			continue
		}
		if href := firstText(link.Href, link.Text); href != "" {
			if u := weburl.ResolveLink(base, base, href); u != nil && u.User == nil {
				a.Link = u.String()
				break
			}
		}
	}
	if len(a.Link) > 8192 {
		a.Link = ""
	}
	a.ID = firstText(e.ID, e.GUID, a.Link, a.Title, a.Text)
	if len(a.ID) > 1024 {
		a.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(a.ID)))
	}
	date := firstText(e.Published, e.PubDate, e.Updated)
	for _, layout := range []string{time.RFC3339, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, "Mon, 2 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05 -0700"} {
		if t, err := time.Parse(layout, date); err == nil {
			a.Date = t.Unix()
			break
		}
	}
	return a
}

// ParseFeed reads one item at a time. Only the text and article links cross
// the renderer boundary, both for navigation and for background checks.
func ParseFeed(body []byte, base *url.URL) (*content.Feed, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	f := &content.Feed{Title: base.Hostname(), Items: []content.Article{}}
	seen := make(map[string]bool)
	var root, item string
	depth := 0
	remaining := 1 << 20
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			if item == "" {
				return nil, errors.New("expected an RSS or Atom feed")
			}
			return f, nil
		}
		if err != nil {
			return nil, err
		}
		switch start := token.(type) {
		case xml.EndElement:
			depth--
		case xml.StartElement:
			name := start.Name.Local
			switch {
			case depth == 0:
				if root != "" || (name != "rss" && name != "feed") {
					return nil, errors.New("expected an RSS or Atom feed")
				}
				root = name
				if root == "feed" {
					item = "entry"
				}
				depth++
			case root == "rss" && depth == 1 && name == "channel":
				item = "item"
				depth++
			case root == "rss" && depth != 2:
				if err := decoder.Skip(); err != nil {
					return nil, err
				}
			case name == "title":
				var title feedText
				if err := decoder.DecodeElement(&title, &start); err != nil {
					return nil, err
				}
				f.Title = shorten(firstText(title.plain(false), base.Hostname()), 512)
			case name == item && len(f.Items) < 100 && remaining > 0:
				var entry feedEntry
				if err := decoder.DecodeElement(&entry, &start); err != nil {
					return nil, err
				}
				a := entry.article(base)
				if a.ID == "" || seen[a.ID] {
					continue
				}
				seen[a.ID] = true
				a.Title = shorten(firstText(a.Title, a.Link, "Untitled"), 1024)
				// Ten articles must fit together in a 4 MiB library request.
				a.Text = shorten(a.Text, min(remaining, 128<<10))
				remaining -= len(a.Text) + len(a.ID) + len(a.Title) + len(a.Link)
				f.Items = append(f.Items, a)
			default:
				if err := decoder.Skip(); err != nil {
					return nil, err
				}
			}
		}
	}
}

func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

var feedTemplate = template.Must(template.New("feed").Funcs(template.FuncMap{
	"date": func(t int64) string { return time.Unix(t, 0).UTC().Format("2 January 2006 · 15:04 UTC") },
}).Parse(`<title>{{.Title}}</title><style>` + stylesheet + `</style><h1>{{.Title}}</h1>
{{range .Items}}<article><h2>{{if .Link}}<a href="{{.Link}}">{{.Title}}</a>{{else}}{{.Title}}{{end}}</h2>
{{if .Date}}<small>{{date .Date}}</small>{{end}}<p>{{.Text}}</p></article>
{{else}}<p>No articles yet.</p>{{end}}`))

func FeedPage(doc content.Document, css *string) (document.Page, error) {
	f, err := ParseFeed(doc.Body, doc.URL)
	if err != nil {
		return document.Page{}, err
	}
	var out bytes.Buffer
	if err := feedTemplate.Execute(&out, f); err != nil {
		return document.Page{}, err
	}
	p, err := markup.ParseAt(out.Bytes(), doc.URL)
	if err == nil && css != nil {
		setStylesheet(&p, *css)
	}
	p.Feed = f
	return p, err
}
