package layout

import (
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// menus has the fragments that the links in each nav element can open.
type menus map[*html.Node]map[string]bool

func closableMenus(page *document.Page, computed styles.Map, hidden map[*html.Node]bool) menus {
	m := make(menus)
	if page.DOM != nil {
		for n := range page.DOM.Descendants() {
			if n.DataAtom == atom.A {
				m.record(n, page, computed, hidden)
			}
		}
	}
	return m
}

// record notes a link that opens a menu. No-script navigation can expose hidden lists through both CSS and a
// fragment link. Keep a disclosure closed only while its trigger is visible.
// A desktop breakpoint may hide the trigger and show the list directly.
func (m menus) record(n *html.Node, page *document.Page, computed styles.Map, hidden map[*html.Node]bool) {
	href, _ := state.Attr(n, "href")
	if len(href) < 2 || href[0] != '#' || page.URL == nil || page.URL.Fragment == href[1:] {
		return
	}
	wholeMenu := false
	for p := n; p != nil; p = p.Parent {
		if id, _ := state.Attr(p, "id"); id == href[1:] {
			wholeMenu = true
		}
		if hidden[p] || computed[p].Display == styles.None || computed[p].Invisible {
			return
		}
		if p.DataAtom == atom.Nav {
			if m[p] == nil {
				m[p] = make(map[string]bool)
			}
			m[p][href[1:]] = true
			// A compact menu link inside its own target controls the whole navigation.
			if wholeMenu {
				m[p][""] = true
			}
			return
		}
	}
}

// closed reports whether an element is such a list that is not open.
func (m menus) closed(n *html.Node) bool {
	if len(m) == 0 || n.DataAtom != atom.Div || n.Parent == nil {
		return false
	}
	if _, hidden := state.Attr(n, "hidden"); !hidden {
		return false
	}
	id, _ := state.Attr(n.Parent, "id")
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Nav {
			targets := m[p]
			if !targets[id] && !targets[""] {
				return false
			}
			for child := range n.ChildNodes() {
				if child.Type == html.ElementNode {
					return child.DataAtom == atom.Ul || child.DataAtom == atom.Ol
				}
			}
			return false
		}
	}
	return false
}
