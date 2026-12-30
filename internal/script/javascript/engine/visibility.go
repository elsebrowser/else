package engine

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// holdingStyles lets focus and visibility checks inspect just the element
// and its ancestors, even on pages with thousands of unrelated elements.
func (d *dom) holdingStyles(n *html.Node) (style.Map, error) {
	if d.styles == nil || len(d.restyled) > 0 {
		sheets, err := d.sheets()
		if err != nil {
			return nil, err
		}
		if held, ok := d.glance(d.shown(n), sheets); ok {
			return held, nil
		}
		d.restyle(sheets)
	}
	return d.styles, nil
}

// unrendered says why an element has no box that can be seen: "none" if it or
// an ancestor has no box at all, "skipped" if an ancestor hides its contents
// with content-visibility, "idle" if one only does so while it is far from
// view, and nothing if it is rendered.
func (d *dom) unrendered(n *html.Node) (string, error) {
	styles, err := d.holdingStyles(n)
	if err != nil {
		return "", err
	}
	return d.hiddenBy(n, styles), nil
}

func (d *dom) hiddenBy(n *html.Node, styles style.Map) string {
	if d.root(n) != d.nodes[1] {
		return "none"
	}
	why := ""
	for p := d.shown(n); p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		c, ok := styles[p]
		if !ok || c.Display == style.None {
			return "none"
		}
		if p.Parent != nil && p.Parent.DataAtom == atom.Details {
			if summary, open := state.Details(p.Parent); !open && p != summary {
				return "skipped"
			}
		}
		if p != d.shown(n) && d.skips(p, c) {
			if c.Skipped {
				return "skipped"
			}
			why = "idle"
		}
	}
	return why
}

func (d *dom) remember(n *html.Node, size image.Point) {
	if size.X < 0 && size.Y < 0 {
		delete(d.remembered, n)
		mark(n, state.SizeMark, "", false)
		return
	}
	if d.remembered == nil {
		d.remembered = map[*html.Node]image.Point{}
	}
	d.remembered[n] = size
	mark(n, state.SizeMark, fmt.Sprint(size.X, size.Y), true)
	d.marked = true
}

// relevance settles, once a frame, which content-visibility: auto elements
// skip their contents. It returns the elements whose state is new, each
// followed by whether it now skips. One that is shown stays so until the next
// frame, wherever it goes.
func (d *dom) relevance() (any, error) {
	out := []any{}
	if !d.window.SkipDistant {
		return out, nil
	}
	if !d.tracksVisibility() {
		d.kept, d.reported, d.near = nil, nil, nil
		return out, nil
	}
	if _, _, err := d.computed(d.nodes[1], ""); err != nil {
		return nil, err
	}
	for n := range d.remembered {
		if d.root(n) != d.nodes[1] {
			d.remember(n, image.Pt(-1, -1))
		}
	}
	for _, frame := range d.framed {
		if d.root(frame.holder) == d.nodes[1] && (frame.styles != nil || len(frame.remembered) > 0) {
			if _, err := frame.relevance(); err != nil {
				return nil, err
			}
		}
	}
	var autos, sized []*html.Node
	for n := range d.view().Descendants() {
		c, ok := d.styles[n]
		if !ok || d.original(n) == nil {
			continue
		}
		if c.Skippable {
			autos = append(autos, d.original(n))
		}
		if c.RememberWidth || c.RememberHeight {
			sized = append(sized, n)
		}
	}
	// contain-intrinsic-size: auto remembers the size of what isn't skipped.
	if len(sized) != 0 && d.layout(nil) == nil {
		changed := false
		for _, n := range sized {
			c, g := d.styles[n], d.boxes[n]
			if _, boxed := d.boxes[n]; !boxed || d.skips(n, c) || c.Display == style.Inline && g.Inside == (image.Point{}) {
				continue
			}
			if why, _ := d.unrendered(n); why != "" {
				continue
			}
			zoom := d.styles.Magnified(n)
			size := image.Pt(int(math.Round(float64(g.Inside.X)/zoom-c.Padding[1].Value-c.Padding[3].Value)), int(math.Round(float64(g.Inside.Y)/zoom-c.Padding[0].Value-c.Padding[2].Value)))
			if !c.RememberWidth {
				size.X = -1
			}
			if !c.RememberHeight {
				size.Y = -1
			}
			if c.Sideways {
				size.X, size.Y = size.Y, size.X
			}
			original := d.original(n)
			if old, ok := d.remembered[original]; !ok || old != size {
				d.remember(original, size)
				changed = changed || c.Skippable
			}
		}
		if changed {
			d.unplace()
		}
	}
	reported, last := d.reported, d.near
	d.kept, d.reported, d.near = nil, nil, nil
	if len(autos) == 0 {
		return out, nil
	}
	d.unplace()
	if err := d.layout(nil); err != nil {
		return nil, err
	}
	d.kept, d.reported, d.near = map[*html.Node]bool{}, map[*html.Node]bool{}, map[*html.Node]bool{}
	lost := false
	for _, n := range autos {
		// One that loses its reason to be shown is skipped a frame later.
		if !d.boxes[d.shown(n)].Skips {
			d.near[n], d.kept[n] = true, true
		} else if last[n] {
			d.kept[n], lost = true, true
		}
		skipped := !d.kept[n]
		if skipped {
			if _, ok := state.Attr(n, state.RevealMark); ok {
				mark(n, state.RevealMark, "", false)
				if shown := d.shown(n); shown != nil && shown != n {
					mark(shown, state.RevealMark, "", false)
				}
				d.marked = true
			}
		}
		if was, told := reported[n]; !told || was != skipped {
			out = append(out, d.id(n), skipped)
		}
		d.reported[n] = skipped
	}
	if lost {
		d.unplace()
	}
	return out, nil
}

// skips reports whether an element of the view hides its contents with
// content-visibility, which one set to auto does while it is far from view.
func (d *dom) skips(n *html.Node, c style.Computed) bool {
	if c.Skipped || !c.Skippable || !d.window.SkipDistant {
		return c.Skipped
	}
	if d.layout(nil) != nil {
		return false
	}
	return d.boxes[n].Skips
}

// reveal makes the target measurable before scrolling. A distant auto
// ancestor's estimated size can differ from its laid-out size. Keep it
// relevant until the next visibility update, even if scrolling gets clipped.
func (d *dom) reveal(n *html.Node) (bool, error) {
	styles, err := d.holdingStyles(n)
	if err != nil {
		return false, err
	}
	shown := d.shown(n)
	if shown == nil || styles[shown].Contents {
		return false, nil
	}
	switch d.hiddenBy(n, styles) {
	case "":
		return true, nil
	case "idle":
		if d.kept == nil {
			d.kept = map[*html.Node]bool{}
		}
		if d.near == nil {
			d.near = map[*html.Node]bool{}
		}
		for p := shown.Parent; p != nil; p = p.Parent {
			if styles[p].Skippable {
				if original := d.original(p); original != nil {
					d.kept[original], d.near[original] = true, true
					mark(original, state.RevealMark, "", true)
					if original != p {
						mark(p, state.RevealMark, "", true)
					}
					d.marked = true
				}
			}
		}
		d.unplace()
		return true, nil
	}
	return false, nil
}

// visibility gives what checkVisibility asks of an element: why it isn't
// rendered, as unrendered says, whether it or an ancestor is fully
// transparent, and whether it is hidden by the visibility property.
func (d *dom) visibility(n *html.Node) (any, error) {
	styles, err := d.holdingStyles(n)
	if err != nil {
		return nil, err
	}
	why := d.hiddenBy(n, styles)
	if why == "none" {
		return []any{"none", false, false}, nil
	}
	own := styles[d.shown(n)]
	if own.Contents && why != "skipped" {
		why = "contents"
	}
	clear := false
	for p := d.shown(n); p != nil; p = p.Parent {
		if c, ok := styles[p]; ok && p.Type == html.ElementNode && c.Fade >= 1 {
			clear = true
		}
	}
	return []any{why, clear, own.Declared("visibility") != "visible"}, nil
}

// hit lists the elements whose boxes hold a point given as "x,y", the
// innermost first. Paint order is taken to be document order.
func (d *dom) hit(point string) (any, error) {
	found := []any{}
	x, y, ok := strings.Cut(point, ",")
	px, errX := strconv.ParseFloat(x, 64)
	py, errY := strconv.ParseFloat(y, 64)
	if !ok || errX != nil || errY != nil {
		return found, nil
	}
	if d.hits == nil {
		// Pages that never ask this do without the areas.
		d.hits = &layout.Hits{}
		d.unplace()
	}
	if err := d.layout(nil); err != nil {
		return nil, err
	}
	at := image.Pt(int(math.Floor(px)), int(math.Floor(py)))
	if !at.In(image.Rect(0, 0, d.window.Width, d.window.Height)) {
		return found, nil
	}
	var page *html.Node
	for n := range d.view().ChildNodes() {
		if n.Type == html.ElementNode {
			page = n
		}
	}
	if page == nil {
		return found, nil
	}
	// What a rule adds to an element is part of it, wherever that is.
	makers := map[*html.Node]*html.Node{}
	skipped := map[*html.Node]bool{}
	for n, c := range d.styles {
		if c.Skipped || c.Skippable && d.window.SkipDistant && d.boxes[n].Skips {
			skipped[n] = true
		}
		for _, made := range []*html.Node{c.Before, c.After, c.Marker, c.Behind} {
			if made != nil {
				makers[made] = n
			}
		}
	}
	texts := false
	add := func(hits []paint.Hit, at image.Point) {
		for _, h := range slices.Backward(hits) {
			// Only the first of those found can be known by its text.
			if !h.In(at) || h.Text && len(found) > 0 {
				continue
			}
			n := h.Node
			for up := n; up != nil; {
				// A ::before can have a ::marker of its own.
				if by := makers[up]; by != nil {
					n, up = by, by
				} else {
					up = up.Parent
				}
			}
			// Geometry queries still need boxes inside a skipped subtree.
			// Their descendants do not participate in pointer hit testing.
			if n == nil {
				continue
			}
			hidden := false
			for up := n.Parent; len(skipped) > 0 && up != nil; up = up.Parent {
				if skipped[up] {
					hidden = true
					break
				}
			}
			if hidden {
				continue
			}
			if source := d.original(n); source != nil && n != page {
				found = append(found, d.id(source))
				texts = texts || h.Text
			}
		}
	}
	add(d.hits.Fixed, at)
	add(d.hits.Page, at.Add(scrolled(page)))
	// The page itself is under everything.
	return append([]any{texts}, append(found, d.id(d.original(page)))...), nil
}

func (d *dom) needsVisibilityFrame() bool {
	if !d.window.SkipDistant || d.boxes != nil {
		return false
	}
	return len(d.restyled) > 0 || len(d.reported) > 0 || d.styles == nil && d.tracksVisibility()
}

// Without a stylesheet or a relevant inline declaration a frame cannot
// request content visibility tracking or remembered intrinsic sizes.
func (d *dom) tracksVisibility() bool {
	if d.styles != nil || len(d.framed) > 0 || len(d.remembered) > 0 || len(d.window.Sheets) > 0 {
		return true
	}
	root := d.view()
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.DataAtom == atom.Style || n.DataAtom == atom.Link {
			return true
		}
		if v, ok := state.Attr(n, "style"); ok {
			v = strings.ToLower(v)
			if strings.Contains(v, "contain") || strings.Contains(v, "visibility") || strings.Contains(v, "\\") {
				return true
			}
		}
	}
	return false
}
