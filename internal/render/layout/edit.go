package layout

import (
	"reflect"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Edit is a change to the document of a page that has been laid out. Text that
// changes goes, with new text in its place.
type Edit struct {
	Gone  []*html.Node // what to take out, without what is in that
	Added []Addition
	// Ready is asked about what was added once it has its styles, if set. It is
	// false if something has to be loaded for it first.
	Ready func([]*html.Node) bool
}

// Addition is a node to put in a parent, before another or at its end.
type Addition struct{ Node, Parent, Before *html.Node }

// Edit changes a page in place. Scripts and whatever else shows a page both use
// it. What the edit leaves as it is keeps its styles, its layout and what it was
// painted with. It is false if the rest of the page can look different too, or
// the edit needs more than is loaded. The page has to be prepared again then, and
// its document may have changed.
func (p *Prepared) Edit(e Edit) (*paint.List, bool, error) {
	k := p.kept
	if k == nil || k.list == nil || k.zooms || p.SkipDistant || p.render == nil || p.render.last == nil || p.Page.DOM == nil ||
		len(closableMenus(p.Page, p.Styles, p.HiddenAds)) > 0 {
		return nil, false, nil
	}
	type change struct{ gone, added []*html.Node }
	changes := map[*html.Node]*change{}
	var parents, added []*html.Node
	in := func(parent *html.Node) *change {
		c := changes[parent]
		if c == nil {
			c = &change{}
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
	moving := p.render.last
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
	if !moving.Style(p.Styles, p.Fonts, added) || e.Ready != nil && !e.Ready(added) {
		return nil, false, nil
	}
	if p.Controls != nil {
		controls, err := forms.Parse(p.Page)
		if err != nil {
			return nil, false, err
		}
		if !sameFields(p.Controls, controls) {
			return nil, false, nil
		}
		p.Controls = controls
	}
	ads := p.HiddenAds
	list := k.laid.Edit(box.Edit{
		Parents: parents, Added: added, Controls: p.Controls, Scroll: p.scrollers(p.Styles, ads),
		Hidden: func(n *html.Node) bool { return ads[n] },
	}, k.list, p.Backgrounds)
	if list == nil {
		// The styles are right, so only lay it out again.
		p.Rest()
		list, err := p.LayoutViewport(k.width, k.height, k.zoom)
		return list, err == nil, err
	}
	if RelayoutCheck != nil {
		fresh := k.laid.Fresh()
		RelayoutCheck(reflect.DeepEqual(list, fresh.Paint(p.Backgrounds)), k.laid.Stats.Layouts, fresh.Stats.Layouts)
		fresh.Close()
	}
	return p.finish(k.laid, list, p.Styles, k.height), true, nil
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
