package layout

import (
	"image"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Pointer is where the pointer is on a page, and on the layer that is fixed in
// front of it.
type Pointer struct {
	Page, Fixed image.Point
	Away        bool // It isn't on the page at all.
	Pressed     bool
}

// Points is whether the page can look different with the pointer elsewhere.
func (p *Prepared) Points() bool {
	return p.Motion != nil && p.render != nil && p.render.last != nil && (p.Scripted || p.render.last.Points())
}

// UsesFocus reports whether moving focus can change styles or reveal skipped content.
func (p *Prepared) UsesFocus() bool {
	// Selected text has its own cascade, separate from the page's rules.
	return p.SkipDistant || p.render == nil || p.render.last == nil || p.render.last.UsesFocus() || selected(p.root())
}

// Over is the element that the pointer is on, if any.
func Over(list *paint.List, at Pointer) *html.Node {
	if at.Away {
		return nil
	}
	if over := hit(list.Fixed, at.Fixed); over != nil {
		return over
	}
	return hit(list, at.Page)
}

// MarkPointer marks the elements that the pointer is on and is pressing in a
// document that hasn't been laid out. Its page needs PointerAt too.
func MarkPointer(over, pressed *html.Node) {
	for mark, n := range map[string]*html.Node{state.HoverMark: over, state.ActiveMark: pressed} {
		for ; n != nil; n = n.Parent {
			if n.Type == html.ElementNode {
				n.Attr = append(n.Attr, html.Attribute{Key: mark})
			}
		}
	}
}

func (p *Prepared) PointerAt(over, pressed *html.Node) { p.over, p.pressed = over, pressed }

// Point moves the pointer on a page as a list shows it. It returns the elements
// to style again, for Advance.
func (p *Prepared) Point(list *paint.List, at Pointer) []styles.Restyle {
	if !p.Points() {
		return nil
	}
	var pressed *html.Node
	over := Over(list, at)
	if at.Pressed {
		// It stays on what it was pressed on.
		if pressed = p.pressed; pressed == nil {
			pressed = over
		}
	}
	out := append(p.render.last.Point(state.HoverMark, p.over, over), p.render.last.Point(state.ActiveMark, p.pressed, pressed)...)
	p.over, p.pressed = over, pressed
	return out
}

// Restyled is what to give Advance after the style attribute of an element has
// changed only in some properties. It is false if the page has to be prepared
// again.
func (p *Prepared) Restyled(n *html.Node, from, to string, names []string) (styles.Restyle, bool) {
	if p.Motion == nil || p.render == nil || p.render.last == nil {
		return styles.Restyle{}, false
	}
	return p.render.last.Restyled(n, from, to, names)
}

func hit(list *paint.List, at image.Point) *html.Node {
	if list == nil {
		return nil
	}
	for i := len(list.Hits) - 1; i >= 0; i-- {
		if list.Hits[i].In(at) {
			return list.Hits[i].Node
		}
	}
	return nil
}
