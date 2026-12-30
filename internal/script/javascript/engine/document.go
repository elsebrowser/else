package engine

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// net/html has no types for two kinds of node that only XML documents have.
// A CDATA section is a text node with this namespace, and a processing
// instruction a comment whose namespace is this mark and its target.
const (
	cdataMark       = "cdata"
	instructionMark = "?"
)

// A named is an element, or the attribute of one with a local name, whose
// prefix is kept.
type named struct {
	n            *html.Node
	space, local string
}

// tagged is an element's name with its prefix.
func (d *dom) tagged(n *html.Node) string {
	if prefix := d.prefixes[named{n: n}]; prefix != "" {
		return prefix + ":" + n.Data
	}
	return n.Data
}

func (d *dom) attrPrefix(n *html.Node, a html.Attribute) string {
	if a.Namespace == "" {
		return ""
	}
	if prefix, ok := d.prefixes[named{n, a.Namespace, a.Key}]; ok {
		return prefix
	}
	if strings.Contains(a.Namespace, ":") {
		return ""
	}
	return a.Namespace // The short name of one that is well known.
}

func (d *dom) attrName(n *html.Node, a html.Attribute) string {
	if prefix := d.attrPrefix(n, a); prefix != "" {
		return prefix + ":" + a.Key
	}
	return a.Key
}

func (d *dom) setPrefix(key named, prefix string) {
	if d.prefixes == nil {
		d.prefixes = map[named]string{}
	}
	d.prefixes[key] = prefix
}

// newElement makes an element of a namespace, given by its address.
func (d *dom) newElement(space, name string) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: name, DataAtom: atom.Lookup([]byte(name)), Namespace: state.NamespaceName(space)}
	if n.Namespace == "" {
		d.separateTemplates(n)
	}
	return n
}

// parseXML reads a document strictly.
func (d *dom) parseXML(text string) (*html.Node, error) {
	root := &html.Node{Type: html.DocumentNode}
	reader := xml.NewDecoder(strings.NewReader(text))
	reader.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	type scope struct {
		prefix, space string
		depth         int
	}
	scopes := []scope{{"xml", "http://www.w3.org/XML/1998/namespace", 0}, {"xmlns", "http://www.w3.org/2000/xmlns/", 0}}
	find := func(prefix string) (string, error) {
		for i := len(scopes) - 1; i >= 0; i-- {
			if scopes[i].prefix == prefix {
				return scopes[i].space, nil
			}
		}
		if prefix != "" {
			return "", errors.New("unknown prefix " + prefix)
		}
		return "", nil
	}
	at := root
	var open []xml.Name
	for {
		token, err := reader.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(open) == 0 && element(root) != nil {
				return nil, errors.New("more than one root element")
			}
			if len(open) == 512 {
				return nil, errors.New("elements are nested too deeply")
			}
			open = append(open, t.Name)
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" {
					scopes = append(scopes, scope{a.Name.Local, a.Value, len(open)})
				} else if a.Name.Space == "" && a.Name.Local == "xmlns" {
					scopes = append(scopes, scope{"", a.Value, len(open)})
				}
			}
			space, err := find(t.Name.Space)
			if err != nil {
				return nil, err
			}
			n := d.newElement(cmp.Or(space, "none"), t.Name.Local)
			if t.Name.Space != "" {
				d.setPrefix(named{n: n}, t.Name.Space)
			}
			for _, a := range t.Attr {
				attr := html.Attribute{Key: a.Name.Local, Val: a.Value}
				if a.Name.Space != "" {
					space, err := find(a.Name.Space)
					if err != nil {
						return nil, err
					}
					attr.Namespace = state.NamespaceName(space)
					d.setPrefix(named{n, attr.Namespace, attr.Key}, a.Name.Space)
				}
				for _, other := range n.Attr {
					if other.Key == attr.Key && other.Namespace == attr.Namespace {
						return nil, errors.New("an attribute is repeated")
					}
				}
				n.Attr = append(n.Attr, attr)
			}
			at.AppendChild(n)
			at = n
		case xml.EndElement:
			if len(open) == 0 || open[len(open)-1] != t.Name {
				return nil, errors.New("unexpected end tag")
			}
			for scopes[len(scopes)-1].depth == len(open) {
				scopes = scopes[:len(scopes)-1]
			}
			open, at = open[:len(open)-1], at.Parent
		case xml.CharData:
			if at == root {
				if strings.TrimLeft(string(t), " \t\r\n\ufeff") != "" {
					return nil, errors.New("text outside the root element")
				}
			} else if last := at.LastChild; last != nil && last.Type == html.TextNode {
				last.Data += string(t)
			} else if len(t) > 0 {
				at.AppendChild(&html.Node{Type: html.TextNode, Data: string(t)})
			}
		case xml.Comment:
			at.AppendChild(&html.Node{Type: html.CommentNode, Data: string(t)})
		case xml.ProcInst:
			if t.Target != "xml" {
				at.AppendChild(&html.Node{Type: html.CommentNode, Namespace: instructionMark + t.Target, Data: string(t.Inst)})
			}
		case xml.Directive:
			doc, err := html.Parse(strings.NewReader("<!" + string(t) + ">"))
			if err == nil && at == root && doc.FirstChild.Type == html.DoctypeNode {
				n := doc.FirstChild
				doc.RemoveChild(n)
				root.AppendChild(n)
			}
		}
	}
	if len(open) > 0 || element(root) == nil {
		return nil, errors.New("the document is not complete")
	}
	d.moveTemplates(root)
	return root, nil
}

// moveTemplates puts what was read into templates in their fragments.
func (d *dom) moveTemplates(n *html.Node) {
	for c := range n.ChildNodes() {
		d.moveTemplates(c)
	}
	if f := d.templates[n]; f != nil {
		moveChildren(n, f, nil)
	}
}

// element is the first element in a node.
func element(n *html.Node) *html.Node {
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}

// refuse says which error there is in putting a node into another, before a
// child or in place of one, or nothing if it can go there.
func (d *dom) refuse(parent, n, before *html.Node, replacing bool) string {
	const hierarchy = "HierarchyRequestError"
	if parent.Type != html.DocumentNode && parent.Type != fragmentNode && parent.Type != html.ElementNode {
		return hierarchy
	}
	for p := parent; p != nil; {
		if p == n {
			return hierarchy
		}
		if p.Type == fragmentNode {
			p = d.hosts[p]
		} else {
			p = p.Parent
		}
	}
	if before != nil && before.Parent != parent {
		return "NotFoundError"
	}
	if n.Type == html.DocumentNode || n.Type == fragmentNode && d.shadows[d.hosts[n]] == n {
		return hierarchy
	}
	if parent.Type != html.DocumentNode {
		if n.Type == html.DoctypeNode {
			return hierarchy
		}
		return ""
	}
	// A document has one element at most, and a doctype only ahead of it.
	elements, texts := 0, 0
	count := func(c *html.Node) {
		if c.Type == html.ElementNode {
			elements++
		} else if c.Type == html.TextNode {
			texts++
		}
	}
	count(n)
	if n.Type == fragmentNode {
		for c := range n.ChildNodes() {
			count(c)
		}
	}
	if texts > 0 || elements > 1 {
		return hierarchy
	}
	// replaceChildren removes every existing child before insertion.
	if replacing && before == nil {
		return ""
	}
	past := false // the place where the node goes
	for c := range parent.ChildNodes() {
		past = past || c == before
		switch {
		case replacing && c == before:
		case elements > 0 && (c.Type == html.ElementNode || past && c.Type == html.DoctypeNode):
			return hierarchy
		case n.Type == html.DoctypeNode && (c.Type == html.DoctypeNode || !past && c.Type == html.ElementNode):
			return hierarchy
		}
	}
	return ""
}

// writeXML serializes a node, declaring the namespaces that its surroundings
// do not.
func (d *dom) writeXML(b *strings.Builder, n *html.Node, spaces map[string]string) {
	escape := func(s string, attr bool) string {
		s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\u00a0", "&#xA0;").Replace(s)
		if attr {
			s = strings.NewReplacer(`"`, "&quot;", "\t", "&#9;", "\n", "&#xA;", "\r", "&#xD;").Replace(s)
		}
		return s
	}
	switch n.Type {
	case html.TextNode:
		if n.Namespace == cdataMark {
			b.WriteString("<![CDATA[" + n.Data + "]]>")
		} else {
			b.WriteString(escape(n.Data, false))
		}
	case html.CommentNode:
		if target, ok := strings.CutPrefix(n.Namespace, instructionMark); ok {
			b.WriteString("<?" + target + " " + n.Data + "?>")
		} else {
			b.WriteString("<!--" + n.Data + "-->")
		}
	case html.DoctypeNode:
		html.Render(b, n)
	case html.ElementNode:
		inner := make(map[string]string, len(spaces))
		for prefix, space := range spaces {
			inner[prefix] = space
		}
		name := d.tagged(n)
		b.WriteString("<" + name)
		attrs := visible(n.Attr)
		for _, a := range attrs {
			if a.Namespace == "" && a.Key == "xmlns" || a.Namespace == "xmlns" && a.Key == "xmlns" {
				inner[""] = a.Val
			} else if a.Namespace == "xmlns" {
				inner[a.Key] = a.Val
			}
		}
		declare := func(prefix, short string) {
			space, _ := state.NamespaceURI(short).(string)
			if inner[prefix] == space || prefix == "xml" || prefix == "xmlns" {
				return
			}
			inner[prefix] = space
			if prefix != "" {
				prefix = ":" + prefix
			}
			b.WriteString(" xmlns" + prefix + `="` + escape(space, true) + `"`)
		}
		declare(d.prefixes[named{n: n}], n.Namespace)
		for _, a := range attrs {
			if a.Namespace != "" {
				if prefix := d.attrPrefix(n, a); prefix != "" {
					declare(prefix, a.Namespace)
				}
			}
			b.WriteString(" " + d.attrName(n, a) + `="` + escape(a.Val, true) + `"`)
		}
		content := n
		if f := d.templates[n]; f != nil {
			content = f
		}
		if content.FirstChild == nil && (n.Namespace != "" || voidElements[n.Data]) {
			if n.Namespace == "" {
				b.WriteString(" ")
			}
			b.WriteString("/>")
			return
		}
		b.WriteString(">")
		for c := range content.ChildNodes() {
			d.writeXML(b, c, inner)
		}
		b.WriteString("</" + name + ">")
	default:
		for c := range n.ChildNodes() {
			d.writeXML(b, c, spaces)
		}
	}
}

var voidElements = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

// top returns the node that n is in the tree of, without leaving a shadow tree.
func (d *dom) top(n *html.Node) *html.Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

// order compares two points of a range, which are offsets into different
// nodes. It is below 0 if the first comes first, and nil in different trees.
func (d *dom) order(a, b *html.Node, offsets string) any {
	var i, j int
	if _, err := fmt.Sscan(offsets, &i, &j); err != nil || b == nil || d.top(a) != d.top(b) {
		return nil
	}
	var above, over []*html.Node // from each node up to the root
	for n := a; n != nil; n = n.Parent {
		above = append(above, n)
	}
	for n := b; n != nil; n = n.Parent {
		over = append(over, n)
	}
	x, y := len(above)-1, len(over)-1
	for x > 0 && y > 0 && above[x-1] == over[y-1] {
		x, y = x-1, y-1
	}
	place := func(n *html.Node) (i int) {
		for n = n.PrevSibling; n != nil; n = n.PrevSibling {
			i++
		}
		return i
	}
	switch {
	case x == 0 && y == 0:
		return i - j
	case x == 0 && i <= place(over[y-1]) || y == 0 && j > place(above[x-1]):
		return -1
	case x == 0 || y == 0:
		return 1
	}
	return place(above[x-1]) - place(over[y-1])
}

func utf16Length(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}
