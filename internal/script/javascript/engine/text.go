package engine

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// seen gathers the text of an element as a reader sees it: runs of text, and
// between them how many line breaks the boxes around them ask for.
type seen struct {
	d     *dom
	parts []string
	// breaks is how many line breaks are wanted before the next text, and
	// fresh whether a space there would be at the start of a line.
	breaks   int
	fresh    bool
	lettered bool
	soft     bool // the text so far ends in a space that the end of a line removes
}

// whole are the elements that are one thing on a line, whatever is in them.
var whole = []atom.Atom{atom.Img, atom.Input, atom.Canvas, atom.Video, atom.Audio, atom.Iframe, atom.Object, atom.Embed, atom.Textarea}

// drawn are the SVG elements whose text is drawn where they are.
var drawn = []string{"svg", "g", "a", "text", "tspan", "textPath", "switch", "foreignObject"}

// innerText returns the text of a rendered element as it is laid out, leaving
// out what is hidden and breaking lines where boxes do.
func (d *dom) innerText(n *html.Node) string {
	s := &seen{d: d, fresh: true}
	// A query rooted in the middle of an inline word still sees the
	// preceding text when deciding whether to capitalize its first letter.
	if c, ok := s.style(n); ok && c.Display == style.Inline && n.PrevSibling != nil && n.PrevSibling.Type == html.TextNode {
		s.lettered = style.EndsWordRun(n.PrevSibling.Data)
	}
	s.inside(n)
	s.trim()
	return strings.Join(s.parts, "")
}

func (s *seen) text(t string) {
	if t == "" {
		return
	}
	if len(s.parts) > 0 {
		s.parts = append(s.parts, strings.Repeat("\n", s.breaks))
	}
	s.parts, s.breaks = append(s.parts, t), 0
}

// trim takes away a space at the end of a line.
func (s *seen) trim() {
	if last := len(s.parts) - 1; last >= 0 && s.soft {
		s.parts[last] = strings.TrimSuffix(s.parts[last], " ")
	}
	s.soft = false
}

// edge ends a line of text and asks for breaks around a box.
func (s *seen) edge(breaks int) {
	s.trim()
	s.lettered = false
	s.breaks, s.fresh = max(s.breaks, breaks), true
}

// style returns the style of a node of the page, if it has a box.
func (s *seen) style(n *html.Node) (style.Computed, bool) {
	shown := s.d.shown(n)
	if shown == nil {
		return style.Computed{}, false
	}
	c, ok := s.d.styles[shown]
	return c, ok && c.Display != style.None
}

// inside reads the children of an element that are drawn.
func (s *seen) inside(n *html.Node) {
	c, ok := s.style(n)
	html := n.Namespace == ""
	switch {
	case ok && s.d.skips(s.d.shown(n), c), html && (slices.Contains(whole, n.DataAtom) || n.DataAtom == atom.Noscript):
		// What content-visibility hides isn't there to be read, nor what a
		// picture or a control has in place of itself.
		return
	case n.Namespace == "svg" && !slices.Contains(drawn, n.Data):
		return
	}
	for k := range n.ChildNodes() {
		switch {
		case html && (n.DataAtom == atom.Select || n.DataAtom == atom.Optgroup) && k.DataAtom != atom.Option && k.DataAtom != atom.Optgroup:
		case html && n.DataAtom == atom.Details && !has(n, "open") && (k.DataAtom != atom.Summary || k.PrevSibling != nil && firstSummary(n) != k):
		default:
			s.walk(k)
		}
	}
}

func has(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func firstSummary(n *html.Node) *html.Node {
	for k := range n.ChildNodes() {
		if k.DataAtom == atom.Summary {
			return k
		}
	}
	return nil
}

func (s *seen) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		shown := s.d.shown(n)
		if shown == nil {
			return
		}
		c, ok := s.d.styles[shown.Parent]
		if !ok || c.Display == style.None || c.Invisible && c.Declared("visibility") != "visible" {
			return
		}
		t := n.Data
		t, s.lettered = c.TransformRun(t, s.lettered)
		if c.Space == style.Normal || c.Space == style.PreLine {
			keep := c.Space == style.PreLine
			var b strings.Builder
			for _, r := range t {
				switch {
				case (r == '\n' || r == '\r') && keep:
					b.WriteRune('\n')
					s.fresh = true
				case strings.ContainsRune(" \t\n\r\f", r):
					if !s.fresh {
						b.WriteByte(' ')
					}
					s.fresh = true
				default:
					b.WriteRune(r)
					s.fresh = false
				}
			}
			if t = b.String(); t != "" {
				s.text(t)
				s.soft = strings.HasSuffix(t, " ")
			}
			return
		}
		if t = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(t); t != "" {
			s.text(t)
			s.fresh, s.soft = false, false
		}
	case html.ElementNode:
		c, ok := s.style(n)
		if !ok {
			return
		}
		plain := n.Namespace == ""
		if plain && n.DataAtom == atom.Br {
			s.edge(0)
			s.text("\n")
			return
		}
		parent, _ := s.d.styles[s.d.shown(n).Parent]
		out := c.Float != "" && c.Float != "none" || c.Position == "absolute" || c.Position == "fixed"
		inline := c.Display == style.Inline || c.Display == style.InlineBlock || c.Display == style.InlineFlex || c.Display == style.InlineGrid
		boxed := inline && c.Display != style.Inline && !out && !parent.Display.ItemsInside()
		if plain && slices.Contains(whole, n.DataAtom) && inline && !out {
			s.fresh, s.soft = false, false
			return
		}
		// The parts of a table have no lines of their own.
		own := plain && !c.DisplaySet // it is the part of a table that HTML says
		cell := c.TableCell || own && (n.DataAtom == atom.Td || n.DataAtom == atom.Th)
		row := c.TablePart == "row" || own && n.DataAtom == atom.Tr
		breaks := 0
		switch {
		case c.Contents || cell || row || c.TablePart != "" || own && slices.Contains([]atom.Atom{atom.Tbody, atom.Thead, atom.Tfoot, atom.Col, atom.Colgroup}, n.DataAtom):
		case plain && n.DataAtom == atom.P:
			breaks = 2
		case !inline || out || parent.Display.ItemsInside() || plain && (n.DataAtom == atom.Option || n.DataAtom == atom.Optgroup || own && n.DataAtom == atom.Caption):
			breaks = 1
		}
		if breaks > 0 {
			s.edge(breaks)
		}
		if boxed {
			s.fresh = true
		}
		s.inside(n)
		later := func() bool {
			for k := n.NextSibling; k != nil; k = k.NextSibling {
				if _, ok := s.style(k); ok && k.Type == html.ElementNode {
					return true
				}
			}
			return false
		}
		switch {
		case boxed:
			s.trim()
			s.fresh = false
		case breaks > 0:
			s.edge(breaks)
		case cell && later():
			s.trim()
			s.parts = append(s.parts, strings.Repeat("\n", s.breaks), "\t")
			s.breaks, s.fresh = 0, true
		case row && later():
			s.edge(0)
			s.text("\n")
		}
	}
}
