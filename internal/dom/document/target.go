package document

import (
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (page *Page) Target() *html.Node {
	if page == nil || page.DOM == nil || page.URL.Fragment == "" {
		return nil
	}
	var named *html.Node
	for n := range page.DOM.Descendants() {
		for _, a := range n.Attr {
			if a.Val != page.URL.Fragment {
				continue
			}
			if a.Key == "id" {
				return n
			}
			if a.Key == "name" && n.DataAtom == atom.A && named == nil {
				named = n
			}
		}
	}
	return named
}
