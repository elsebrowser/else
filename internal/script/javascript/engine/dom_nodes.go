package engine

import (
	"encoding/json"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// flatParent looks through the slot that holds a shadow host's child.
func (d *dom) flatParent(n *html.Node) *html.Node {
	f := d.shadows[n.Parent]
	if f == nil {
		return n.Parent
	}
	name, _ := state.Attr(n, "slot")
	for slot := range f.Descendants() {
		if slot.DataAtom == atom.Slot {
			if own, _ := state.Attr(slot, "name"); own == name {
				return slot
			}
		}
	}
	return n.Parent
}

// root is the top of the tree that a node is in, looking through the shadow
// roots around it.
func (d *dom) root(n *html.Node) *html.Node {
	for n != nil {
		if n.Parent != nil {
			n = n.Parent
		} else if host := d.hosts[n]; host != nil && d.shadows[host] == n {
			n = host
		} else {
			break
		}
	}
	return n
}

// frameElements lists what can hold a frame in a tree and in the shadow trees
// within it, which selectors don't look into.
func (d *dom) frameElements(n *html.Node, list []any) []any {
	if n.DataAtom == atom.Iframe || n.DataAtom == atom.Object {
		list = append(list, d.id(n))
	}
	if f := d.shadows[n]; f != nil {
		list = d.frameElements(f, list)
	}
	for c := range n.ChildNodes() {
		list = d.frameElements(c, list)
	}
	return list
}

// indexNames finds what a script can name as a property of the window.
func (d *dom) indexNames() {
	if d.documentIDs != nil {
		return
	}
	d.documentIDs, d.documentFrames = make(map[string]*html.Node), nil
	for n := range d.nodes[1].Descendants() {
		if id, ok := state.Attr(n, "id"); ok && d.documentIDs[id] == nil {
			d.documentIDs[id] = n
		}
		if n.Type == html.ElementNode && d.tagged(n) == "iframe" {
			d.documentFrames = append(d.documentFrames, n)
		}
	}
}

// holdsNamed reports whether a node or anything in it has an ID or is a frame.
func holdsNamed(n *html.Node) bool {
	if n == nil {
		return false
	}
	if _, ok := state.Attr(n, "id"); ok || n.Data == "iframe" {
		return true
	}
	for c := range n.Descendants() {
		if _, ok := state.Attr(c, "id"); ok || c.Data == "iframe" {
			return true
		}
	}
	return false
}

func (d *dom) id(n *html.Node) int {
	if n == nil {
		return 0
	}
	if d.outer != nil {
		return d.outer.id(n)
	}
	if id := d.ids[n]; id != 0 {
		return id
	}
	id := len(d.nodes)
	d.nodes = append(d.nodes, n)
	d.ids[n] = id
	return id
}
func (d *dom) node(v ekuma.Value) *html.Node {
	if v.Type() == ekuma.TypeNumber {
		if i := v.Int(); i > 0 && i < len(d.nodes) {
			return d.nodes[i]
		}
	}
	return nil
}

// Convert exceptional UTF-16 IDs back to ordinary UTF-8 for serialization.
// JSON decoding replaces isolated surrogates at this boundary only.
func (d *dom) decodeIDs(root *html.Node) {
	if !d.encodedIDs {
		return
	}
	decode := func(n *html.Node) {
		for i, a := range n.Attr {
			if a.Key == "id" && strings.HasPrefix(a.Val, "\x00") {
				var id string
				if json.Unmarshal([]byte(a.Val[1:]), &id) == nil {
					n.Attr[i].Val = id
				}
			}
		}
	}
	decode(root)
	for n := range root.Descendants() {
		decode(n)
	}
}

// Filter live collections before crossing the VM boundary. Only matches need
// handles or wrappers. The JS collection refreshes these IDs on each edit.
func (d *dom) collection(root *html.Node, op, key string) []any {
	result := []any{}
	var tag, space string
	var classes map[string]*html.Node
	if op == "byClass" {
		classes = make(map[string]*html.Node)
		for token := range strings.FieldsFuncSeq(key, htmlSpace) {
			classes[token] = nil
		}
		if len(classes) == 0 {
			return result
		}
	} else if op == "byTagNS" {
		space, key, _ = strings.Cut(key, "\x00")
		if space != "*" {
			space = state.NamespaceName(space)
		}
	} else {
		tag = syntax.ASCIILower(key)
	}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if classes != nil {
			// Mark each requested class once per element, even for repeated tokens.
			value, _ := state.Attr(n, "class")
			found := 0
			for token := range strings.FieldsFuncSeq(value, htmlSpace) {
				if last, ok := classes[token]; ok && last != n {
					classes[token] = n
					found++
				}
			}
			if found != len(classes) {
				continue
			}
		} else if op == "byTagNS" {
			if key != "*" && n.Data != key || space != "*" && n.Namespace != space {
				continue
			}
		} else if key != "*" {
			want := tag
			if n.Namespace != "" {
				want = key
			}
			if d.tagged(n) != want {
				continue
			}
		}
		result = append(result, d.id(n))
	}
	return result
}

func htmlSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f'
}

// Compare the light DOM in document order without recursing on script-created
// trees. Attribute order and internal rendering flags do not affect equality.
func (d *dom) equalNodes(a, b *html.Node) bool {
	root := a
	for {
		if b == nil || a.Type != b.Type || a.Data != b.Data || a.Namespace != b.Namespace || d.tagged(a) != d.tagged(b) {
			return false
		}
		if len(a.Attr)+len(b.Attr) > 0 {
			x, y := visible(a.Attr), visible(b.Attr)
			if len(x) != len(y) {
				return false
			}
			counts := make(map[html.Attribute]int, len(x))
			for _, attr := range x {
				counts[attr]++
			}
			for _, attr := range y {
				if counts[attr] == 0 {
					return false
				}
				counts[attr]--
			}
		}
		if a.FirstChild != nil || b.FirstChild != nil {
			if a.FirstChild == nil || b.FirstChild == nil {
				return false
			}
			a, b = a.FirstChild, b.FirstChild
			continue
		}
		for a != root && a.NextSibling == nil {
			if b.NextSibling != nil {
				return false
			}
			a, b = a.Parent, b.Parent
		}
		if a == root {
			return true
		}
		a, b = a.NextSibling, b.NextSibling
	}
}
