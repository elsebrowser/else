package engine

import (
	"image"
	"math"
	"net/url"

	cssparser "github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"
	parser "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/layout"

	"golang.org/x/net/html"
)

// framed is the document of a frame, with a layout of its own. Its nodes have
// the same handles as those of the page.
type framed struct {
	*dom
	srcdoc bool       // document identity is independent of its inherited base URL
	holder *html.Node // the element of the page that the frame is
	bytes  int        // of its linked sheets

	// Where scripts added to the document run, unless none may.
	realm    *realm
	policies csp.List
}

// frameOf is the frame whose document a node is in, while its scripts can run.
func (d *dom) frameOf(n *html.Node) *framed {
	f := d.framed[d.root(n)]
	if f == nil || f.realm == nil || f.realm.closed || d.holdsItself(f) || d.root(f.holder) != d.nodes[1] && d.frameOf(f.holder) == nil {
		return nil
	}
	return f
}

// openFrame starts to lay out a document in a frame.
func (d *dom) openFrame(root, holder *html.Node, address string) {
	// Inline frame documents inherit the embedding document's base URL.
	srcdoc := address == "about:srcdoc"
	if srcdoc || address == "about:blank" {
		if parent := d.framed[d.root(holder)]; parent != nil && parent.base != nil {
			address = parent.base.String()
		} else if d.base != nil {
			address = d.base.String()
		}
	}
	base, _ := url.Parse(address)
	w := d.window
	w.Base, w.Sheets = address, map[string]*content.Document{}
	inner := &dom{window: w, outer: d, base: base, nodes: []*html.Node{nil, root}, ids: d.ids,
		shadows: d.shadows, hosts: d.hosts, templates: d.templates, adoptedSheets: d.adoptedSheets,
		registered: d.registered, edited: d.edited,
		motion: &style.Motion{Script: &style.Script{Of: d.original, Played: map[*html.Node][]style.Played{}}}}
	inner.motion.Script.Of = inner.original
	if d.framed == nil {
		d.framed = map[*html.Node]*framed{}
	}
	d.framed[root] = &framed{dom: inner, holder: holder, srcdoc: srcdoc}
	if parser.Drawing(holder) {
		root.Attr = append(root.Attr, html.Attribute{Key: state.FillMark})
	}
}

// fitted is where a drawing is inside the border of the object that shows it.
func (d *dom) fitted(n, shown *html.Node, g layout.Geometry) image.Rectangle {
	box := image.Rectangle{Min: image.Pt(g.Pad[3], g.Pad[0]), Max: g.Inside.Sub(image.Pt(g.Pad[1], g.Pad[2]))}
	size, known, ratio, fluid := d.pictured(shown)
	img := loadedPicture(size, ratio, fluid)
	if !known || img == nil || box.Empty() {
		return box
	}
	c := d.styles[shown]
	return decoration.Fitted(box, &c, img)
}

func (f *framed) allowSheet(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	page, err := url.Parse(f.window.URL)
	return err == nil && f.policies.Load(page, u, "style-src-elem", "style-src", "default-src")
}

// addSheet gives a frame a sheet that its document links to.
func (f *framed) addSheet(address, body string) {
	if f.bytes+len(body) > cssparser.MaxBytes {
		return
	}
	u, err := url.Parse(address)
	if err != nil {
		return
	}
	f.bytes += len(body)
	f.window.Sheets[u.String()] = &content.Document{URL: u, Body: []byte(body)}
	f.changed()
}

// holdsItself says whether a frame was moved into its own document, or into
// that of a frame in it, and so is on no page.
func (d *dom) holdsItself(f *framed) bool {
	for range len(d.framed) + 1 {
		if f = d.framed[d.root(f.holder)]; f == nil {
			return false
		}
	}
	return true
}

// within is the document that a node is laid out in, sized for the frame that
// it is in now.
func (d *dom) within(n *html.Node) *dom {
	if len(d.framed) == 0 {
		return d
	}
	f := d.framed[d.root(n)]
	if f == nil {
		return d
	}
	if d.holdsItself(f) {
		return f.dom
	}
	outer := d
	if parent := d.framed[d.root(f.holder)]; parent != nil && parent != f {
		outer = parent.dom
	}
	if d.root(f.holder) == outer.nodes[1] {
		if boxes, err := outer.sizes(f.holder, true); err == nil {
			shown := outer.shown(f.holder)
			// A frame that is zoomed shows a larger picture of the same page.
			by := outer.styles.Magnified(shown)
			box, exists := boxes[shown]
			if f.hiddenFrame == exists {
				f.hiddenFrame = !exists
				f.changed()
			}
			if !exists {
				if f.window.Width != 0 || f.window.Height != 0 {
					f.window.Width, f.window.Height = 0, 0
					f.changed()
				}
			} else {
				size := box.Inside
				if parser.Drawing(f.holder) {
					size = outer.fitted(f.holder, shown, box).Size()
				}
				size.X, size.Y = int(math.Round(float64(size.X)/by)), int(math.Round(float64(size.Y)/by))
				if size.X != f.window.Width || size.Y != f.window.Height {
					f.window.Width, f.window.Height = size.X, size.Y
					f.changed()
				}
			}
		}
	}
	// A frame's page prefers the colour scheme that its element has.
	if c, ok, err := d.within(f.holder).own(f.holder, ""); err == nil && ok && state.MarkScheme(f.nodes[1], c.FrameDark) {
		f.changed()
	}
	// The frame margins are fallbacks for the body, so keep them on
	// the document, off the element and out of its reflected attributes.
	root := f.nodes[1]
	for _, key := range []string{"marginwidth", "marginheight"} {
		v, _ := state.Attr(f.holder, key)
		old, _ := state.Attr(root, key)
		if v == old {
			continue
		}
		changed := false
		for i, a := range root.Attr {
			if a.Key == key {
				root.Attr[i].Val = v
				changed = true
				break
			}
		}
		if !changed {
			root.Attr = append(root.Attr, html.Attribute{Key: key, Val: v})
		}
		f.changed()
	}
	f.focus = d.focus
	return f.dom
}
