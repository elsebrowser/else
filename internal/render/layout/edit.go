package layout

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Edit is a change to the document of a page that has been laid out. Text that
// changes goes, with new text in its place.
type Edit struct {
	Gone    []*html.Node // what to take out, without what is in that
	Added   []Addition
	Changed []Change
	// Ready is asked about what was added, and what is in the elements that were
	// styled again, if set. It is false if something has to be loaded first.
	Ready func(added, restyled []*html.Node) bool
}

// Change gives an element other attributes. What the renderer marked on it stays.
type Change struct {
	Node *html.Node
	Attr []html.Attribute
}

// Addition is a node to put in a parent, before another or at its end.
type Addition struct{ Node, Parent, Before *html.Node }

// Edit changes a page in place. Scripts and whatever else shows a page both use
// it. What the edit leaves as it is keeps its styles, its layout and what it was
// painted with. The list is nil if the page looks the same. It is false if the
// rest of the page can look different too, or the edit needs more than is loaded.
// The page has to be prepared again then, and its document may have changed.
func (p *Prepared) Edit(e Edit) (*paint.List, bool, error) {
	k := p.kept
	if k == nil || k.list == nil || k.zooms || p.SkipDistant || p.render == nil || p.render.last == nil || p.Page.DOM == nil ||
		len(closableMenus(p.Page, p.Styles, p.hidden())) > 0 {
		return nil, false, nil
	}
	var parents, added []*html.Node
	changes := map[*html.Node]*siblings{}
	in := func(parent *html.Node) *siblings {
		c := changes[parent]
		if c == nil {
			c = &siblings{}
			changes[parent] = c
			parents = append(parents, parent)
		}
		return c
	}
	for _, n := range e.Gone {
		c := in(n.Parent)
		c.gone = append(c.gone, n)
	}
	for _, a := range e.Added {
		c := in(a.Parent)
		c.added = append(c.added, a.Node)
		added = append(added, a.Node)
	}
	// Once the page has an element with a new name, it needs the rules for that.
	var classes []string
	for _, c := range e.Changed {
		for _, a := range c.Attr {
			if a.Namespace == "" && a.Key == "class" {
				classes = append(classes, strings.Fields(a.Val)...)
			}
		}
	}
	p.render.last = p.render.last.Covering(p.root(), p.Sheets, added, classes)
	moving := p.render.last
	var again []styles.Restyle
	for _, c := range e.Changed {
		roots, ok := p.change(c)
		if !ok {
			return nil, false, nil
		}
		for _, n := range roots {
			again = append(again, styles.Restyle{Node: n})
		}
	}
	if p.most(again) {
		return nil, false, nil
	}
	for parent, c := range changes {
		if parent == nil || !moving.Editable(p.Styles, parent, c.gone, c.added) {
			return nil, false, nil
		}
	}
	for _, n := range e.Gone {
		for _, at := range []**html.Node{&p.over, &p.pressed} {
			for up := *at; up != nil; up = up.Parent {
				if up == n {
					*at = n.Parent
					break
				}
			}
		}
		n.Parent.RemoveChild(n)
		p.Styles.Detach(n)
	}
	for _, a := range e.Added {
		a.Parent.InsertBefore(a.Node, a.Before)
	}
	// The selectors are indexed for the document as it was. They can style what
	// is left a part at a time, but not the whole page.
	p.render.root = nil
	if !moving.Style(p.Styles, p.Fonts, added) {
		return nil, false, nil
	}
	old, ok := moving.Restyle(p.Styles, p.Fonts, again)
	if !ok {
		return nil, false, nil
	}
	if p.Redraw != nil && len(old) > 0 {
		p.Redraw(old)
	}
	var restyled []*html.Node
	for _, r := range again {
		restyled = append(restyled, r.Node)
	}
	if e.Ready != nil && !e.Ready(added, restyled) || len(again) > 0 && len(closableMenus(p.Page, p.Styles, p.hidden())) > 0 {
		return nil, false, nil
	}
	old = p.Styles.Changed(old)
	if len(parents) > 0 && p.Controls != nil {
		controls, err := forms.Parse(p.Page)
		if err != nil {
			return nil, false, err
		}
		if !sameFields(p.Controls, controls) {
			return nil, false, nil
		}
		p.Controls = controls
	}
	if len(parents) == 0 && len(old) == 0 {
		return nil, true, nil
	}
	resized := false
	for n, was := range old {
		now := p.Styles[n]
		resized = resized || was.Turns(&now)
	}
	list, moved := p.show(box.Edit{Parents: parents, Added: added}, old, resized)
	if list == nil {
		// The styles are right, so only lay it out again.
		p.Rest()
		var err error
		if list, err = p.LayoutViewport(k.width, k.height, k.zoom); err != nil {
			return nil, false, err
		}
	}
	if sizes := moving.Measures(); moved && sizes != nil && !maps.Equal(p.ContainerMetrics(p.Width, p.Styles), sizes) {
		return nil, false, nil // which is what some styles depend on
	}
	return list, true, nil
}

// siblings are the nodes that go from and come to one element.
type siblings struct{ gone, added []*html.Node }

// most reports whether so much of the page has to be styled again that it is
// quicker to style all of it, which shares work between elements that are alike.
func (p *Prepared) most(again []styles.Restyle) bool {
	const few = 64
	seen := map[*html.Node]bool{}
	for _, r := range again {
		seen[r.Node] = true
	}
	count := 0
	for root := range seen {
		if slices.ContainsFunc(slices.Collect(root.Ancestors()), func(up *html.Node) bool { return seen[up] }) {
			continue
		}
		for n := range root.Descendants() {
			if _, ok := p.Styles[n]; ok {
				count++
			}
		}
	}
	return count > few && count > len(p.Styles)/3
}

// change gives an element its new attributes, and returns what to style again. It
// is false if the page can depend on them in other ways than by selectors.
func (p *Prepared) change(c Change) (again []*html.Node, ok bool) {
	plain := func(name string) bool {
		return name == "class" || name == "style" || strings.HasPrefix(name, "data-") || strings.HasPrefix(name, "aria-")
	}
	value := func(attrs []html.Attribute, name string) string {
		for _, a := range attrs {
			if a.Namespace == "" && a.Key == name {
				return a.Val
			}
		}
		return ""
	}
	n := c.Node
	names := map[string]bool{}
	var marks []html.Attribute
	for _, a := range slices.Concat(n.Attr, c.Attr) {
		if !slices.Contains(n.Attr, a) || !slices.Contains(c.Attr, a) {
			if a.Key == state.HoverMark || a.Key == state.ActiveMark {
				marks = append(marks, a)
				continue
			}
			if a.Namespace != "" || !plain(a.Key) {
				return nil, false
			}
			if a.Key == "aria-label" && p.Controls != nil {
				if _, field := p.Controls.Index[n]; field {
					return nil, false // what the platform draws has the label too
				}
			}
			names[a.Key] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		root := p.render.last.Reach(n, name, value(n.Attr, name), value(c.Attr, name))
		if root == nil {
			return nil, false
		}
		again = append(again, root)
	}
	n.Attr = append(slices.Clone(c.Attr), marks...)
	return again, true
}

// show makes the next list after elements have got other styles, and nodes have
// come and gone. It keeps what it can of the last one. Moved is whether anything
// can have another size or place. Resized is set if the page itself can get another
// size from what is only painted elsewhere, which an animation doesn't wait for.
// The list is nil if the page has to be laid out
// again, as the layout that is kept can't be used any more.
func (p *Prepared) show(edit box.Edit, old styles.Map, resized bool) (list *paint.List, moved bool) {
	k := p.kept
	if len(edit.Parents) == 0 && !resized {
		if touched, ok := k.laid.Repaint(old); ok {
			if list := k.laid.Retouch(old, touched, k.list, p.Backgrounds); list != nil {
				k.list = list
				return list, false
			}
			return p.draw(k.laid, p.Styles, k.height), false
		}
	}
	ads := p.hidden()
	edit.Restyled, edit.Controls, edit.Scroll = old, p.Controls, p.scrollers(p.Styles, ads)
	edit.Hidden = func(n *html.Node) bool { return ads[n] }
	if list = k.laid.Edit(edit, k.list, p.Backgrounds); list == nil {
		return nil, true
	}
	if RelayoutCheck != nil {
		fresh := k.laid.Fresh()
		RelayoutCheck(reflect.DeepEqual(list, fresh.Paint(p.Backgrounds)), k.laid.Stats.Layouts, fresh.Stats.Layouts)
		fresh.Close()
	}
	return p.finish(k.laid, list, p.Styles, k.height), true
}

// sameFields reports whether the controls that are in both of two documents are
// drawn alike.
func sameFields(old, now *forms.Document) bool {
	if old.HasCheckbox != now.HasCheckbox {
		return false
	}
	for n, id := range now.Index {
		if was, ok := old.Index[n]; ok {
			a, b := old.Controls[was], now.Controls[id]
			a.ID, a.Form = b.ID, b.Form
			if !reflect.DeepEqual(a, b) {
				return false
			}
		}
	}
	return true
}
