package main

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/script/protocol"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxPieces is how many nodes a change can add, alter and take out, without what
// is in them. A page that changes more is as quick to lay out again.
const maxPieces = 500

// change takes elements and text that scripts added or removed into the page, or
// out of it, gives elements the attributes that they have now, and leaves the rest
// as it is. From has the place that each node of
// the new tree had in the old one, or -1. It is false if the page has to be
// replaced with the new tree instead.
func (e *engine) change(r request, tree protocol.Tree, from []int) (bool, error) {
	s, p := e.live, e.prepared
	if e.list == nil || e.clock.outgrown || p.Page.DOM == nil {
		return false, nil
	}
	edit, nodes, focused, ok := s.difference(tree, from)
	if !ok || len(focused) > 0 && p.UsesFocus() {
		return false, nil
	}
	var filter graphics.MediaFilter
	if !e.shown.DisableDomainBlocking {
		filter = e.scripts.check
	}
	edit.Ready = func(added, restyled []*xhtml.Node) bool { return graphics.Ready(p, added, restyled, filter) }
	for _, i := range focused {
		refocus(nodes[i], tree[i].Attr)
	}
	if p.Motion != nil && e.clock.page == p {
		// What starts to move does so now, and not at the last frame.
		p.Motion.Now = max(p.Motion.Now, r.Time-e.clock.start)
	}
	// It can still be replaced if this fails.
	list, ok, err := p.Edit(edit)
	if !ok || err != nil {
		return false, nil
	}
	s.tree, s.nodes = tree, nodes
	clear(s.places)
	for i, n := range nodes {
		s.places[n] = i
	}
	if list == nil {
		return true, nil
	}
	e.list, e.nodes = layout.AtScroll(list, r.Top), nil
	e.layoutID++
	e.painter.Close()
	// A notice about cookies can have come or gone.
	shown := e.shown
	shown.Top, shown.Initial = r.Top, false
	return true, e.prepareLayout(shown)
}

// difference finds what to take out of a document and put in it to make it that
// of a new tree, the nodes that the tree then has, and which of them have other
// marks for focus.
func (s *live) difference(tree protocol.Tree, from []int) (edit layout.Edit, nodes []*xhtml.Node, focused []int, ok bool) {
	if len(from) != len(tree) || len(s.nodes) != len(s.tree) {
		return edit, nil, nil, false
	}
	parents := func(t protocol.Tree) []int {
		out, up := make([]int, len(t)), []int{-1}
		for i, n := range t {
			if n.Depth < 1 || n.Depth > len(up) {
				return nil
			}
			out[i] = up[n.Depth-1]
			up = append(up[:n.Depth], i)
		}
		return out
	}
	was, now := parents(s.tree), parents(tree)
	if was == nil || now == nil {
		return edit, nil, nil, false
	}
	stays := make([]bool, len(s.tree))
	for _, place := range from {
		if place >= len(s.tree) {
			return edit, nil, nil, false
		}
		if place >= 0 {
			stays[place] = true
		}
	}
	nodes = make([]*xhtml.Node, len(tree))
	for i, place := range from {
		if place < 0 {
			continue
		}
		// What stays has to be in the same element as before.
		up := -1
		if now[i] >= 0 {
			if up = from[now[i]]; up < 0 {
				return edit, nil, nil, false
			}
		}
		if up != was[place] {
			return edit, nil, nil, false
		}
		n := s.nodes[place]
		nodes[i] = n
		if slices.Equal(tree[i].Attr, s.tree[place].Attr) {
			continue
		}
		if !slices.Equal(focusMarks(tree[i].Attr), focusMarks(s.tree[place].Attr)) {
			if !focusOnly(n) {
				return edit, nil, nil, false
			}
			focused = append(focused, i)
		}
		if !slices.Equal(withoutFocus(tree[i].Attr), withoutFocus(s.tree[place].Attr)) {
			switch n.DataAtom {
			case atom.Base, atom.Link, atom.Meta, atom.Style, atom.Template, atom.Slot, atom.Source:
				return edit, nil, nil, false // they say how others are shown
			}
			edit.Changed = append(edit.Changed, layout.Change{Node: n, Attr: tree[i].Attr})
		}
	}
	for place, n := range s.nodes {
		if stays[place] || was[place] >= 0 && !stays[was[place]] {
			continue
		}
		if n.Parent == nil || !plain(n, false) {
			return edit, nil, nil, false
		}
		edit.Gone = append(edit.Gone, n)
	}
	for i := 0; i < len(tree); i++ {
		if from[i] >= 0 {
			continue
		}
		if now[i] < 0 || nodes[now[i]].Type != xhtml.ElementNode {
			return edit, nil, nil, false
		}
		end := i + 1
		for end < len(tree) && tree[end].Depth > tree[i].Depth {
			end++
		}
		part := make(protocol.Tree, 0, end-i)
		for _, n := range tree[i:end] {
			n.Depth -= tree[i].Depth - 1
			part = append(part, n)
		}
		doc, err := part.Document()
		if err != nil {
			return edit, nil, nil, false
		}
		k := i
		for n := range doc.Descendants() {
			// The tree keeps what the page had, and the renderer marks elements.
			n.Attr = slices.Clone(n.Attr)
			nodes[k] = n
			k++
		}
		n := doc.FirstChild
		doc.RemoveChild(n)
		if !plain(n, true) {
			return edit, nil, nil, false
		}
		// It goes before the next of its siblings that stays. Some are only in
		// the tree of the scripts.
		parent := nodes[now[i]]
		add := layout.Addition{Node: n, Parent: parent}
		for next := end; next < len(tree) && tree[next].Depth >= tree[i].Depth; next++ {
			if tree[next].Depth == tree[i].Depth && from[next] >= 0 && nodes[next].Parent == parent {
				add.Before = nodes[next]
				break
			}
		}
		edit.Added = append(edit.Added, add)
		i = end - 1
	}
	return edit, nodes, focused, len(edit.Gone)+len(edit.Added)+len(edit.Changed) <= maxPieces
}

// plain reports whether all that there is to a node is how it looks. Others load
// something, hold a page of their own or say how the rest is shown.
func plain(n *xhtml.Node, added bool) bool {
	check := func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode {
			return n.Type == xhtml.TextNode || n.Type == xhtml.CommentNode
		}
		switch n.DataAtom {
		case atom.Html, atom.Head, atom.Body, atom.Title, atom.Base, atom.Link, atom.Meta, atom.Style, atom.Script, atom.Noscript, atom.Template, atom.Slot,
			atom.Iframe, atom.Frame, atom.Frameset, atom.Object, atom.Embed, atom.Video, atom.Audio, atom.Canvas, atom.Map, atom.Area, atom.Form:
			return false
		case atom.Img, atom.Picture, atom.Source:
			return !added
		case atom.Input:
			kind, _ := state.Attr(n, "type")
			return !strings.EqualFold(kind, "image")
		}
		if n.Namespace == "svg" && !added {
			// Another drawing can use a part of this one.
			_, named := state.Attr(n, "id")
			return !named
		}
		return true
	}
	if !check(n) {
		return false
	}
	for k := range n.Descendants() {
		if !check(k) {
			return false
		}
	}
	return true
}
