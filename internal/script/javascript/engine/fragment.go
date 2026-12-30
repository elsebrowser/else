package engine

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A fragment is a worker-only container. It never enters the returned tree.
const fragmentNode html.NodeType = 11

func moveChildren(from, to, before *html.Node) {
	for from.FirstChild != nil {
		c := from.FirstChild
		from.RemoveChild(c)
		to.InsertBefore(c, before)
	}
}

// x/net/html keeps template contents under the element. Separate them
// during script execution so document queries cannot see inert descendants.
func (d *dom) separateTemplates(root *html.Node) {
	for c := range root.ChildNodes() {
		d.separateTemplates(c)
	}
	if root.DataAtom == atom.Template && root.Namespace == "" && d.templates[root] == nil {
		f := &html.Node{Type: fragmentNode}
		d.templates[root] = f
		d.hosts[f] = root
		moveChildren(root, f, nil)
	}
}

func (d *dom) restoreTemplates() {
	for host, f := range d.templates {
		moveChildren(f, host, nil)
	}
}

func (d *dom) clone(src *html.Node, deep bool) *html.Node {
	dst := &html.Node{Type: src.Type, Data: src.Data, DataAtom: src.DataAtom, Namespace: src.Namespace, Attr: visible(src.Attr)}
	if nonce, ok := d.nonces[src]; ok && !d.qualify {
		d.nonces[dst] = nonce
	}
	if len(d.prefixes) > 0 && src.Type == html.ElementNode {
		if d.qualify {
			dst.Data = d.tagged(src)
		} else if prefix := d.prefixes[named{n: src}]; prefix != "" {
			d.setPrefix(named{n: dst}, prefix)
		}
		for i, a := range dst.Attr {
			if a.Namespace == "" || d.qualify && !strings.Contains(a.Namespace, ":") {
				continue
			}
			if d.qualify {
				dst.Attr[i] = html.Attribute{Key: d.attrName(src, a), Val: a.Val}
			} else if prefix, ok := d.prefixes[named{src, a.Namespace, a.Key}]; ok {
				d.setPrefix(named{dst, a.Namespace, a.Key}, prefix)
			}
		}
	}
	if mode := d.clonable[src]; mode != "" && !d.qualify {
		root := d.clone(d.shadows[src], deep)
		d.separateTemplates(root)
		d.shadows[dst], d.hosts[root], d.clonable[dst] = root, dst, mode
		d.declared = append(d.declared, []any{d.id(dst), d.id(root), mode, true})
	}
	if deep {
		if f := d.templates[src]; f != nil {
			src = f
		}
		for c := range src.ChildNodes() {
			dst.AppendChild(d.clone(c, true))
		}
	}
	return dst
}
