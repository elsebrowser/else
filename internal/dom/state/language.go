package state

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const responseLanguage = "\x00content-language"

// SetContentLanguage keeps a single HTTP language as a document fallback.
// A list describes the intended audience, not a default text language.
func SetContentLanguage(doc *html.Node, raw string) {
	lang := strings.TrimSpace(raw)
	if doc == nil || lang == "" || strings.ContainsAny(lang, ", \t\r\n") {
		return
	}
	if _, ok := Attr(doc, responseLanguage); !ok {
		doc.Attr = append(doc.Attr, html.Attribute{Key: responseLanguage, Val: lang})
	}
}

// Language finds the nearest declared language. The xml:lang attribute wins
// over lang on the same element.
func Language(n *html.Node, budget *int) string {
	var root *html.Node
	for ; n != nil && *budget > 0; n = TreeParent(n) {
		*budget--
		root = n
		lang, found := "", false
		for _, a := range n.Attr {
			if a.Key != "lang" || a.Namespace != "" && a.Namespace != "xml" {
				continue
			}
			if lang, found = a.Val, true; a.Namespace == "xml" {
				break
			}
		}
		if found {
			return lang
		}
	}
	return declaredLanguage(root)
}

// declaredLanguage returns the one language that a page's head declares for
// all of it, for a page whose elements name none.
func declaredLanguage(root *html.Node) string {
	if root == nil || root.Type != html.DocumentNode {
		return ""
	}
	for page := root.FirstChild; page != nil; page = page.NextSibling {
		if page.DataAtom != atom.Html {
			continue
		}
		for head := page.FirstChild; head != nil; head = head.NextSibling {
			if head.DataAtom != atom.Head {
				continue
			}
			for meta := head.FirstChild; meta != nil; meta = meta.NextSibling {
				if kind, _ := Attr(meta, "http-equiv"); meta.DataAtom != atom.Meta || !strings.EqualFold(kind, "content-language") {
					continue
				}
				if lang, _ := Attr(meta, "content"); lang != "" && !strings.ContainsAny(lang, ", \t\n") {
					return lang
				}
				break
			}
		}
	}
	lang, _ := Attr(root, responseLanguage)
	return lang
}
