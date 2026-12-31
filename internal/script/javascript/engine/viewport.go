package engine

import (
	"net/url"
	"runtime"
	"runtime/metrics"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/fontface"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/webfont"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (d *dom) compile(sheets sheet.Sheets) {
	if d.cascade == nil {
		d.cascade = style.CompileViewport(d.view(), sheets, d.window.Width, d.window.Height)
		d.cascade.DeferUnboxed()
		d.cascade.Watch(d.motion)
	}
}

// A typing effect can change the geometry each frame without changing
// which elements match. Keep :empty, automatic direction and ::first-letter
// on the full path whenever the edit could affect them.
func (d *dom) localText(n *html.Node, text string) bool {
	if n.Type == html.TextNode {
		n = n.Parent
	}
	if n == nil || n.FirstChild == nil || n.FirstChild != n.LastChild {
		return false
	}
	old := n.FirstChild
	return old.Type == html.TextNode && old.Data != "" && text != "" &&
		d.cascade != nil && d.localInsertion(n, old) && !d.cascade.UsesFirstLetter()
}

// Limit incremental child edits to ordinary content. Sheet, form and document
// changes can have effects elsewhere, as can automatic text direction.
func (d *dom) localInsertion(parent, child *html.Node) bool {
	if parent == nil || d.copies != nil || d.styles == nil || d.contained || child == nil || len(d.restyled) >= maxRestyled {
		return false
	}
	if !d.treeEdited && (d.cascade == nil || len(d.restyled) != 0) {
		return false
	}
	if _, ok := d.styles[parent]; !ok || parent.Namespace != "" {
		return false
	}
	switch parent.DataAtom {
	case atom.Div, atom.Span, atom.Section, atom.Article, atom.Main, atom.Nav, atom.Aside, atom.Ul, atom.Ol, atom.Li, atom.P:
	default:
		return false
	}
	for n := parent; n != nil; n = n.Parent {
		switch n.DataAtom {
		case atom.Bdi, atom.Style, atom.Title, atom.Textarea:
			return false
		}
		if dir, _ := state.Attr(n, "dir"); strings.EqualFold(dir, "auto") {
			return false
		}
	}
	ordinary := func(n *html.Node) bool {
		if n.Type == html.TextNode || n.Type == html.CommentNode {
			return true
		}
		if n.Type != html.ElementNode || n.Namespace != "" {
			return false
		}
		switch n.DataAtom {
		case atom.Div, atom.Span, atom.Ul, atom.Li, atom.A, atom.Img, atom.P, atom.B, atom.I, atom.Strong, atom.Em:
			text, _ := state.Attr(n, "style")
			return !asksContainer(text)
		}
		return false
	}
	if child.Type != fragmentNode && !ordinary(child) {
		return false
	}
	for n := range child.Descendants() {
		if !ordinary(n) {
			return false
		}
	}
	return true
}

// Check a departure while the old rules still exist. A move needs both
// parents. Insertions may be batched until the next style read.
func (d *dom) localChange(from, to, child *html.Node) bool {
	if from == nil && to == nil || to != nil && !d.localInsertion(to, child) {
		return false
	}
	if from != nil {
		if d.cascade == nil || !d.localInsertion(from, child) {
			return false
		}
		root := d.cascade.ChildRoot(from)
		if root == nil {
			return false
		}
		d.restyled = append(d.restyled, root)
	}
	if to != nil && !slices.Contains(d.restyled, to) {
		d.restyled = append(d.restyled, to)
	}
	d.treeEdited = true
	d.cascade = nil
	d.unplace()
	d.highlights = nil
	return true
}

// restyle brings the styles up to date, for only part of the page if the edits
// since the last time allow it.
func (d *dom) restyle(sheets sheet.Sheets) {
	d.pendingStyle = false
	if d.treeEdited {
		d.treeEdited = false
		if d.styles != nil {
			d.compile(sheets)
			for i, parent := range d.restyled {
				root := d.cascade.ChildRoot(parent)
				if root == nil {
					d.styles = nil
					break
				}
				d.restyled[i] = root
			}
		}
	}
	edited := d.restyled
	d.restyled = nil
	// An edit that starts to ask about containers needs them measured.
	asks := d.unasked && slices.ContainsFunc(edited, func(n *html.Node) bool {
		text, _ := state.Attr(n, "style")
		return asksContainer(text) || n.Namespace == "svg" && (n.Data == "rect" || n.Data == "animate")
	})
	if d.styles != nil && len(edited) > 0 && (d.cascade == nil || d.contained || asks || !d.cascade.Again(d.styles, d.faces, edited)) {
		d.styles = nil
	}
	if d.styles != nil && slices.ContainsFunc(edited, d.newFamily) {
		d.styles = nil
	}
	if d.styles == nil {
		d.styles = d.viewportStyles(sheets)
	}
	// An axis loses its previous size as soon as auto goes away while
	// the element has a box. A disconnected subtree gets until next frame.
	for n, size := range d.remembered {
		shown := d.shown(n)
		c, ok := d.styles[shown]
		if !ok || hides(d.styles, shown) {
			continue
		}
		inline, block := c.RememberWidth, c.RememberHeight
		if c.Sideways {
			inline, block = block, inline
		}
		old := size
		if !inline {
			size.X = -1
		}
		if !block {
			size.Y = -1
		}
		if old != size {
			d.remember(n, size)
		}
	}
}

// newFamily is whether an element or something in it has a font family that no
// element had when the faces of the page were found.
func (d *dom) newFamily(n *html.Node) bool {
	lacks := func(n *html.Node) bool {
		c, ok := d.styles[n]
		return ok && !d.faces.Covers(c)
	}
	if lacks(n) {
		return true
	}
	for k := range n.Descendants() {
		if lacks(k) {
			return true
		}
	}
	return false
}

func (d *dom) viewportStyles(sheets sheet.Sheets) style.Map {
	defer d.motion.Commit()
	d.contained = false
	d.containerSizes = nil
	d.pseudoStyles = nil
	d.compile(sheets)
	reclaimLayoutMemory()
	styles, rules := d.cascade.All()
	fonts := d.fonts(styles, rules, sheets)
	d.faces = fonts
	rebound := styles.FontMetricsChanged(fonts)
	if rebound {
		styles = d.cascade.Bound(fonts)
	}
	// Without web fonts the first cascade is the input to the
	// container probe. Release its selector index and temporary boxes before
	// computing the final styles under the worker memory limit.
	p := layout.Prepared{Page: &document.Page{DOM: d.view(), BaseURL: d.base}, Sheets: sheets, ViewportHeight: d.window.Height, Fonts: fonts}
	if d.unasked = !asksContainers(d.view(), sheets); d.unasked {
		// The size of a container changes no style when nothing asks for it.
		styles.BindFonts(fonts)
		return styles
	}
	if len(d.window.Fonts) == 0 {
		if layoutMemoryPressure() {
			d.cascade = nil
			runtime.GC()
		}
		for sizes := range p.ContainerProbes(d.window.Width, &styles) {
			d.contained = true
			d.containerSizes = sizes
			// The unbound cascade recorded which branches depend on
			// these measurements. Keep the rest of the page styled.
			if d.cascade != nil && !rebound {
				if changed, ok := d.cascade.RestyleContainers(styles, sizes); ok {
					fonts.AddSystem(styles)
					if !changed {
						break
					}
					continue
				}
			}
			if layoutMemoryPressure() {
				d.cascade = nil
				styles = nil
				runtime.GC()
			}
			resolve := style.CompileMeasuredViewport(d.view(), sheets, d.window.Width, d.window.Height, sizes, d.motion)
			reclaimLayoutMemory()
			styles, _ = resolve()
			fonts.AddSystem(styles)
		}
		styles.BindFonts(fonts)
		return styles
	}
	for _, c := range styles {
		if c.SizeContainer || c.SelfScrollTimeline || c.AnchorContainer || c.StateContainer {
			styles, _ = p.ComputeStyles(d.window.Width)
			d.containerSizes = p.ContainerMetrics(d.window.Width, styles)
			fonts.AddSystem(styles)
			d.contained = true
			break
		}
	}
	styles.BindFonts(fonts)
	return styles
}

// asksContainers is whether a sheet or a style attribute may ask about a
// container: a query, a length that is a share of one, or a timeline. It can
// say so of a page that does not.
func asksContainers(root *html.Node, sheets sheet.Sheets) bool {
	for _, sheet := range sheets {
		if sheet != nil && sheet.Document != nil && asksContainer(sheet.Body) {
			return true
		}
	}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		// SVG geometry and animation values can use container units
		// even when no stylesheet refers to the container.
		if n.Namespace == "svg" && (n.Data == "rect" || n.Data == "animate") {
			for _, attr := range n.Attr {
				switch attr.Key {
				case "width", "height", "from", "to":
					if asksContainer(attr.Val) {
						return true
					}
				}
			}
		}
		if text, ok := state.Attr(n, "style"); ok && asksContainer(text) {
			return true
		}
		if n.DataAtom == atom.Style {
			for k := n.FirstChild; k != nil; k = k.NextSibling {
				if asksContainer(k.Data) {
					return true
				}
			}
		}
	}
	return false
}

func asksContainer[T string | []byte](text T) bool {
	for i := 0; i+1 < len(text); i++ {
		switch text[i] {
		case '@':
			if len(text)-i > 9 && strings.EqualFold(string(text[i+1:i+10]), "container") {
				return true
			}
		case 'c', 'C':
			if text[i+1] == 'q' || text[i+1] == 'Q' {
				return true
			}
		case 't', 'T':
			if len(text)-i >= 8 && strings.EqualFold(string(text[i:i+8]), "timeline") {
				return true
			}
		}
	}
	return false
}

// The GC CPU limiter can defer a collection even when the heap is already
// above the worker's soft target. Collect between allocation-heavy passes.
func reclaimLayoutMemory() {
	if layoutMemoryPressure() {
		runtime.GC()
	}
}

func layoutMemoryPressure() bool {
	samples := [...]metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/gomemlimit:bytes"}}
	metrics.Read(samples[:])
	return samples[0].Value.Uint64() > samples[1].Value.Uint64()
}

// fonts returns the faces of the page's rules whose fonts came with it, and
// those of the system for the other families that the styles name.
func (d *dom) fonts(styles style.Map, rules []style.FontRule, sheets sheet.Sheets) style.Fonts {
	found := style.Fonts{}
	defer func() { found.AddSystem(styles) }()
	if d.window.TrustedFontsOnly || len(d.window.Fonts) == 0 && d.fontDataSize == 0 {
		return found
	}
	for _, rule := range fontface.Current(rules, d.upgrade) {
		for _, u := range rule.Sources(d.base, sheets) {
			if font := d.font(u); font != nil {
				found[rule.Key] = append(found[rule.Key], rule.With(font))
				break
			}
		}
	}
	return found
}

// font decodes a font once, however often the page is measured.
func (d *dom) font(u *url.URL) *typography.WebFont {
	if d.window.TrustedFontsOnly {
		return nil
	}
	address := u.String()
	if font, ok := d.decoded[address]; ok {
		return font
	}
	if d.decoded == nil {
		d.decoded, d.fontBytes = map[string]*typography.WebFont{}, webfont.MaxPageBytes
	}
	var font *typography.WebFont
	doc := d.window.Fonts[address]
	if u.Scheme == "data" {
		doc = webfont.Inline(u)
	}
	if doc != nil && len(d.decoded) < webfont.MaxPageFaces {
		font = webfont.Parse(doc, &d.fontBytes)
	}
	d.decoded[address] = font
	return font
}
