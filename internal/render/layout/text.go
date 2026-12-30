package layout

import (
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// root returns the document to lay out. Plain text has none, so it gets a
// body with one block of text for each part. Page.DOM stays nil, as that is
// how the rest of the browser recognises plain text.
func (p *Prepared) root() *html.Node {
	if p.Page.DOM != nil {
		return p.Page.DOM
	}
	if p.text == nil {
		p.text = &html.Node{Type: html.DocumentNode}
		p.text.AppendChild(&html.Node{Type: html.DoctypeNode, Data: "html"})
		page, body := element(atom.Html, ""), element(atom.Body, "margin:8px;font:16px monospace;white-space:pre")
		p.text.AppendChild(page)
		page.AppendChild(body)
		for _, part := range p.Page.Body {
			block := element(atom.Div, "")
			block.AppendChild(&html.Node{Type: html.TextNode, Data: part.Text})
			body.AppendChild(block)
		}
	}
	return p.text
}

func element(a atom.Atom, style string) *html.Node {
	n := &html.Node{Type: html.ElementNode, DataAtom: a, Data: a.String()}
	if style != "" {
		n.Attr = []html.Attribute{{Key: "style", Val: style}}
	}
	return n
}
