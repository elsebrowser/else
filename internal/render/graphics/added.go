package graphics

import (
	"iter"
	"maps"
	"slices"
	"unicode"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/layout"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Ready hides the advertisements among nodes that were added to a page, and
// reports whether they and others that were styled again can be shown with what
// the page has loaded. What is in those nodes counts too.
func Ready(p *layout.Prepared, added, restyled []*html.Node, filter MediaFilter) bool {
	if filter != nil {
		hideAds(p, all(added), 1, filter)
		// Something else can be an advertisement by its new name, or no longer be.
		was, hidden := map[*html.Node]bool{}, p.HiddenAds
		p.HiddenAds = nil
		for n := range all(restyled) {
			if hidden[n] {
				was[n] = true
			}
		}
		hideAds(p, all(restyled), 1, filter)
		now := p.HiddenAds
		if p.HiddenAds = hidden; !maps.Equal(was, now) {
			return false
		}
	}
	ready := true
	visitImagesOf(p, all(slices.Concat(added, restyled)), func(*html.Node) bool { return true }, func(n *html.Node, source style.ImageSource) {
		img := p.Backgrounds[source]
		ready = ready && (source.Src == "" || img != nil)
		if n != nil && img != nil {
			p.Images[n] = img
		}
	})
	for n := range all(added) {
		if n.DataAtom == atom.Svg && n.Namespace == "svg" {
			ready = ready && p.Draw != nil && p.Draw(n)
		}
	}
	for n := range all(slices.Concat(added, restyled)) {
		ready = ready && (n.Type != html.TextNode || covered(p, n))
	}
	return ready
}

// all visits some nodes and all that is in them.
func all(list []*html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		for _, n := range list {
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
