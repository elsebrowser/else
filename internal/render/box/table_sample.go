package box

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// SampleRows makes a private tree for a single geometry read. With no
// selectors, adjacent plain empty rows between span boundaries have the
// same columns and intrinsic sizes. Keep the requested row separate.
// The caller must exclude external styles and use the returned tree only
// for measurement, never for painting or selector queries.
func (s *StyleBuffer) SampleRows(root, target *html.Node) (*html.Node, *html.Node) {
	s.repeats = nil
	var runs map[*html.Node]int
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.DataAtom {
		case atom.Style, atom.Link, atom.Img, atom.Svg, atom.Iframe, atom.Canvas, atom.Video, atom.Object, atom.Embed:
			return nil, nil
		case atom.Tbody:
			if n.Parent.DataAtom == atom.Table && n.Parent.Parent != nil && n.Parent.Parent.DataAtom == atom.Body {
				if !sampleGroup(n, target, &runs) {
					return nil, nil
				}
			}
		}
		// Keep this probe to native table layout. In particular, display
		// overrides, generated boxes and fixed heights can change the
		// number or distribution of rows.
		if _, hidden := state.Attr(n, "hidden"); hidden && (n.DataAtom == atom.Tr || n.DataAtom == atom.Td || n.DataAtom == atom.Th) {
			return nil, nil
		}
		if v, ok := state.Attr(n, "style"); ok {
			for _, decl := range strings.Split(v, ";") {
				name, _, _ := strings.Cut(decl, ":")
				if name = strings.TrimSpace(name); name != "" && name != "float" && name != "margin" {
					return nil, nil
				}
			}
		}
		if n.DataAtom == atom.Table {
			if _, ok := state.Attr(n, "height"); ok {
				return nil, nil
			}
		}
	}
	if len(runs) == 0 {
		return nil, nil
	}
	s.repeats = make(map[*html.Node]int, len(runs))
	var selected *html.Node
	var copyTree func(*html.Node) *html.Node
	copyTree = func(n *html.Node) *html.Node {
		c := &html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Namespace: n.Namespace, Attr: slices.Clone(n.Attr)}
		if n == target {
			selected = c
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			child := copyTree(k)
			c.AppendChild(child)
			if count := runs[k]; count > 1 {
				s.repeats[child] = count
				for range count - 1 {
					k = k.NextSibling
				}
			}
		}
		return c
	}
	tree := copyTree(root)
	return tree, selected
}

// Reject malformed groups. Anonymous rows would invalidate our line numbers.
func sampleGroup(group, target *html.Node, runs *map[*html.Node]int) bool {
	var start *html.Node
	var count, columns, index int
	ends := map[int]bool{}
	finish := func() {
		// A small run is cheaper to lay out normally and cache.
		if count >= 32 {
			if *runs == nil {
				*runs = make(map[*html.Node]int)
			}
			(*runs)[start] = count
		}
		start, count = nil, 0
	}
	for row := range group.ChildNodes() {
		if row.DataAtom != atom.Tr {
			if row.Type == html.ElementNode || row.Type == html.TextNode && strings.TrimSpace(row.Data) != "" {
				return false
			}
			finish()
			continue
		}
		plain := row != target && len(row.Attr) == 0
		width := 0
		for cell := range row.ChildNodes() {
			if cell.DataAtom != atom.Td && cell.DataAtom != atom.Th {
				if cell.Type == html.ElementNode || cell.Type == html.TextNode && strings.TrimSpace(cell.Data) != "" {
					return false
				}
				plain = false
				continue
			}
			if span := rowSpan(cell, maxRowSpan+1); span > 1 && span <= maxRowSpan {
				ends[index+span] = true
			}
			plain = plain && cell != target && cell.DataAtom == atom.Td && cell.FirstChild == nil && len(cell.Attr) == 0
			width++
		}
		if !plain || width != columns || ends[index] {
			finish()
		}
		if plain {
			if count == 0 {
				start, columns = row, width
			}
			count++
		}
		index++
	}
	finish()
	return true
}
