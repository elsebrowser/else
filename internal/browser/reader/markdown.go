package reader

import (
	"bytes"
	"net/url"
	"strings"

	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/text"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Markdown simplifies the original response without running scripts or
// loading resources. Prefer the main landmark, falling back to the body
// for pages without a populated main section.
func Markdown(body []byte, u *url.URL) ([]byte, error) {
	p, err := markup.ParseAt(body, u)
	if err != nil {
		return nil, err
	}
	var root, main *html.Node
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Body {
			root = n
		}
		if root != nil && (n.DataAtom == atom.Main || attr(n, "role") == "main") && !skip(n) {
			main = n
			break
		}
	}
	ranked := make(map[*html.Node]*html.Node)
	var pendingDetail *html.Node
	for row, detail := range text.RankedRows(p) {
		ranked[row.Node] = detail.Node
	}
	var out bytes.Buffer
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(literal(n.Data))
			return
		}
		if n.Type != html.ElementNode || skip(n) || attr(n, "role") == "navigation" {
			return
		}
	element:
		switch n.DataAtom {
		case atom.Nav, atom.Iframe, atom.Input, atom.Select, atom.Textarea, atom.Canvas, atom.Audio, atom.Video:
			return
		case atom.Img:
			if alt := attr(n, "alt"); alt != "" {
				out.WriteString(" " + literal(alt) + " ")
			}
			return
		case atom.A:
			href := attr(n, "href")
			dest := weburl.ResolveLink(p.URL, p.BaseURL, href)
			if href != "" && dest != nil && dest.User == nil {
				label := searchText(n)
				if label == "" && n.FirstChild != nil {
					label = attr(n.FirstChild, "alt")
				}
				if label != "" {
					if bytes.HasSuffix(out.Bytes(), []byte(">)")) {
						out.WriteByte(' ')
					}
					out.WriteString("[" + literal(label) + "](<" + escapeURL.Replace(dest.String()) + ">)")
					return
				}
			}
		case atom.Pre:
			var code strings.Builder
			for child := range n.Descendants() {
				if child.Type == html.TextNode && !skip(child.Parent) {
					code.WriteString(child.Data)
				}
			}
			width, run := 3, 0
			for _, r := range code.String() {
				if r == '`' {
					run++
					width = max(width, run+1)
				} else {
					run = 0
				}
			}
			fence := strings.Repeat("`", width)
			out.WriteString("\n\n" + fence + "\n" + code.String() + "\n" + fence + "\n\n")
			return
		case atom.Br:
			out.WriteString("  \n")
			return
		case atom.Hr:
			out.WriteString("\n\n***\n\n")
			return
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			out.WriteString("\n\n" + strings.Repeat("#", int(n.Data[1]-'0')) + " ")
			defer out.WriteString("\n\n")
		case atom.Li:
			// A card with its own paragraphs or heading needs no empty marker.
			for child := range n.ChildNodes() {
				switch child.DataAtom {
				case atom.Div, atom.Article, atom.Section, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.P:
					break element
				}
			}
			if n.Parent.DataAtom == atom.Ol {
				out.WriteString("\n1. ")
			} else {
				out.WriteString("\n- ")
			}
		case atom.Tr:
			if n == pendingDetail {
				if line := markdownRow(n, &out, visit); line != "" {
					out.Truncate(len(bytes.TrimRight(out.Bytes(), " \t\n")))
					out.WriteString("  \n*" + line + "*\n\n")
				}
				return
			}
			if detail, ok := ranked[n]; ok {
				if line := markdownRow(n, &out, visit); line != "" {
					out.WriteString("\n\n" + line + "\n\n")
					pendingDetail = detail
				}
				return
			}
			out.WriteByte('\n')
			defer out.WriteByte('\n')
		case atom.Td, atom.Th:
			out.WriteString(" ")
		case atom.P, atom.Div, atom.Section, atom.Article, atom.Blockquote, atom.Ul, atom.Ol, atom.Figcaption, atom.Header, atom.Footer, atom.Dt, atom.Dd:
			out.WriteString("\n\n")
			defer out.WriteString("\n\n")
		}
		for c := range n.ChildNodes() {
			visit(c)
		}
	}
	if main != nil {
		visit(main)
	}
	if len(bytes.TrimSpace(out.Bytes())) == 0 && root != nil {
		out.Reset()
		visit(root)
	}
	if len(bytes.TrimSpace(out.Bytes())) == 0 {
		out.Reset()
		out.WriteString(literal(p.Title))
	}
	return out.Bytes(), nil
}

// Render cells independently so an empty block (such as a vote button)
// cannot split the rank from its title.
func markdownRow(row *html.Node, out *bytes.Buffer, visit func(*html.Node)) string {
	var cells []string
	for c := range row.ChildNodes() {
		if c.DataAtom != atom.Td && c.DataAtom != atom.Th {
			continue
		}
		start := out.Len()
		visit(c)
		cell := strings.TrimSpace(string(out.Bytes()[start:]))
		out.Truncate(start)
		if cell != "" {
			cells = append(cells, cell)
		}
	}
	// Keep the original rank literal even when the sequence has gaps.
	if len(cells) > 1 && strings.HasSuffix(cells[0], ".") {
		cells[0] = strings.TrimSuffix(cells[0], ".") + `\.`
	}
	return strings.Join(cells, " ")
}

var escapeURL = strings.NewReplacer("&", "&amp;", "<", "%3C", ">", "%3E", "\\", "%5C")

// Keep page text literal, including Markdown punctuation and raw HTML.
func literal(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\f':
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		case '\\', '*', '_', '[', ']', '<', '>', '&', '`', '#', '~', '!', '|', '-', '+', '=':
			b.WriteByte('\\')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}
