// Package reader presents alternate representations using browser-owned styles.
package reader

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"html"
	"strings"

	"github.com/elsebrowser/else/internal/dom/document"
	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/text"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
)

//go:embed reader.css
var stylesheet string

// Leave raw HTML and unsafe destinations disabled.
var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.Linkify), goldmark.WithParserOptions(parser.WithAutoHeadingID()))

func DefaultCSS() string { return stylesheet }

func Parse(doc content.Document) (document.Page, error) {
	return ParseWithCSS(doc, nil)
}

func ParseWithCSS(doc content.Document, css *string) (document.Page, error) {
	var out bytes.Buffer
	switch doc.MediaType {
	case "text/markdown":
		out.WriteString("<style>" + stylesheet + "</style>")
		body := bytes.ReplaceAll(doc.Body, []byte("\r\n"), []byte("\n"))
		// Some documentation hosts prepend YAML metadata for automated clients.
		if rest, ok := bytes.CutPrefix(body, []byte("---\n")); ok {
			if meta, after, ok := bytes.Cut(rest, []byte("\n---\n")); ok && bytes.Contains(meta, []byte(":")) {
				body = after
			}
		}
		if err := markdown.Convert(body, &out); err != nil {
			return document.Page{}, err
		}
	case "application/json":
		if err := highlight(&out, doc.Body); err != nil {
			return document.Page{}, err
		}
	default:
		return document.Page{}, errors.New("unsupported reader format")
	}
	p, err := markup.ParseAt(out.Bytes(), doc.URL)
	if err != nil {
		return document.Page{}, err
	}
	if doc.MediaType == "text/markdown" && css != nil {
		setStylesheet(&p, *css)
	}
	p.MediaType, p.Source, p.BodyBytes = doc.MediaType, doc.Body, len(doc.Body)
	return p, nil
}

// Set the text node directly so CSS can never introduce HTML elements.
func setStylesheet(p *document.Page, css string) {
	for n := range p.DOM.Descendants() {
		if n.Data == "style" && n.FirstChild != nil {
			n.FirstChild.Data = css
			return
		}
	}
}

func Plain(original document.Page) (document.Page, error) {
	const start = `<style>
body { margin: 20px; color: #292824; }
pre { white-space: pre-wrap; font-family: monospace; font-size: 14px; line-height: 1.5; }
a { color: #126459; text-decoration: underline; }
</style><pre>
`
	p, err := markup.ParseAt([]byte(start+text.Linked(original, markup.MaxLinks)+"</pre>"), original.URL)
	if err != nil {
		return document.Page{}, err
	}
	p.Title, p.FromForm, p.MediaType = original.Title, original.FromForm, "text/plain"
	if len(p.Body) > 0 {
		p.Source = []byte(p.Body[0].Text)
	}
	p.BodyBytes = len(p.Source)
	return p, nil
}

// Match the light source inspector palette. Preserve key order, repeated
// keys, escape sequences and number precision by styling the original tokens.
const jsonStyle = `<style>
body { margin: 22px; color: #51483f; background-color: white; }
pre { white-space: pre-wrap; font-family: monospace; font-size: 14px; line-height: 1.5; }
.key { color: #906078; }
.string { color: #a65f49; }
.literal { color: #53777a; }
</style><pre>`

func highlight(out *bytes.Buffer, body []byte) error {
	var compact bytes.Buffer
	if err := json.Compact(&compact, body); err != nil {
		return err
	}
	data := compact.Bytes()
	out.WriteString(jsonStyle)
	depth := 0
	newline := func() { out.WriteByte('\n'); out.WriteString(strings.Repeat("  ", depth)) }
	for i := 0; i < len(data); {
		if depth > markup.MaxDepth || out.Len() > 16<<20 {
			return errors.New("formatted JSON exceeds display limits")
		}
		start := i
		c := data[i]
		i++
		switch c {
		case '{', '[':
			out.WriteByte(c)
			if data[i] == '}' || data[i] == ']' {
				out.WriteByte(data[i])
				i++
				continue
			}
			depth++
			newline()
		case '}', ']':
			depth--
			newline()
			out.WriteByte(c)
		case ',':
			out.WriteByte(c)
			newline()
		case ':':
			out.WriteString(": ")
		default:
			class := "literal"
			if c == '"' {
				for data[i] != '"' {
					if data[i] == '\\' {
						i++
					}
					i++
				}
				i++
				class = "string"
				if i < len(data) && data[i] == ':' {
					class = "key"
				}
			} else {
				for i < len(data) && !strings.ContainsRune(",]}", rune(data[i])) {
					i++
				}
			}
			out.WriteString(`<span class="` + class + `">`)
			out.WriteString(html.EscapeString(string(data[start:i])))
			out.WriteString("</span>")
		}
	}
	out.WriteString("</pre>")
	return nil
}
