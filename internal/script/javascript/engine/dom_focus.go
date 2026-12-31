package engine

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// mark sets or clears one of the style engine's focus marks.
func mark(n *html.Node, key, value string, on bool) {
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
	if on {
		n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
	}
}

// focused reports the chain from the focused element up through the flat
// tree, or nothing once the element has left the document.
func (d *dom) focused() []*html.Node { return d.chain(d.focus) }

func (d *dom) chain(n *html.Node) []*html.Node {
	var chain []*html.Node
	for ; n != nil; n = d.flatParent(n) {
		if host := d.hosts[n]; host != nil {
			n = host
		}
		if n == d.nodes[1] || d.framed[n] != nil {
			return chain
		}
		if n.Type == html.ElementNode {
			// The picker sits in the top layer between an open select and
			// its options. The select itself remains in the normal tree.
			if len(chain) > 0 && n.Data == "select" && state.Flagged(n, "open") && slices.ContainsFunc(chain, func(c *html.Node) bool { return c.Data == "option" }) {
				return chain
			}
			chain = append(chain, n)
			// What is in the top layer is not inside its ancestors' boxes.
			if topLayer(n) {
				return chain
			}
		}
	}
	return nil
}

// setFocus moves the focus marks, which :focus and its relatives match.
func (d *dom) setFocus(n *html.Node, ring string) {
	// What held the focus may have left the document, out of setChain's reach.
	for c := d.focus; c != nil; c = c.Parent {
		mark(c, state.FocusWithinMark, "", false)
		mark(c, state.FocusMark, "", false)
	}
	d.focus = n
	if d.setChain(n, state.FocusWithinMark, state.FocusMark) == nil {
		d.focus = nil
		return
	}
	mark(n, state.FocusMark, ring, true)
}

// setChain moves a mark to an element and its ancestors in the flat tree,
// clearing it and any marks that go with it everywhere else.
func (d *dom) setChain(n *html.Node, marks ...string) []*html.Node {
	clear := func(root *html.Node) {
		for c := range root.Descendants() {
			for _, key := range marks {
				if len(c.Attr) > 0 {
					mark(c, key, "", false)
				}
			}
		}
	}
	clear(d.nodes[1])
	for root, f := range d.framed {
		clear(root)
		f.changed()
	}
	for _, f := range d.shadows {
		clear(f)
	}
	chain := d.chain(n)
	for _, c := range chain {
		mark(c, marks[0], "", true)
	}
	d.changed()
	return chain
}

// A stationary pointer can pass over many elements as the page scrolls.
// Keep styles lazy if moving the hover mark changes no selector matches.
func (d *dom) unchangedHover(n *html.Node) bool {
	if len(d.framed) != 0 || d.view() != d.nodes[1] {
		return false
	}
	if d.cascade == nil {
		sheets, err := d.sheets()
		if err != nil {
			return false
		}
		d.compile(sheets)
	}
	from, to := d.chain(d.hovered), d.chain(n)
	if len(d.cascade.Marked(state.HoverMark, from, to)) != 0 {
		// Restore the old state before capturing the transition baseline.
		d.cascade.Marked(state.HoverMark, to, from)
		return false
	}
	d.hovered = n
	return true
}

// point moves the mark of the pointer. It has only the elements that rules treat
// differently for it styled again, if the rest of the page is up to date.
func (d *dom) point(n *html.Node, key string) {
	if d.styles == nil || d.cascade == nil || d.tree == nil || d.contained {
		d.setChain(n, key)
		return
	}
	var from, to []*html.Node
	marked := func(root *html.Node) {
		for c := range root.Descendants() {
			if _, on := state.Attr(c, key); on {
				from = append(from, c)
			}
		}
	}
	marked(d.nodes[1])
	for _, f := range d.shadows {
		marked(f)
	}
	to = d.chain(n)
	view := func(nodes []*html.Node) (out []*html.Node) {
		for _, n := range nodes {
			if n = d.shown(n); n != nil {
				out = append(out, n)
			}
		}
		return out
	}
	again := d.cascade.Marked(key, view(from), view(to))
	if d.copies != nil {
		for _, c := range from {
			mark(c, key, "", false)
		}
		for _, c := range to {
			mark(c, key, "", true)
		}
	}
	for _, r := range again {
		if len(d.restyled) >= maxRestyled {
			d.unplace()
			d.styles, d.restyled, d.highlights, d.glances = nil, nil, nil, 0
			return
		}
		if !slices.Contains(d.restyled, r.Node) {
			d.restyled = append(d.restyled, r.Node)
		}
	}
	if len(again) > 0 {
		d.unplace()
		d.highlights = nil
	}
}

// visible drops the marks, which are not attributes a script may see.
func visible(attrs []html.Attribute) []html.Attribute {
	return slices.DeleteFunc(slices.Clone(attrs), func(a html.Attribute) bool { return strings.HasPrefix(a.Key, "\x00") })
}
