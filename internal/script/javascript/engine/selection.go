package engine

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// boundary is one end of a selection: a place in the UTF-16 text of a node, or
// among its children.
type boundary struct {
	n  *html.Node
	at int
}

// choose marks what is between two boundaries as selected, for the page to be
// shown with, in place of what was before. The start is nil if nothing is.
func (d *dom) choose(start, end boundary) {
	if d.window.SkipDistant {
		d.unplace()
	}
	for _, n := range d.selected {
		mark(n, state.SelectionMark, "", false)
		mark(n, state.SelectionEdge, "", false)
	}
	d.selected = nil
	if start.n == nil {
		return
	}
	d.marked = true
	// The range can end at the start of an element without including
	// any of its text. Both endpoints still make their subtrees relevant.
	for _, n := range []*html.Node{start.n, end.n} {
		mark(n, state.SelectionEdge, "", true)
		d.selected = append(d.selected, n)
	}
	d.visitRange(start, end, func(n *html.Node, from, to int) {
		value := ""
		if n.Type == html.TextNode {
			value = fmt.Sprint(from, to)
		}
		mark(n, state.SelectionMark, value, true)
		d.selected = append(d.selected, n)
	})
}

// visitRange walks only the common subtree of the two boundaries.
func (d *dom) visitRange(start, end boundary, add func(*html.Node, int, int)) {
	if start.n == end.n && start.n.Type == html.TextNode {
		from, to := byteOffset(start.n.Data, start.at), byteOffset(end.n.Data, end.at)
		if from < to {
			add(start.n, from, to)
		}
		return
	}
	root := start.n
	if root != end.n {
		ancestors := map[*html.Node]bool{}
		for n := end.n; n != nil; n = n.Parent {
			ancestors[n] = true
		}
		for root != nil && !ancestors[root] {
			root = root.Parent
		}
	}
	if root == nil {
		return
	}
	on, done := false, false
	var visit func(parent *html.Node)
	visit = func(parent *html.Node) {
		i := 0
		edge := func() {
			on = on || start == boundary{parent, i}
			done = done || end == boundary{parent, i}
		}
		for n := range parent.ChildNodes() {
			if edge(); done {
				return
			}
			i++
			switch n.Type {
			case html.TextNode:
				from, to := 0, len(n.Data)
				if n == start.n {
					from, on = byteOffset(n.Data, start.at), true
				}
				if n == end.n {
					to, done = byteOffset(n.Data, end.at), true
				}
				if on && from < to {
					add(n, from, to)
				}
			case html.CommentNode:
				on, done = on || n == start.n, n == end.n
			case html.ElementNode:
				if on && (n.Data == "svg" || slices.Contains([]atom.Atom{atom.Img, atom.Canvas, atom.Video}, n.DataAtom)) {
					add(n, 0, 0)
				}
				if f := d.shadows[n]; f != nil && on {
					visit(f)
				}
				visit(n)
			}
			if done {
				return
			}
		}
		edge()
	}
	visit(root)
}

// byteOffset is where a count of UTF-16 units is in some text.
func byteOffset(s string, units int) int {
	for i, r := range s {
		if units <= 0 {
			return i
		}
		if units--; r > 0xffff {
			units--
		}
	}
	return len(s)
}

// selection reads the boundaries that keepSelection gives.
func (d *dom) selection(n *html.Node, at, end string) error {
	if at == "" {
		d.choose(boundary{}, boundary{})
		return nil
	}
	from, err := strconv.Atoi(at)
	var id, to int
	if err == nil {
		_, err = fmt.Sscan(end, &id, &to)
	}
	last := d.nodes[id]
	if err != nil || last == nil {
		return fmt.Errorf("invalid selection")
	}
	d.choose(boundary{n, from}, boundary{last, to})
	return nil
}

// Custom highlights are a snapshot of the live registry, independent of
// the document selection. Rebuild it after edits and registry changes.
func (d *dom) paintHighlights(raw string) error {
	var ranges []struct {
		Caret                string
		Name                 string
		Target               bool
		Start, From, End, To int
	}
	if err := json.Unmarshal([]byte(raw), &ranges); err != nil {
		return err
	}
	for _, n := range d.highlighted {
		mark(n, state.HighlightMark, "", false)
		mark(n, state.FrameHighlights, "", false)
	}
	d.highlighted = nil
	spans := map[*html.Node][]state.HighlightSpan{}
	for _, r := range ranges {
		if r.Start <= 0 || r.Start >= len(d.nodes) {
			continue
		}
		if r.Caret != "" {
			n := d.nodes[r.Start]
			if n != nil && n.Type == html.TextNode {
				at := byteOffset(n.Data, r.From)
				for start, cluster := range typography.Clusters(n.Data) {
					if end := start + len(cluster); end > at {
						spans[n] = append(spans[n], state.HighlightSpan{Caret: r.Caret, From: start, To: end})
						break
					}
				}
			}
			continue
		}
		if r.End <= 0 || r.End >= len(d.nodes) {
			continue
		}
		d.visitRange(boundary{d.nodes[r.Start], r.From}, boundary{d.nodes[r.End], r.To}, func(n *html.Node, from, to int) {
			spans[n] = append(spans[n], state.HighlightSpan{Name: r.Name, Target: r.Target, From: from, To: to})
		})
	}
	// A child document is serialized as HTML, which omits private marks.
	// Transfer its ranges separately, indexed from the document element.
	for root, f := range d.framed {
		var child map[int][]state.HighlightSpan
		i := 0
		for n := range root.Descendants() {
			if n.Type != html.ElementNode && n.Type != html.TextNode {
				continue
			}
			if list := spans[n]; len(list) > 0 {
				if child == nil {
					child = map[int][]state.HighlightSpan{}
				}
				child[i] = list
				delete(spans, n)
			}
			i++
		}
		if child != nil {
			data, err := json.Marshal(child)
			if err != nil {
				return err
			}
			mark(f.holder, state.FrameHighlights, string(data), true)
			d.highlighted = append(d.highlighted, f.holder)
			d.marked = true
		}
	}
	for n, list := range spans {
		data, err := json.Marshal(list)
		if err != nil {
			return err
		}
		mark(n, state.HighlightMark, string(data), true)
		d.highlighted = append(d.highlighted, n)
		d.marked = true
	}
	return nil
}
