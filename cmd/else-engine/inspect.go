package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/source"

	"golang.org/x/net/html"
)

// Return visible fragments in paint order. The native view can hit test and
// highlight locally, even while scrolling through different raster regions.
func (e *engine) elementBoxes() []elementBox {
	ids := make(map[*html.Node]int, len(e.nodes))
	for id, n := range e.nodes {
		if n.Type == html.ElementNode {
			ids[n] = id
		}
	}
	list := e.list
	if e.prepared != nil {
		if measured, err := e.prepared.InspectLayout(list.Bounds.Dx(), e.fixedHeight, list.Zoom); err == nil {
			list = layout.AtScroll(measured, list.ScrollTop)
		}
	}
	boxes := layerBoxes(list, ids, false)
	if list.Fixed != nil {
		boxes = append(boxes, layerBoxes(list.Fixed, ids, true)...)
	}
	return boxes
}

func layerBoxes(list *paint.List, ids map[*html.Node]int, isFixed bool) []elementBox {
	boxes := []elementBox{}
	for _, b := range list.Boxes {
		id, ok := ids[b.Node]
		if !ok || b.Content {
			continue
		}
		clip := list.Bounds
		if b.Clip != nil {
			clip = clip.Intersect(*b.Clip)
		}
		inset := func(r image.Rectangle, distances [4]int, sign int) image.Rectangle {
			r.Min = r.Min.Add(image.Pt(sign*distances[3], sign*distances[0]))
			r.Max = r.Max.Sub(image.Pt(sign*distances[1], sign*distances[2]))
			return r
		}
		bounds := b.Bounds.Intersect(clip)
		padding := inset(b.Bounds, b.Border, 1)
		model := &ipc.BoxModel{
			Padding: padding.Intersect(clip),
			Content: inset(padding, b.Padding, 1).Intersect(clip),
			Margin:  inset(b.Bounds, b.Margin, -1).Intersect(clip),
		}
		if !bounds.Empty() || !model.Margin.Empty() {
			boxes = append(boxes, elementBox{Fixed: isFixed, Node: id, Bounds: bounds, Model: model})
		}
	}
	return boxes
}

// Inspection only reads the retained page and its resources.
func (e *engine) inspect(r request) ([]byte, error) {
	if e.prepared == nil || r.Generation != e.generation {
		return nil, errors.New("page is no longer available")
	}
	p := e.prepared.Page
	switch r.Type {
	case "images":
		return json.Marshal(e.pageImages(r.Node))
	case "typography":
		if e.list == nil {
			return nil, errors.New("layout unavailable")
		}
		data, err := json.Marshal(e.prepared.TextSamples(e.list, image.Rect(0, 0, e.list.Bounds.Dx(), e.fixedHeight)))
		if err != nil {
			return nil, err
		}
		return json.Marshal(sourceView{Text: string(data), Spans: []sourceSpan{}})
	case "digest":
		return json.Marshal(sourceView{Text: fmt.Sprintf("%x", sha256.Sum256(p.Source)), Spans: []sourceSpan{}})
	case "source":
		if p.MediaType != "text/html" {
			return json.Marshal(sourceView{Text: string(p.Source), Spans: []sourceSpan{}})
		}
		return json.Marshal(source.HTML(p.Source, r.Formatted))
	case "dom":
		nodes := []treeNode{}
		if p.DOM == nil {
			return json.Marshal(nodes)
		}
		ids := map[*html.Node]int{p.DOM: -1}
		for n := range p.DOM.Descendants() {
			label, spans, ok := source.Node(n)
			if !ok {
				continue
			}
			ids[n] = len(nodes)
			nodes = append(nodes, treeNode{Parent: ids[n.Parent], Label: label, Element: n.Type == html.ElementNode, Spans: spans})
		}
		e.nodes = make([]*html.Node, len(nodes))
		for n, id := range ids {
			if id >= 0 {
				e.nodes[id] = n
			}
		}
		return json.Marshal(nodes)
	case "boxes":
		if e.list == nil || e.nodes == nil {
			return nil, errors.New("load the DOM before inspecting elements")
		}
		return json.Marshal(e.elementBoxes())
	case "styles":
		if r.Node < 0 || r.Node >= len(e.nodes) || e.list == nil {
			return nil, errors.New("select an element in the DOM")
		}
		width := e.list.Bounds.Dx()
		e.prepared.EnsureStyles(width)
		c, ok := e.prepared.Styles[e.nodes[r.Node]]
		if !ok {
			return nil, errors.New("no computed style for this node")
		}
		matched := style.MatchedCSS(p.DOM, e.nodes[r.Node], e.prepared.Sheets, width)
		return json.Marshal(source.Declarations(matched + "/* Computed style */\n" + c.CSS()))

	}
	return nil, errors.New("unknown inspection request")
}
