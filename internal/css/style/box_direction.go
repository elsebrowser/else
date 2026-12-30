package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// PrincipalFlow applies the body’s writing mode and direction to the
// root's used values. Computed styles and inheritance stay unchanged.
func (c *Computed) PrincipalFlow(n *html.Node, styles Map) {
	if n == nil || n.DataAtom != atom.Html || n.Parent == nil || n.Parent.Type != html.DocumentNode || c.Confined() {
		return
	}
	for child := range n.ChildNodes() {
		if child.DataAtom != atom.Body {
			continue
		}
		if body, ok := styles[child]; ok && body.Display != None && !body.Confined() {
			c.Sideways, c.VerticalRL, c.BottomUp, c.SidewaysMode, c.RTL = body.Sideways, body.VerticalRL, body.BottomUp, body.SidewaysMode, body.RTL
		}
		return
	}
}

// attributeDirection sets the direction and the embedding that an element's dir
// attribute gives it, which any rule overrides.
func (c *Computed) attributeDirection(n *html.Node, budget *int) {
	if n.Namespace != "" {
		return
	}
	switch dir := state.OwnDirection(n, budget); dir {
	case "":
	default:
		c.RTL, c.Bidi = dir == "rtl", "isolate"
	}
	switch n.DataAtom {
	case atom.Bdi, atom.Address, atom.Article, atom.Aside, atom.Blockquote, atom.Center, atom.Div, atom.Figure, atom.Figcaption, atom.Footer, atom.Form, atom.Header, atom.Hr, atom.Legend, atom.Listing, atom.Main, atom.P, atom.Plaintext, atom.Summary, atom.Xmp,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Hgroup, atom.Nav, atom.Section, atom.Search,
		atom.Table, atom.Caption, atom.Colgroup, atom.Col, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th,
		atom.Dir, atom.Dd, atom.Dl, atom.Dt, atom.Menu, atom.Ol, atom.Ul, atom.Li, atom.Output:
		c.Bidi = "isolate"
	case atom.Bdo:
		c.Bidi = "isolate-override"
	case atom.Input:
		kind, _ := state.Attr(n, "type")
		dir, _ := state.Attr(n, "dir")
		switch syntax.ASCIILower(kind) {
		case "tel", "url", "search", "email":
			if syntax.ASCIILower(dir) == "auto" {
				c.Bidi = "plaintext"
			} else if syntax.ASCIILower(dir) != "ltr" && syntax.ASCIILower(dir) != "rtl" {
				c.Bidi = ""
			}
		}
	case atom.Pre:
		c.Bidi = "isolate"
		fallthrough
	case atom.Textarea:
		if dir, _ := state.Attr(n, "dir"); syntax.ASCIILower(dir) == "auto" {
			c.Bidi = "plaintext"
		}
	}
}

// chooseDirection finds the direction that an element's rules give it, as the
// logical properties among them depend on it. The browser's own style is turned
// to match.
func (c *Computed) chooseDirection(ordered []cascade.Declaration, parent *Computed) {
	browser := c.RTL
	for _, d := range ordered {
		if d.Name != "direction" {
			continue
		}
		switch syntax.ASCIILower(strings.TrimSpace(c.vars.Expand(d.Value))) {
		case "ltr", "initial":
			c.RTL = false
		case "rtl":
			c.RTL = true
		case "inherit", "unset":
			c.RTL = parent != nil && parent.RTL
		case "revert":
			c.RTL = browser
		}
	}
	if c.RTL {
		c.Padding[1], c.Padding[3] = c.Padding[3], c.Padding[1]
		c.Margin[1], c.Margin[3] = c.Margin[3], c.Margin[1]
	}
}

var (
	otherSide   = strings.NewReplacer("inline-start", "inline-end", "inline-end", "inline-start")
	otherCorner = strings.NewReplacer("start-start", "start-end", "start-end", "start-start", "end-start", "end-end", "end-end", "end-start")
)

// turned returns a declaration of right-to-left text as one of left-to-right
// text with the same effect, as the other code takes the start of a line to be
// on its left.
func turned(name, value string) (string, string) {
	switch name {
	case "float", "clear":
		return name, otherSide.Replace(syntax.ASCIILower(value))
	case "margin-inline", "padding-inline", "inset-inline", "border-inline-width", "border-inline-style", "border-inline-color":
		if fields := syntax.SplitValues(value, false); len(fields) == 2 {
			value = fields[1] + " " + fields[0]
		}
		return name, value
	}
	if strings.HasPrefix(name, "border-") && strings.HasSuffix(name, "-radius") {
		return otherCorner.Replace(name), value
	}
	return otherSide.Replace(name), value
}

// verticalProperty maps logical dimensions and spacing to the physical
// axes after direction has been applied to the inline axis.
func (c *Computed) verticalProperty(name, v string) (string, string) {
	if strings.HasSuffix(name, "-radius") && (strings.HasPrefix(name, "border-start-") || strings.HasPrefix(name, "border-end-")) {
		block, inline, _ := strings.Cut(strings.TrimSuffix(name[7:], "-radius"), "-")
		y, x := "bottom", "right"
		if (inline == "start") != c.BottomUp {
			y = "top"
		}
		if (block == "start") != c.VerticalRL {
			x = "left"
		}
		return "border-" + y + "-" + x + "-radius", v
	}
	switch name {
	case "inline-size", "min-inline-size", "max-inline-size":
		return strings.TrimSuffix(name, "inline-size") + "height", v
	case "block-size", "min-block-size", "max-block-size":
		return strings.TrimSuffix(name, "block-size") + "width", v
	}
	part, axis, ok := strings.Cut(name, "-")
	suffix := ""
	if part == "border" {
		for _, s := range []string{"-color", "-style", "-width"} {
			if strings.HasSuffix(axis, s) {
				axis, suffix = strings.TrimSuffix(axis, s), s
				break
			}
		}
	} else if !ok || part != "margin" && part != "padding" && part != "inset" {
		return name, v
	}
	side, flip := "", false
	switch axis {
	case "inline", "inline-start", "inline-end":
		side, flip = "block", c.BottomUp
	case "block", "block-start", "block-end":
		side, flip = "inline", c.VerticalRL
	default:
		return name, v
	}
	if _, edge, ok := strings.Cut(axis, "-"); ok {
		if (edge == "start") != flip {
			side += "-start"
		} else {
			side += "-end"
		}
	} else if flip && (part != "border" || suffix != "") {
		if fields := syntax.SplitValues(v, false); len(fields) == 2 {
			v = fields[1] + " " + fields[0]
		}
	}
	return part + "-" + side + suffix, v
}
