package html

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"strings"
	"unicode"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Parse extracts readable text without executing scripts or loading resources.
func Parse(body []byte) (document.Page, error) {
	return ParseAt(body, nil)
}

// ParseAt uses the final response URL as the fallback document base.
func ParseAt(body []byte, finalURL *url.URL) (document.Page, error) {
	return ParseWithScripts(body, finalURL, nil)
}

// WithDoctype puts a doctype on a page that has none, as there is no quirks mode.
func WithDoctype(body []byte) []byte {
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch z.Next() {
		case html.DoctypeToken:
			return body
		case html.CommentToken:
			continue
		case html.TextToken:
			if len(bytes.TrimSpace(z.Raw())) == 0 {
				continue
			}
		}
		return append([]byte("<!DOCTYPE html>"), body...)
	}
}

// ParseWithScripts runs the optional document hook before extracting text and images.
func ParseWithScripts(body []byte, finalURL *url.URL, run func(*html.Node) error) (document.Page, error) {
	body = bytes.TrimPrefix(bytes.ToValidUTF8(body, []byte("\uFFFD")), []byte("\uFEFF"))
	if err := checkMarkup(body); err != nil {
		return document.Page{}, err
	}

	media.SetScripting(run != nil) // for the sheets of this page, which are read after it
	source := WithDoctype(body)
	return parseSource(bytes.NewReader(source), len(source) > len(body), finalURL, run)
}

func parseSource(source io.Reader, implicitDoctype bool, finalURL *url.URL, run func(*html.Node) error) (document.Page, error) {
	doc, err := html.ParseWithOptions(source, html.ParseOptionEnableScripting(run != nil))
	if err != nil {
		return document.Page{}, err
	}
	// Keep standards parsing while remembering which pages omitted their
	// doctype. Their viewport scroll source can be the body.
	if implicitDoctype && doc.FirstChild != nil && doc.FirstChild.Type == html.DoctypeNode {
		doc.FirstChild.Attr = append(doc.FirstChild.Attr, html.Attribute{Key: state.ImplicitDoctype})
	}
	if err := CheckTree(doc); err != nil {
		return document.Page{}, err
	}
	meta := MetaPolicies(doc)
	if run != nil {
		if err := run(doc); err != nil {
			return document.Page{}, err
		}
	}
	return fromTree(doc, finalURL, run != nil, meta)
}

// MetaPolicies reads the original head before scripts can edit it.
// Ignore directives that are only effective in response headers.
func MetaPolicies(doc *html.Node) []string {
	head := child(child(doc, atom.Html), atom.Head)
	if head == nil {
		return nil
	}
	var policies []string
	for n := range head.ChildNodes() {
		if n.DataAtom != atom.Meta || n.Namespace != "" {
			continue
		}
		key, _ := state.Attr(n, "http-equiv")
		if !strings.EqualFold(strings.TrimSpace(key), "content-security-policy") {
			continue
		}
		value, _ := state.Attr(n, "content")
		var directives []string
		for directive := range strings.SplitSeq(value, ";") {
			words := strings.Fields(directive)
			if len(words) == 0 {
				continue
			}
			switch strings.ToLower(words[0]) {
			case "sandbox", "frame-ancestors", "report-uri", "report-to":
				continue
			}
			directives = append(directives, directive)
		}
		if len(directives) > 0 {
			policies = append(policies, strings.Join(directives, ";"))
		}
	}
	return policies
}

// FromTree makes a page of a document that has been parsed.
func FromTree(doc *html.Node, finalURL *url.URL, scripted bool) (document.Page, error) {
	return fromTree(doc, finalURL, scripted, MetaPolicies(doc))
}

func fromTree(doc *html.Node, finalURL *url.URL, scripted bool, meta []string) (document.Page, error) {
	// Scripts see the template, and layout the tree composed from it.
	shadow.Compose(doc)
	if err := CheckTree(doc); err != nil {
		return document.Page{}, err
	}
	root := child(doc, atom.Html)
	head := child(root, atom.Head)
	page := document.Page{MetaPolicies: meta, Scripted: scripted, DOM: doc, URL: finalURL, BaseURL: documentBase(head, finalURL)}
	page.SetResponsePolicies(nil)
	if head != nil {
		for n := range head.ChildNodes() {
			if n.DataAtom == atom.Link {
				var rel, typ, href string
				for _, a := range n.Attr {
					switch a.Key {
					case "rel":
						rel = a.Val
					case "type":
						typ = a.Val
					case "href":
						href = a.Val
					}
				}
				page.AddAlternate(page.BaseURL, rel, typ, href)
			}
		}
	}
	for _, field := range meta {
		page.FormActions.Add(field)
	}
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Link && n.Namespace == "" {
			page.ResourceLinks = append(page.ResourceLinks, n)
		}
		if n.DataAtom == atom.Meta && n.Namespace == "" && page.Refresh == nil {
			var key, value string
			for _, a := range n.Attr {
				switch a.Key {
				case "http-equiv":
					key = a.Val
				case "content":
					value = a.Val
				}
			}
			if strings.EqualFold(strings.TrimSpace(key), "refresh") {
				if target, ok := refreshTarget(value); ok {
					page.Refresh = weburl.Resolve(page.BaseURL, target)
				}
			}
		}
		if n.DataAtom == atom.Video {
			for _, a := range n.Attr {
				if a.Key == "poster" && strings.TrimSpace(a.Val) != "" {
					page.Images = append(page.Images, document.Image{Node: n, Src: a.Val, URL: page.Upgrade.Resolve(page.BaseURL, a.Val)})
					break
				}
			}
		}
		if src := Embedded(n); src != "" {
			page.Images = append(page.Images, document.Image{Node: n, Src: src, URL: page.Upgrade.Resolve(page.BaseURL, src)})
		}
		if n.DataAtom == atom.Img {
			image := document.Image{Node: n}
			for _, a := range n.Attr {
				switch a.Key {
				case "src":
					image.Src = a.Val
					if strings.TrimSpace(a.Val) != "" {
						image.URL = page.Upgrade.Resolve(page.BaseURL, a.Val)
					}
				case "alt":
					image.Alt, image.HasAlt = a.Val, true
				}
			}
			page.Images = append(page.Images, image)
		}
	}
	if title := child(head, atom.Title); title != nil && title.FirstChild != nil {
		page.Title = strings.Join(strings.Fields(clean(title.FirstChild.Data)), " ")
	}
	if body := child(root, atom.Body); body != nil {
		e := extractor{document: page.URL, base: page.BaseURL}
		page.Body = e.blocks(body)
		if e.links > MaxLinks {
			return document.Page{}, fmt.Errorf("document exceeds %d visible links", MaxLinks)
		}
		page.Tables = e.tables
	}
	return page, nil
}

// BaseURL returns the effective base before script execution.
func BaseURL(doc *html.Node, fallback *url.URL) *url.URL {
	return documentBase(child(child(doc, atom.Html), atom.Head), fallback)
}

func documentBase(head *html.Node, fallback *url.URL) *url.URL {
	if head != nil {
		for n := range head.ChildNodes() {
			if n.DataAtom != atom.Base {
				continue
			}
			for _, a := range n.Attr {
				if a.Key == "href" {
					if base := weburl.Resolve(fallback, a.Val); base != nil {
						return base
					}
				}
			}
		}
	}
	return fallback
}

func child(parent *html.Node, tag atom.Atom) *html.Node {
	if parent == nil {
		return nil
	}
	for n := range parent.ChildNodes() {
		if n.Type == html.ElementNode && n.DataAtom == tag {
			return n
		}
	}
	return nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func hidden(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "hidden" {
			return true
		}
	}
	return false
}

// An anchor can wrap multiple blocks. Mark only its first visible word.
type extractor struct {
	document   *url.URL
	tables     []*document.Table
	base       *url.URL
	links      int
	pending    *document.Link
	format     document.Format
	quoteDepth int
	pre        bool
}

func (e *extractor) blocks(root *html.Node) []document.Block {
	var result []document.Block
	var table *document.Table
	var row *document.Row
	var topTable *document.Table
	var inline strings.Builder
	var links []document.Link
	var spans []document.Span
	lastLinkEnd := -1
	space := false
	flush := func(level int) {
		if inline.Len() != 0 {
			result = append(result, document.Block{QuoteDepth: e.quoteDepth, Preformatted: e.pre,
				Text: inline.String(), Heading: level, Links: links, Spans: spans,
			})
			inline.Reset()
			lastLinkEnd = -1
			links = nil
			spans = nil
		}
		space = false
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if e.links > MaxLinks {
			return
		}
		if n.Type == html.TextNode {
			// Collapse whitespace as we go so link offsets refer to the final text.
			start := -1
			for _, r := range n.Data {
				if !e.pre && unicode.IsSpace(r) {
					space = inline.Len() > 0 && !strings.HasSuffix(inline.String(), "\n")
					continue
				}
				if unicode.IsControl(r) && r != '\n' && r != '\t' {
					continue
				}
				if space || (row != nil && !e.pre && e.pending != nil && inline.Len() == lastLinkEnd) {
					inline.WriteByte(' ')
					space = false
				}
				if start < 0 {
					start = inline.Len()
				}
				if e.pending != nil {
					e.links++
					if e.links > MaxLinks {
						return
					}
					e.pending.URL = weburl.ResolveLink(e.document, e.base, e.pending.Href)
					e.pending.Offset = inline.Len()
					links = append(links, *e.pending)
					e.pending = nil
				}
				inline.WriteRune(r)
			}
			if start >= 0 && e.format != (document.Format{}) {
				spans = append(spans, document.Span{Start: start, End: inline.Len(), Format: e.format})
			}
			return
		}
		if n.Type != html.ElementNode || hidden(n) {
			return
		}
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Template, atom.Title, atom.Iframe:
			return
		case atom.Table:
			flush(0)
			outerTable, outerRow := table, row
			table, row = &document.Table{Node: n}, nil
			e.tables = append(e.tables, table)
			if outerTable == nil && root.DataAtom == atom.Body {
				topTable = table
			}
			defer func() {
				flush(0)
				table, row = outerTable, outerRow
			}()
		case atom.Tr:
			if table != nil {
				start := -1
				if root.DataAtom == atom.Body {
					start = len(result)
				}
				table.Rows = append(table.Rows, document.Row{Node: n, BodyStart: start})
				row = &table.Rows[len(table.Rows)-1]
				defer func() { row = nil }()
			}
		case atom.Td, atom.Th:
			flush(0)
			start := len(result)
			defer func() {
				flush(0)
				if row != nil {
					// Share the existing blocks, but restrict appends to this cell.
					if table == topTable {
						if table.BodyEnd == 0 {
							table.BodyStart = start
						}
						table.BodyEnd = len(result)
					}
					row.Cells = append(row.Cells, document.Cell{
						Node: n, Header: n.DataAtom == atom.Th, Blocks: result[start:len(result):len(result)],
					})
				}
			}()
		case atom.Pre:
			flush(0)
			previous := e.pre
			e.pre = true
			defer func() { flush(0); e.pre = previous }()
		case atom.Blockquote:
			flush(0)
			e.quoteDepth++
			defer func() { flush(0); e.quoteDepth-- }()
		case atom.Em, atom.I, atom.Strong, atom.B, atom.Q, atom.Code:
			previous := e.format
			defer func() { e.format = previous }()
			switch n.DataAtom {
			case atom.Code:
				e.format.Code = true
			case atom.Q:
				e.format.Quoted = true
			case atom.Em:
				e.format.Emphasis = true
			case atom.Strong:
				e.format.Strong = true
			case atom.I:
				e.format.Italic = true
			case atom.B:
				e.format.Bold = true
			}
		case atom.A:
			before := len(links)
			for _, attr := range n.Attr {
				if attr.Key == "href" {
					e.pending = &document.Link{Href: attr.Val}
					break
				}
			}
			defer func() {
				if len(links) > before {
					lastLinkEnd = inline.Len()
				}
				e.pending = nil
			}()
		case atom.Hr:
			flush(0)
			result = append(result, document.Block{HorizontalRule: true, QuoteDepth: e.quoteDepth})
			return
		case atom.Br:
			space = false
			inline.WriteByte('\n')
			return
		case atom.Ul, atom.Ol:
			flush(0)
			if items := e.list(n); len(items) > 0 {
				result = append(result, document.Block{QuoteDepth: e.quoteDepth, Items: items})
			}
			return
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			flush(0)
			defer flush(int(n.Data[1] - '0'))
		case atom.Address, atom.Article, atom.Aside, atom.Div,
			atom.Dd, atom.Dt, atom.Figure, atom.Figcaption, atom.Footer, atom.Header,
			atom.Li, atom.Main, atom.Nav, atom.P, atom.Section, atom.Caption:
			flush(0)
			defer flush(0)
		}
		for c := range n.ChildNodes() {
			visit(c)
		}
	}
	visit(root)
	flush(0)
	return result
}

func (e *extractor) list(n *html.Node) []document.Item {
	var items []document.Item
	ordered := n.DataAtom == atom.Ol
	next := number(n, "start", 1)
	for li := range n.ChildNodes() {
		if li.DataAtom != atom.Li || hidden(li) {
			continue
		}
		next = number(li, "value", next)
		items = append(items, document.Item{Ordered: ordered, Number: next, Blocks: e.blocks(li)})
		next++
	}
	return items
}

func number(n *html.Node, key string, fallback int) int {
	for _, a := range n.Attr {
		if a.Key == key {
			if v, err := value.WholeNumber(strings.TrimSpace(a.Val)); err == nil {
				return v
			}
		}
	}
	return fallback
}

// refreshTarget gives the address in the content of a meta refresh that has
// no delay, such as `0; url="/plain"`. One that waits, or that only reloads
// its own page, is left alone: nothing here keeps time.
func refreshTarget(content string) (string, bool) {
	const space = " \t\n\f\r"
	s := strings.TrimLeft(content, space)
	digits := strings.TrimLeft(s, "0123456789")
	if digits == s || strings.Trim(s[:len(s)-len(digits)], "0") != "" {
		return "", false
	}
	s = strings.TrimLeft(strings.TrimLeft(digits, ".0123456789"), space)
	if s == "" || s[0] != ';' && s[0] != ',' {
		return "", false
	}
	s = strings.TrimLeft(s[1:], space)
	if len(s) >= 3 && strings.EqualFold(s[:3], "url") {
		if rest := strings.TrimLeft(s[3:], space); strings.HasPrefix(rest, "=") {
			s = strings.TrimLeft(rest[1:], space)
		}
	}
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		quote := s[0]
		s = s[1:]
		if end := strings.IndexByte(s, quote); end >= 0 {
			s = s[:end]
		}
	}
	return s, s != ""
}
