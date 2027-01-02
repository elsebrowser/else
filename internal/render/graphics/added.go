package graphics

import (
	"iter"
	"unicode"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/layout"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Ready hides the advertisements among nodes that were added to a page, and
// reports whether the rest can be shown with what the page has loaded.
func Ready(p *layout.Prepared, added []*html.Node, filter MediaFilter) bool {
	var nodes iter.Seq[*html.Node] = func(yield func(*html.Node) bool) {
		for _, n := range added {
			if !yield(n) {
				return
			}
			for k := range n.Descendants() {
				if !yield(k) {
					return
				}
			}
		}
	}
	if filter != nil {
		hideAds(p, nodes, 1, filter)
	}
	ready := true
	visitImagesOf(p, nodes, func(*html.Node) bool { return true }, func(_ *html.Node, source style.ImageSource) {
		ready = ready && (source.Src == "" || p.Backgrounds[source] != nil)
	})
	for n := range nodes {
		switch {
		case n.Type == html.TextNode:
			ready = ready && covered(p, n)
		case n.DataAtom == atom.Svg && n.Namespace == "svg":
			ready = ready && p.Draw != nil && p.Draw(n)
		}
	}
	return ready
}

// covered reports whether the fonts of a text are those that it would have if the
// page had been loaded with it.
func covered(p *layout.Prepared, n *html.Node) bool {
	c, ok := p.Styles[n.Parent]
	if !ok || len(p.WebFamilies) == 0 {
		return true
	}
	web := false
	for key := range c.FontKeys {
		if p.WebFamilies[key.Family] {
			web = true
			if p.Fonts[key] == nil {
				return false
			}
		}
	}
	// Some fonts are left out while no text has any letter of theirs.
	for _, r := range n.Data {
		if web && r > unicode.MaxLatin1 {
			return false
		}
	}
	return true
}
