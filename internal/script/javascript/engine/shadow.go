package engine

import (
	"encoding/json"
	"errors"
	"github.com/elsebrowser/else/internal/css/syntax"
	"slices"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/shadow"
	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// attachDeclared gives hosts the shadow roots that the page's HTML declares,
// which the parser left as templates.
func (d *dom) attachDeclared(root *html.Node) {
	for n := range root.Descendants() {
		if content := d.templates[n]; content != nil {
			d.attachDeclared(content)
		}
		if !shadow.CanHost(n) || d.shadows[n] != nil {
			continue
		}
		for t := range n.ChildNodes() {
			mode, _ := state.Attr(t, "shadowrootmode")
			if f := d.templates[t]; f != nil && (mode == "open" || mode == "closed") {
				delete(d.templates, t)
				d.shadows[n], d.hosts[f] = f, n
				_, clonable := state.Attr(t, "shadowrootclonable")
				if clonable {
					d.markClonable(n, mode)
				}
				_, deferred := state.Attr(t, "shadowrootcustomelementregistry")
				_, serializable := state.Attr(t, "shadowrootserializable")
				d.declared = append(d.declared, []any{d.id(n), d.id(f), mode, clonable, deferred, serializable})
				n.RemoveChild(t)
				d.attachDeclared(f)
				break
			}
		}
	}
}

// view is the tree the style engine lays out, with every shadow tree
// attached to its host and the host's children in its slots. Scripts keep
// those apart, so a page with shadow trees is copied until its next edit.
func (d *dom) view() *html.Node {
	if d.tree != nil {
		return d.tree
	}
	d.copies, d.originals = nil, nil
	d.tree = d.nodes[1]
	if len(d.shadows) == 0 && d.adoptedSheets[d.tree] == "" && d.registered == "" {
		return d.tree
	}
	d.copies, d.originals = map[*html.Node]*html.Node{}, map[*html.Node]*html.Node{}
	var copyOf func(src *html.Node) *html.Node
	copyOf = func(src *html.Node) *html.Node {
		dst := &html.Node{Type: src.Type, Data: src.Data, DataAtom: src.DataAtom, Namespace: src.Namespace, Attr: slices.Clone(src.Attr)}
		d.copies[src], d.originals[dst] = dst, src
		if f := d.shadows[src]; f != nil {
			t := shadowTemplate()
			for c := range f.ChildNodes() {
				t.AppendChild(copyOf(c))
			}
			appendSheet(t, d.adoptedSheets[f])
			dst.AppendChild(t)
		}
		for c := range src.ChildNodes() {
			dst.AppendChild(copyOf(c))
		}
		return dst
	}
	d.tree = copyOf(d.nodes[1])
	d.adoptDocument(d.tree, d.adoptedSheets[d.nodes[1]])
	shadow.Compose(d.tree)
	return d.tree
}

// shown is a node's place in the view, if it has one.
func (d *dom) shown(n *html.Node) *html.Node {
	d.view()
	if d.copies == nil {
		return n
	}
	return d.copies[n]
}

// original is the scripts' node for one in the view. A shadow root has none.
func (d *dom) original(n *html.Node) *html.Node {
	if d.originals == nil {
		return n
	}
	return d.originals[n]
}

// changed drops everything worked out from the tree.
func (d *dom) changed() {
	d.tree, d.copies, d.originals = nil, nil, nil
	d.unplace()
	d.cascade, d.styles, d.highlights = nil, nil, nil
	d.glances = 0
}

// shadowTemplate is the declarative form of a shadow root, still empty.
func shadowTemplate() *html.Node {
	return &html.Node{Type: html.ElementNode, Data: "template", DataAtom: atom.Template, Attr: []html.Attribute{{Key: "shadowrootmode", Val: "open"}}}
}

func appendSheet(parent *html.Node, text string) {
	if text == "" {
		return
	}
	sheet := &html.Node{Type: html.ElementNode, Data: "style", DataAtom: atom.Style}
	sheet.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	parent.AppendChild(sheet)
}

func (d *dom) adoptDocument(root *html.Node, text string) {
	text += d.registered
	if text == "" {
		return
	}
	if head := selector.QueryAll(root, "head"); len(head) > 0 {
		appendSheet(head[0], text)
		head[0].LastChild.Attr = []html.Attribute{{Key: state.StateMark, Val: state.AdoptedState}}
	}
}

// compose attaches the shadow trees for the final layout snapshot, after
// timers and promise callbacks. Scripts cannot use the tree afterwards.
func (d *dom) compose(root *html.Node) {
	d.inlineEdited(root)
	d.adoptDocument(root, d.adoptedSheets[root])
	d.adoptDocument(root, d.animations[root])
	for host, f := range d.shadows {
		t := shadowTemplate()
		moveChildren(f, t, nil)
		appendSheet(t, d.adoptedSheets[f])
		appendSheet(t, d.animations[f])
		host.InsertBefore(t, host.FirstChild)
	}
	if len(d.shadows) > 0 {
		shadow.Compose(root)
	}
}

// register adds a property that a script describes, or names the part of it
// that is wrong.
func (d *dom) register(name, description string) (any, error) {
	r := parser.Registration{Scripted: true}
	var initial *string
	if err := json.Unmarshal([]byte(description), &[]any{&r.Syntax, &initial, &r.Inherits}); err != nil {
		return nil, err
	}
	if initial != nil {
		var ok bool
		if r.Initial, ok = parser.ScriptValue(*initial); !ok || parser.Substitutes(r.Initial) || syntax.WideKeyword(r.Initial) {
			return "initial value", nil
		}
		if r.Initial == "" {
			r.Initial = " "
		}
	}
	if !style.CheckRegistration(r) {
		return "syntax or initial value", nil
	}
	if len(d.registered) > parser.MaxBytes/4 {
		return nil, errors.New("too many registered properties")
	}
	d.registered += parser.ScriptedRule(name, r)
	d.changed()
	return "", nil
}

func (d *dom) markClonable(n *html.Node, mode string) {
	if d.clonable == nil {
		d.clonable = map[*html.Node]string{}
	}
	d.clonable[n] = mode
}
