package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	counters "github.com/elsebrowser/else/internal/css/style/counter"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// shaped returns the shape a list-style-type draws, if it is one.
func shaped(kind string) string {
	switch kind = syntax.ASCIILower(kind); kind {
	case "":
		return "disc"
	case "disc", "circle", "square":
		return kind
	}
	return ""
}

// triangle returns the corners of the arrow a list-style-type draws, if it
// draws one. A closed one points along the line and an open one to the next.
func triangle(kind string, c *Computed) string {
	const right, left, down, up = "0 0, 86% 50%, 0 100%", "100% 0, 14% 50%, 100% 100%", "0 7%, 50% 93%, 100% 7%", "0 93%, 50% 7%, 100% 93%"
	switch syntax.ASCIILower(kind) {
	case "disclosure-closed":
		switch {
		case c.Sideways && c.RTL != c.BottomUp:
			return up
		case c.Sideways:
			return down
		case c.RTL:
			return left
		}
		return right
	case "disclosure-open":
		switch {
		case c.Sideways && c.VerticalRL:
			return left
		case c.Sideways:
			return right
		}
		return down
	}
	return ""
}

// listType is the style that the type attribute of a list or an item names.
func listType(n *html.Node) string {
	if n.DataAtom == atom.Dir || n.DataAtom == atom.Menu {
		return ""
	}
	kind, _ := state.Attr(n, "type")
	if folded := syntax.ASCIILower(kind); n.DataAtom != atom.Ol && (folded == "none" || folded != "" && shaped(folded) != "") {
		return folded
	}
	if n.DataAtom == atom.Ul {
		return ""
	}
	return map[string]string{"1": "decimal", "a": "lower-alpha", "A": "upper-alpha", "i": "lower-roman", "I": "upper-roman"}[kind]
}

// styleName reports whether a value could name a counter style.
func styleName(kind string) bool {
	// This is asked for each element that has the counter, so symbols that
	// are too long to be used are not read to see whether they are right.
	if len(kind) > counters.MaxSymbolsBytes {
		return false
	}
	if args, _, ok := syntax.FunctionArgs(strings.TrimPrefix(syntax.ASCIILower(kind), "symbols")); ok && args != "" {
		text, valid, _ := standardValue("list-style-type", kind)
		return valid && text != ""
	}
	name, rest := syntax.IdentPrefix(kind)
	return name != "" && rest == "" && !syntax.WideKeyword(name) && syntax.ASCIILower(name) != "default"
}

// markerText returns the text that marks a list item with a number.
func (a *resolver) markerText(kind string, v int, node *html.Node, flow *Computed) string {
	if kind == "" {
		kind = "disc"
	}
	if text, ok := markerString(kind); ok {
		return text
	}
	var tree *html.Node
	if flow != nil {
		tree = flow.listTree
	} else if a != nil {
		tree = a.scopes[node]
	}
	text, prefix, suffix := a.written(v, kind, tree, flow)
	return prefix + text + suffix
}

// markerString reads a list-style-type that is a string.
func markerString(value string) (string, bool) {
	if value == "" || value[0] != '"' && value[0] != '\'' {
		return "", false
	}
	text, tail, ok := syntax.Quoted(value)
	return text, ok && strings.TrimSpace(tail) == ""
}

// marker makes what marks a list item. A plain shape needs no element.
func (a *resolver) marker(n *html.Node, c *Computed, root float64, group []cascade.Rule, styles Map) {
	inside := c.ListInside || c.Display == Inline
	shape := shaped(c.ListStyle)
	previous := a.part
	a.part = "::marker"
	defer func() { a.part = previous }()
	if len(group) == 0 && len(a.played()) == 0 && c.ListImage.Src == "" && c.ListImage.Gradient == "" {
		if shape != "" && !inside {
			c.Bullet = shape
			return
		}
		if syntax.ASCIILower(c.ListStyle) == "none" {
			return
		}
	}
	node := &html.Node{Type: html.ElementNode, Data: "::marker", Parent: n}
	sc := defaults(node, c.Inherited)
	sc.viewport, sc.viewportHeight = a.width, a.height
	content := a.applyRules(&sc, c, root, group, false)
	if !inside {
		sc.setDisplay("inline-block")
	}
	a.count(node, &sc)
	var items []contentItem
	listed := false
	if folded := syntax.ASCIILower(content); folded == "none" {
		return
	} else if folded != "" && folded != "normal" {
		var ok bool
		if items, ok = a.generated(n, &sc, content, a.budget); !ok {
			return
		}
	} else if c.ListImage.Gradient != "" {
		// It has no size of its own, so it is as large as a letter.
		swatch := &html.Node{Type: html.ElementNode, Data: "span", DataAtom: atom.Span}
		node.AppendChild(swatch)
		look := defaults(swatch, sc.Inherited)
		look.setDisplay("inline-block")
		look.applyBackground("background-image", c.ListImage.Gradient, nil, root)
		em := Length{Set: true, Value: sc.Size}
		look.Width, look.Height, look.Margin[1] = em, em, Length{Set: true, Value: 7}
		styles[swatch] = look
	} else if c.ListImage.Src != "" {
		items = []contentItem{{picture: c.ListImage.Src, density: c.ListImage.Resolution}}
		listed = true
		sc.Picture.Sheet = c.ListImage.Sheet
	} else if syntax.ASCIILower(c.ListStyle) == "none" {
		return
	} else if shape != "" && !inside {
		c.Bullet = shape
	} else if points := triangle(c.ListStyle, c); points != "" {
		// Chrome draws the arrow at this size, whatever the font has for one.
		arrow := &html.Node{Type: html.ElementNode, Data: "span", DataAtom: atom.Span}
		node.AppendChild(arrow)
		look := defaults(arrow, sc.Inherited)
		look.Colour = sc.Fill()
		for _, d := range [][2]string{{"display", "inline-block"}, {"width", "0.66em"}, {"height", "0.66em"}, {"margin-inline-end", "0.4em"}, {"background-color", "currentcolor"}, {"clip-path", "polygon(" + points + ")"}} {
			apply(&look, d[0], d[1], root)
		}
		styles[arrow] = look
	} else {
		value := 0
		if list := a.counter(listItem); list != nil {
			value = list.value
		}
		items = []contentItem{{text: a.markerText(c.ListStyle, value, n, c)}}
		sc.ListMark = shape != ""
		if sc.ListMark {
			// A shape and its separator have a fixed advance.
			sc.LetterSpacing, sc.WordSpacing = 0, 0
			sc.relativeLetterSpacing, sc.relativeWordSpacing = nil, nil
		}
	}
	a.fill(node, &sc, items, styles)
	if listed && node.FirstChild != nil {
		// A picture that does not load leaves the usual marker.
		picture := styles[node.FirstChild]
		picture.ListMark = true
		if picture.Margin[1] = (Length{Set: true, Value: 7}); shape != "" && !inside {
			c.Bullet = shape
		} else if list := a.counter(listItem); list != nil && syntax.ASCIILower(c.ListStyle) != "none" {
			picture.Content = a.markerText(c.ListStyle, list.value, n, c)
		}
		styles[node.FirstChild] = picture
	}
	if node.FirstChild == nil && c.Bullet == "" && !sc.Animated() {
		return
	}
	styles[node] = sc
	c.Marker, c.MarkerInside = node, inside
}

// fill puts generated content in a pseudo-element.
func (a *resolver) fill(node *html.Node, c *Computed, items []contentItem, styles Map) {
	for _, item := range items {
		a.budget -= len(item.text)
		if item.picture == "" {
			node.AppendChild(&html.Node{Type: html.TextNode, Data: item.text})
			continue
		}
		picture := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img}
		node.AppendChild(picture)
		style := defaults(picture, c.Inherited)
		style.Picture = ImageSource{Sheet: c.Picture.Sheet, Src: item.picture, Resolution: item.density, Unturned: c.Unturned}
		styles[picture] = style
	}
}
