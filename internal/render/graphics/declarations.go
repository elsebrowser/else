package graphics

import (
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// DeclaredAssets enumerates original addresses before the script worker
// sees the document. Include all responsive candidates so changing screen
// size does not change their network policy. Discovery performs no I/O.
func DeclaredAssets(root *html.Node, base *url.URL, sheets map[string]*content.Document, upgrade weburl.Upgrade, visit func(*url.URL, resource.ResourceKind)) {
	add := func(base *url.URL, raw string, kind resource.ResourceKind) {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			return
		}
		if u := upgrade.Resolve(base, raw); u != nil && u.User == nil {
			visit(u, kind)
		}
	}
	scan := func(base *url.URL, src string) {
		parser.ResourceURLs(src, func(address string, font bool) {
			kind := resource.Image
			if font {
				kind = resource.Font
			}
			add(base, address, kind)
		})
	}
	for raw, doc := range sheets {
		add(base, raw, resource.Sheet)
		if doc != nil {
			scan(doc.URL, string(doc.Body))
		}
	}
	selection := sheet.Selection{Dark: state.PrefersDark(root)}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if value, ok := state.Attr(n, "style"); ok {
			scan(base, value)
		}
		switch n.DataAtom {
		case atom.Style:
			if n.FirstChild != nil {
				scan(base, n.FirstChild.Data)
			}
		case atom.Link:
			if href, ok := selection.LinkedSheet(n); ok {
				if inline := sheet.Inline(href); inline != nil {
					scan(base, string(inline.Body))
				} else {
					add(base, href, resource.Sheet)
				}
			}
		case atom.Iframe:
			if _, inline := state.Attr(n, "srcdoc"); !inline {
				src, _ := state.Attr(n, "src")
				add(base, src, resource.Frame)
			}
		case atom.Video:
			poster, _ := state.Attr(n, "poster")
			add(base, poster, resource.Image)
			src, _ := state.Attr(n, "src")
			add(base, src, resource.Video)
		case atom.Img, atom.Source:
			if n.DataAtom == atom.Source && n.Parent != nil && n.Parent.DataAtom == atom.Video {
				src, _ := state.Attr(n, "src")
				add(base, src, resource.Video)
				continue
			}
			if n.DataAtom == atom.Img {
				src, _ := state.Attr(n, "src")
				add(base, src, resource.Image)
			}
			set, _ := state.Attr(n, "srcset")
			for set != "" {
				var src string
				src, _, set = srcset.Next(set)
				add(base, src, resource.Image)
			}
		default:
			if n.Namespace == "svg" && n.Data == "use" {
				href, _ := state.Attr(n, "href")
				add(base, href, resource.Image)
			}
		}
	}
}
