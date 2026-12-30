package box

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// drawn reports whether an element is an SVG in the page.
func drawn(n *html.Node) bool { return n.Namespace == "svg" && n.DataAtom == atom.Svg }

// extentOf reads the width or height attribute of an SVG, if it is an absolute length.
func extentOf(n *html.Node, key string) (unit, bool) {
	v, _ := state.Attr(n, key)
	if strings.Contains(v, "(") {
		return 0, false
	}
	x, kind, ok := value.ResolveDimension(v, nil)
	if !ok || kind != value.KindNumber && kind != value.KindLength || x < 0 {
		return 0, false
	}
	return units(min(x, 1<<20)), true
}

// sketch returns the size and ratio that an SVG in the page has by itself.
// It is fluid if it has a ratio but no size, as it then fills the space it has.
func sketch(b *Box) (w, h unit, ratio float64, fluid bool) {
	w, okW := extentOf(b.Node, "width")
	h, okH := extentOf(b.Node, "height")
	if w > 0 && h > 0 {
		ratio = float64(w) / float64(h)
	} else {
		view, _ := state.Attr(b.Node, "viewBox")
		sides := strings.FieldsFunc(view, func(r rune) bool { return strings.ContainsRune(", \t\r\n\f", r) })
		if len(sides) == 4 {
			x, _ := value.Number(sides[2])
			y, _ := value.Number(sides[3])
			if x > 0 && y > 0 {
				ratio = x / y
			}
		}
	}
	if r := b.Style.AspectRatio; r > 0 && (ratio == 0 || !b.Style.AutoRatio) {
		ratio = r
	}
	switch {
	case ratio > 0 && okW:
		h = scaled(w, 1/ratio)
	case ratio > 0 && okH:
		w = scaled(h, ratio)
	case ratio > 0:
		w = min(px(300), scaled(px(150), ratio))
		return w, scaled(w, 1/ratio), ratio, true
	}
	if !okW && ratio == 0 {
		w = px(300)
	}
	if !okH && ratio == 0 {
		h = px(150)
	}
	return w, h, ratio, false
}
