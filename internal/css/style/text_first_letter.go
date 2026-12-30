package style

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	textstyle "github.com/elsebrowser/else/internal/css/style/text"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// firstLetter styles the start of a block's first line. The letter inherits
// from the element holding its text, and layout splits that text around it.
func (a *resolver) firstLetter(block *html.Node, group []cascade.Rule, root float64, styles Map) {
	text, _ := firstText(block, styles, &a.budget)
	if text == nil || styles[text].FirstLetter != nil {
		return
	}
	letter := textstyle.LeadingLetter(text.Data, styles[text.Parent].Language)
	// A generated opening quote can occupy the entire ::before text node.
	if letter == "" && text.Parent.Data == "::before" {
		if r, n := utf8.DecodeRuneInString(text.Data); n == len(text.Data) && unicode.Is(unicode.Pi, r) {
			letter = text.Data
		}
	}
	if letter == "" {
		return
	}
	parent := styles[text.Parent]
	if block.Data == "::details-content" && text.Parent == block.Parent {
		parent = styles[block]
	}
	if parent.FirstLine != nil {
		parent.Inherited = parent.FirstLine.Inherited
	}
	node := &html.Node{Type: html.ElementNode, Data: "::first-letter", Parent: text.Parent}
	node.AppendChild(&html.Node{Type: html.TextNode, Data: letter})
	c := defaults(node, parent.Inherited)
	c.viewport, c.viewportHeight = a.width, a.height
	origin, part := a.element, a.part
	a.element, a.part = block, "::first-letter"
	a.applyRules(&c, &parent, root, group, false)
	a.element, a.part = origin, part
	// Only the text and box properties apply.
	c.setDisplay("inline")
	if c.Position = ""; c.Float == "left" || c.Float == "right" {
		c.setDisplay("block")
	}
	styles[node] = c
	of := styles[block]
	of.letter = node
	styles[block] = of
	styles[text] = Computed{FirstLetter: node}
}

// Pseudo gives the style of one of an element's pseudo-elements, if it has it.
func (m Map) Pseudo(n *html.Node, name string) (Computed, bool) {
	name = strings.TrimLeft(syntax.ASCIILower(name), ":")
	if line := m[n].FirstLine; name == "first-line" && line != nil {
		return *line, true
	}
	if box := m.Generated(n, name); box != nil {
		return m[box], true
	}
	if i := slices.Index([]string{"before", "after"}, name); i >= 0 && m[n].unboxed[i] != nil {
		return *m[n].unboxed[i], true
	}
	// An unstyled pseudo-element inherits from its originating element
	// even when it generates no box. Resolve this lazily for style reads.
	if origin, ok := m[n]; ok && (name == "before" || name == "after" || name == "backdrop") {
		c := defaults(&html.Node{Type: html.ElementNode, Data: "::" + name, Parent: n}, origin.Inherited)
		c.viewport, c.viewportHeight = origin.viewport, origin.viewportHeight
		if name != "backdrop" {
			c.settleDisplay(&html.Node{Type: html.ElementNode, Data: "::" + name, Parent: n}, &origin)
			c.Content = "none"
		}
		return c, true
	}
	return Computed{}, false
}

// Generated is the node that stands for a pseudo-element with a box.
func (m Map) Generated(n *html.Node, name string) *html.Node {
	switch c := m[n]; name {
	case "details-content":
		return c.DetailsContent
	case "backdrop":
		return c.Behind
	case "before":
		return c.Before
	case "after":
		return c.After
	case "before::marker":
		return m[c.Before].Marker
	case "after::marker":
		return m[c.After].Marker
	case "marker":
		return c.Marker
	case "first-letter":
		return c.letter
	}
	return nil
}

// firstText finds the text that begins the first line. The second result
// reports that the search is over, with no text if something else comes first.
func firstText(n *html.Node, styles Map, budget *int) (*html.Node, bool) {
	children := func(yield func(*html.Node) bool) {
		if before := styles[n].Before; before != nil && !yield(before) {
			return
		}
		if n.Data == "::details-content" {
			state.DetailsChildren(n)(yield)
		} else {
			n.ChildNodes()(yield)
		}
	}
	for child := range children {
		*budget--
		if *budget <= 0 {
			return nil, true
		}
		if child.Type == html.TextNode {
			text := strings.TrimLeft(child.Data, textstyle.Collapsible)
			space := child.Data[:len(child.Data)-len(text)]
			if styles[n].Space != Normal && strings.Contains(space, "\n") {
				return nil, true // the first line is empty
			}
			if text != "" {
				return child, true
			}
			continue
		}
		c := styles[child]
		if child.Type != html.ElementNode || c.Display == None || c.Detached() || c.Float == "left" || c.Float == "right" {
			continue
		}
		switch child.DataAtom {
		case atom.Br, atom.Img, atom.Svg, atom.Video, atom.Iframe, atom.Input, atom.Select, atom.Textarea, atom.Button, atom.Table:
			return nil, true
		}
		if c.Display != Inline && c.Display != Block && !c.Contents {
			return nil, true
		}
		if text, found := firstText(child, styles, budget); found {
			return text, true
		}
		if c.Display == Block && !c.Contents {
			return nil, true // text after a block is not on the first line
		}
	}
	return nil, false
}

// FirstLined returns the style of text on the first line of a block with a
// ::first-line, or nil if it keeps its own. Text in an inline box inherits the
// font of the line, or only its size if the box has another font of the block's
// size, and keeps its own colour.
func (c *Computed) FirstLined(block *Computed) *Computed {
	first, look := block.FirstLine, *c
	switch {
	case c == block:
		look.Inherited = first.Inherited
		return &look
	case c.OnFirstLine != nil:
		on := c.OnFirstLine
		look.Style, look.Families, look.Weight, look.Line = on.Style, on.Families, on.Weight, on.Line
		return &look
	case c.Style == block.Style:
		look.Style, look.Families, look.Weight = first.Style, first.Families, first.Weight
	case c.Size == block.Size && first.Size != block.Size:
		look.Size = first.Size
		if look.OpticalSize == c.Size {
			look.OpticalSize = first.Size
		}
	default:
		return nil
	}
	if look.Line == block.Line {
		look.Line = first.Line
	}
	return &look
}

// InheritsColour reports whether a first-line colour can flow through this inline.
func (c *Computed) InheritsColour() bool {
	return c.specifiedColour == "" || strings.EqualFold(c.specifiedColour, "currentcolor")
}

// starts reports whether nothing but space comes before an element in its parent.
func starts(n *html.Node) bool {
	for prev := n.PrevSibling; prev != nil; prev = prev.PrevSibling {
		if prev.Type == html.ElementNode || prev.Type == html.TextNode && strings.Trim(prev.Data, textstyle.Collapsible) != "" {
			return false
		}
	}
	return true
}
