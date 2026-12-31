package sheet

import (
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Each import gets a distinct source key for relative font and image URLs.
type Sheet struct {
	*content.Document
	UserCSS []string // Only on the document node, in global, host and path order.
	Imports []*html.Node
	Cache   *parser.SheetCache
}
type Sheets map[*html.Node]*Sheet

func (s Sheets) SetUserCSS(root *html.Node, u *url.URL, css []string) {
	if len(css) == 0 {
		delete(s, root)
		return
	}
	s[root] = &Sheet{Document: &content.Document{URL: u}, UserCSS: css}
}

// Selection shares the document's colour scheme and preferred sheet
// title during one traversal. Make a fresh selection after DOM changes.
type Selection struct {
	Dark  bool
	root  *html.Node
	title string
}

func (s *Selection) Eligible(n *html.Node) bool {
	if _, disabled := state.Attr(n, "disabled"); disabled && n.DataAtom == atom.Link || state.Flagged(n, "sheet-disabled") {
		return false
	}
	for a := n.Parent; a != nil; a = a.Parent {
		if a.DataAtom == atom.Template && !state.IsUnassignedContainer(a) {
			return false
		}
	}
	kind, _ := state.Attr(n, "type")
	if kind != "" && !strings.EqualFold(strings.TrimSpace(kind), "text/css") {
		return false
	}
	query, _ := state.Attr(n, "media")
	return media.MatchScheme(query, -1, 0, s.Dark) && s.preferred(n)
}

// preferred is whether a sheet's title, which names the set of sheets it is
// in, is that of the set the page starts with. It is the set of the first
// sheet with a title. Scripts can turn on a link of another set.
func (s *Selection) preferred(n *html.Node) bool {
	title, _ := state.Attr(n, "title")
	if title == "" || state.Flagged(n, "sheet-enabled") {
		return true
	}
	root := n
	for root.Parent != nil {
		if root = root.Parent; root.Data == state.ShadowRoot {
			return true
		}
	}
	if s.root != root {
		s.root, s.title = root, preferredTitle(root)
	}
	return s.title == "" || s.title == title
}

func preferredTitle(root *html.Node) string {
	first := ""
	for other := range root.Descendants() {
		if other.DataAtom != atom.Style && !persistent(other) {
			continue
		}
		name, _ := state.Attr(other, "title")
		if name != "" && state.Flagged(other, "sheet-preferred") {
			return name
		}
		if first == "" {
			first = name
		}
	}
	return first
}

// persistent is whether a node links to a sheet that is on from the start.
func persistent(n *html.Node) bool {
	if n.DataAtom != atom.Link {
		return false
	}
	_, disabled := state.Attr(n, "disabled")
	rel, _ := state.Attr(n, "rel")
	words := strings.Fields(strings.ToLower(rel))
	return !disabled && slices.Contains(words, "stylesheet") && !slices.Contains(words, "alternate")
}

func LinkedSheet(n *html.Node) (string, bool) {
	if n.DataAtom != atom.Link {
		return "", false
	}
	s := Selection{Dark: state.PrefersDark(n)}
	return s.LinkedSheet(n)
}

func (s *Selection) LinkedSheet(n *html.Node) (string, bool) {
	if n.DataAtom != atom.Link || !s.Eligible(n) {
		return "", false
	}
	rel, _ := state.Attr(n, "rel")
	words := strings.Fields(strings.ToLower(rel))
	href, _ := state.Attr(n, "href")
	return href, strings.TrimSpace(href) != "" && slices.Contains(words, "stylesheet") && (!slices.Contains(words, "alternate") || state.Flagged(n, "sheet-enabled"))
}

// Resolve binds stylesheets to nodes in the current tree. The script
// worker and the renderer have different node identities but share CSS bytes.
func Resolve(root *html.Node, base *url.URL, remaining *int, imports int, load func(*url.URL) *content.Document) Sheets {
	return ResolveCached(root, base, remaining, imports, load, nil)
}

// ResolveCached reuses stylesheet text and parsed rules across DOM edits.
// Eligibility, imports and resource limits are checked on every pass.
func ResolveCached(root *html.Node, base *url.URL, remaining *int, imports int, load func(*url.URL) *content.Document, cache *parser.SheetCache) Sheets {
	return ResolveWithPolicy(root, base, remaining, imports, load, cache, false)
}

func ResolveWithPolicy(root *html.Node, base *url.URL, remaining *int, imports int, load func(*url.URL) *content.Document, cache *parser.SheetCache, upgrade weburl.Upgrade) Sheets {
	sheets := Sheets{}
	if root == nil {
		return sheets
	}
	get := func(base *url.URL, path string) *content.Document {
		doc := Inline(path)
		if u := upgrade.Resolve(base, path); u != nil {
			doc = load(u)
		}
		if doc == nil || len(doc.Body) > *remaining {
			return nil
		}
		*remaining -= len(doc.Body)
		return doc
	}
	selection := Selection{Dark: state.PrefersDark(root)}
	follow := func(sheet *Sheet, text string) {
		// Only follow one level of imports.
		for _, value := range parser.Imports(text, selector.ValidList) {
			in, ok := ReadImport(value)
			// A sheet only for printing is never used.
			if !ok || in.Address == "" || !media.MatchScheme(strings.Join(in.Media, ", "), -1, 0, selection.Dark) {
				continue
			}
			if imports <= 0 {
				break
			}
			imports--
			source := get(sheet.URL, in.Address)
			if source == sheet.Document {
				continue
			}
			if source == nil {
				if in.Layer == nil {
					continue
				}
				source = &content.Document{URL: base} // which still orders its layer
			}
			key := &html.Node{}
			sheets[key] = &Sheet{Document: in.wrap(source), Cache: cache}
			sheet.Imports = append(sheet.Imports, key)
		}
	}
	for n := range root.Descendants() {
		if n.DataAtom == atom.Style && n.FirstChild != nil && selection.Eligible(n) {
			// Inline rules resolve against the page. Record the block only
			// when it imports something, as a copy of the text of each block
			// in many shadow trees takes a lot of memory.
			sheet := &Sheet{Document: &content.Document{URL: base}, Cache: cache}
			text := Text(n)
			if follow(sheet, text); len(sheet.Imports) > 0 {
				sheet.Body = []byte(text)
				sheets[n] = sheet
			}
			continue
		}
		href, ok := selection.LinkedSheet(n)
		if !ok {
			continue
		}
		doc := get(base, href)
		if doc == nil {
			continue
		}
		sheet := &Sheet{Document: doc, Cache: cache}
		sheets[n] = sheet
		follow(sheet, cache.Text(doc.Body))
	}
	return sheets
}

// Inline decodes a sheet that is held in a data address, or is nil.
func Inline(address string) *content.Document {
	return content.InlineDocument(address, "text/css")
}

// Text is the rules of a style element: its text, which a script may
// have written as several nodes with others between them.
func Text(n *html.Node) string {
	if n.FirstChild == n.LastChild {
		return n.FirstChild.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}
