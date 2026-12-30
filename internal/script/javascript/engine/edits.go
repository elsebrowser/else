package engine

import (
	"errors"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (d *dom) attribute(n *html.Node, op, key string, value ekuma.Value) (any, error) {
	// A name with a namespace comes as {xml}prefix:lang.
	space, local, _ := strings.Cut(strings.TrimPrefix(key, "{"), "}")
	if !strings.HasPrefix(key, "{") {
		space, local = "", key
		if n.Namespace == "" {
			local = syntax.ASCIILower(key)
		}
	}
	exact, prefix := strings.HasPrefix(key, "{"), ""
	if exact {
		prefix, local, _ = strings.Cut(local, ":")
		space = state.NamespaceName(space)
	}
	key = local
	if key == "nonce" && space == "" && op != "attr" {
		delete(d.nonces, n)
	}
	if op == "set" && key == "id" && strings.HasPrefix(value.String(), "\x00") {
		d.encodedIDs = true
	}
	for i, a := range n.Attr {
		if (a.Key != key || a.Namespace != space) && (exact || a.Namespace == "" || d.attrName(n, a) != key) {
			continue
		}
		switch op {
		case "attr":
			return a.Val, nil
		case "set":
			n.Attr[i].Val = value.String()
		case "removeAttr":
			delete(d.prefixes, named{n, a.Namespace, a.Key})
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
		}
		return nil, nil
	}
	if op == "set" {
		if space != "" {
			d.setPrefix(named{n, space, key}, prefix)
		}
		n.Attr = append(n.Attr, html.Attribute{Namespace: space, Key: key, Val: value.String()})
	}
	return nil, nil

}

func (d *dom) replaceContent(n *html.Node, op, key string) (any, error) {
	if n.Type == html.TextNode || n.Type == html.CommentNode {
		n.Data = key
		return nil, nil
	}
	if n.Type != html.ElementNode && n.Type != fragmentNode {
		return nil, nil
	}
	var nodes []*html.Node
	if op == "setHTML" {
		var err error
		context := n
		if host := d.hosts[n]; host != nil && d.shadows[host] == n {
			context = host
		}
		if context.Type != html.ElementNode {
			return nil, errors.New("invalid HTML context")
		}
		if context.Namespace != "svg" && context.Namespace != "math" && context.Namespace != "" {
			// The HTML fragment parser only accepts HTML, SVG and MathML contexts.
			context = &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
		}
		nodes, err = html.ParseFragment(strings.NewReader(key), context)
		if f := d.templates[n]; f != nil {
			n = f
		}
		if err != nil {
			return nil, err
		}
	} else if key != "" {
		nodes = []*html.Node{{Type: html.TextNode, Data: key}}
	}
	for n.FirstChild != nil {
		d.forget(n.FirstChild)
		n.RemoveChild(n.FirstChild)
	}
	for _, child := range nodes {
		d.separateTemplates(child)
		n.AppendChild(child)
	}
	return nil, nil
}

func (d *dom) insertNode(n *html.Node, child, before *html.Node) (any, error) {

	if child == nil {
		return nil, errors.New("invalid insertion")
	}
	if problem := d.refuse(n, child, before, false); problem != "" {
		return problem, nil
	}
	if child.Type == fragmentNode {
		moveChildren(child, n, before)
		return nil, nil
	}
	if child != before {
		if child.Parent != nil {
			if !d.keeping {
				d.forget(child)
			}
			child.Parent.RemoveChild(child)
		}
		n.InsertBefore(child, before)
		if len(d.window.Policies) > 0 && len(child.Attr) > 0 && d.root(child) == d.nodes[1] {
			d.hideNonce(child)
		}
		if d.createdScripts[child] {
			top := n
			for top.Parent != nil {
				top = top.Parent
			}
			if f := d.framed[top]; top == d.nodes[1] || f != nil && f.realm != nil {
				delete(d.createdScripts, child)
				d.insertedScripts = append(d.insertedScripts, child)
			}
		}
	}
	return nil, nil
}
