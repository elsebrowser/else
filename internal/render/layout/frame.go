package layout

import (
	"image"
	"net/url"

	domframe "github.com/elsebrowser/else/internal/dom/frame"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// frameTop is how far down the page in a frame starts, which is at what the
// fragment of its address names, or where the page itself snaps.
func (p *Prepared) frameTop(frame *html.Node, list *paint.List, size image.Point) int {
	most := image.Pt(0, max(0, list.Bounds.Dy()-size.Y))
	if most.Y == 0 {
		return 0
	}
	if root := p.root(); root != nil {
		for n := range root.ChildNodes() {
			if n.DataAtom == atom.Html {
				if at, ok := state.Scrolled(n, p.Styles.ScrollZoom(n)); ok {
					return max(0, min(most.Y, at.Y))
				}
			}
		}
	}
	var port *paint.SnapPort
	for _, s := range list.Snaps {
		if s.Node.DataAtom == atom.Html {
			port = s
		}
	}
	var at image.Point
	if n := p.target(domframe.Source(frame)); n != nil {
		p.ensureFullViewport(size.X, size.Y)
		boxes, err := p.MeasureWithCleanup(size.X, size.Y, nil)
		if err != nil {
			return 0
		}
		area := paint.SnapArea{Bounds: boxes[n].Bounds, Align: [2]paint.SnapAlign{0, paint.SnapStart}}
		view := paint.SnapPort{Size: size}
		// It goes where it says that it snaps, even in a page that doesn't.
		if c := p.Styles[n]; c.Snap != nil {
			area.Bounds.Min.Y -= int(c.Snap.Margin[0])
			area.Bounds.Max.Y += int(c.Snap.Margin[2])
			switch c.Snap.Align[0] {
			case "center":
				area.Align[1] = paint.SnapCenter
			case "end":
				area.Align[1] = paint.SnapEnd
			}
		}
		for top := range p.root().ChildNodes() {
			if c := p.Styles[top]; c.Snap != nil {
				for _, side := range []int{0, 2} {
					if pad := c.Snap.Padding[side]; pad.Set {
						view.Padding[side] = max(0, pad.Pixels(size.Y))
					}
				}
			}
		}
		at.Y = view.At(&area, 1, image.Point{}, most)
	}
	if port != nil {
		at = port.Snap(at, at, image.Point{}, most, false)
	}
	return at.Y
}

// target is the element that the fragment of an address names.
func (p *Prepared) target(address string) *html.Node {
	u, err := url.Parse(address)
	if err != nil || u.Fragment == "" {
		return nil
	}
	for n := range p.root().Descendants() {
		if id, ok := state.Attr(n, "id"); ok && id == u.Fragment {
			return n
		}
	}
	return nil
}

// frameLeft is how far across a script has scrolled the page in a frame, which
// it was kept from taking past the end.
func (p *Prepared) frameLeft() int {
	root := p.root()
	if root == nil {
		return 0
	}
	for n := range root.ChildNodes() {
		if n.DataAtom == atom.Html {
			at, _ := state.Scrolled(n, p.Styles.ScrollZoom(n))
			return at.X
		}
	}
	return 0
}
