package style

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// displays are the computed values of display. A style holds the place of its
// own in the list, and the first is the initial value.
var displays = []string{
	"inline", "block", "none", "contents", "flow-root", "inline-block", "flex", "inline-flex", "grid", "inline-grid",
	"grid-lanes", "inline-grid-lanes", "inline grid-lanes", "table", "inline-table",
	"table-row-group", "table-header-group", "table-footer-group", "table-row", "table-cell", "table-column-group", "table-column", "table-caption",
	"list-item", "flow-root list-item", "inline list-item", "inline flow-root list-item",
	"ruby", "block ruby", "ruby-base", "ruby-text", "ruby-base-container", "ruby-text-container", "math", "block math", "-webkit-box", "-webkit-inline-box",
	"run-in", "run-in flow-root", "run-in flex", "run-in grid", "run-in table", "run-in ruby", "run-in list-item", "run-in flow-root list-item",
}

var displayIndex = func() map[string]uint8 {
	index := map[string]uint8{}
	for i, name := range displays {
		index[name] = uint8(i)
	}
	return index
}()

var tableParts = map[string]string{"table-row": "row", "table-row-group": "group", "table-header-group": "header", "table-footer-group": "footer",
	"table-column": "column", "table-column-group": "column"}

// elementDisplays are the parts of a table and of ruby that HTML has elements for.
var elementDisplays = map[atom.Atom]string{
	atom.Table: "table", atom.Caption: "table-caption", atom.Thead: "table-header-group", atom.Tbody: "table-row-group", atom.Tfoot: "table-footer-group",
	atom.Tr: "table-row", atom.Td: "table-cell", atom.Th: "table-cell", atom.Col: "table-column", atom.Colgroup: "table-column-group",
	atom.Ruby: "ruby", atom.Rt: "ruby-text", atom.Rtc: "ruby-text-container", atom.Rb: "ruby-base",
}

// RubyText reports whether an element is the annotation of the text before it
// in a ruby, or a group of them, and Ruby whether it is a ruby.
func (c *Computed) RubyText() bool { return strings.HasPrefix(displays[c.display], "ruby-text") }
func (c *Computed) Ruby() bool     { return strings.HasSuffix(displays[c.display], "ruby") }

// DisplayText is the computed value of display.
func (c *Computed) DisplayText() string {
	if c.Display == None {
		return "none" // also where the browser hides the element
	}
	if c.LegacyBox && c.Upright && c.LineClamp > 0 { // a box for clamping lines is only an ordinary one
		if c.Display == InlineBlock || c.Display == InlineFlex {
			return "inline-block"
		}
		return "flow-root"
	}
	return displays[c.display]
}

// setDisplay follows a value of display, and leaves the style as it was if
// there is no such value.
func (c *Computed) setDisplay(value string) {
	if strings.Contains(value, " ") || displayIndex[value] == 0 {
		text, ok, _ := standardValue("display", value)
		if !ok {
			return
		}
		value = text
	}
	index, ok := displayIndex[value]
	if !ok {
		return
	}
	c.display, c.DisplaySet = index, true
	inside, runIn := strings.CutPrefix(value, "run-in")
	if c.RunIn = runIn; runIn {
		// Until the tree is built it is a block, as it is with none to run into.
		if inside = strings.TrimSpace(inside); inside == "" {
			inside = "block"
		}
		value = inside
	}
	c.Table, c.TableCell, c.TableCaption = value == "table" || value == "inline-table", value == "table-cell", value == "table-caption"
	c.Contents = value == "contents"
	c.LegacyBox = value == "-webkit-box"
	c.Lanes.On = strings.HasSuffix(value, "grid-lanes")
	c.ListItem = strings.Contains(value, "list-item")
	c.FlowRoot = strings.Contains(value, "flow-root") || c.LegacyBox
	c.TablePart = tableParts[value]
	switch value {
	case "none":
		c.Display = None
	case "flex":
		c.Display = Flex
	case "inline-flex":
		c.Display = InlineFlex
	case "grid", "grid-lanes":
		c.Display = Grid
	case "inline-grid", "inline-grid-lanes", "inline grid-lanes":
		c.Display = InlineGrid
	case "inline-block", "inline-table", "inline flow-root list-item", "-webkit-inline-box":
		c.Display = InlineBlock
	case "inline", "contents", "inline list-item", "ruby", "ruby-base", "ruby-text", "ruby-base-container", "ruby-text-container", "math":
		c.Display = Inline
	default:
		c.Display = Block
	}
}

// copyDisplay takes the display of the browser's own style.
func (c *Computed) copyDisplay(from *Computed) {
	c.display, c.DisplaySet, c.Display, c.RunIn = from.display, from.DisplaySet, from.Display, from.RunIn
	c.Table, c.TableCell, c.TableCaption, c.TablePart = from.Table, from.TableCell, from.TableCaption, from.TablePart
	c.Contents, c.LegacyBox, c.ListItem, c.FlowRoot, c.Lanes.On = from.Contents, from.LegacyBox, from.ListItem, from.FlowRoot, from.Lanes.On
}

// defaultDisplay names the display that the browser gives an element, which
// for the parts of a table is known only from the element until the page
// gives them another.
func (c *Computed) defaultDisplay(n *html.Node) {
	value := ""
	if n.Namespace == "" {
		value = elementDisplays[n.DataAtom]
	}
	switch {
	case value != "":
	case c.Contents:
		value = "contents"
	case c.ListItem:
		value = "list-item"
	default:
		value = [...]string{"inline", "block", "flex", "inline-block", "inline-flex", "grid", "inline-grid", "none"}[c.Display]
	}
	c.display = displayIndex[value]
}

// Elements drawn as a whole have no contents to show without their box.
var boxOnly = []atom.Atom{atom.Br, atom.Wbr, atom.Meter, atom.Progress, atom.Canvas, atom.Embed, atom.Object, atom.Audio, atom.Iframe, atom.Img, atom.Video,
	atom.Input, atom.Textarea, atom.Select}

// settleDisplay works out what the display that the cascade chose comes to:
// it depends on the element, on how it is placed and on the box around it.
func (c *Computed) settleDisplay(n *html.Node, parent *Computed) {
	// Hidden inputs have an important UA rule even when authors set display.
	if n.Namespace == "" && n.DataAtom == atom.Input {
		if kind, _ := state.Attr(n, "type"); strings.EqualFold(kind, "hidden") {
			c.setDisplay("none")
		} else if strings.EqualFold(kind, "checkbox") && c.NoAppearance && !c.DisplaySet {
			if _, ok := state.Attr(n, "switch"); ok {
				c.setDisplay("inline")
			}
		}
	}
	if n.DataAtom == atom.Audio && n.Namespace == "" {
		if _, controls := state.Attr(n, "controls"); !controls {
			c.setDisplay("none")
		}
	}
	if c.Removed {
		c.setDisplay("none")
	}
	root := n.Parent != nil && n.Parent.Type == html.DocumentNode || n.Parent == nil && n.DataAtom == atom.Html && n.Namespace == ""
	if c.Contents {
		switch {
		case root:
			c.setDisplay("block")
		case slices.Contains(boxOnly, n.DataAtom) && n.Namespace == "":
			c.setDisplay("none")
		case n.Namespace == "svg":
			// Only what groups others, or part of a text, can do without itself.
			group := n.Data == "g" || n.Data == "use" || n.Data == "tspan" || n.Data == "svg"
			if !group || n.Data == "svg" && (n.Parent == nil || n.Parent.Namespace != "svg" || n.Parent.Data == "foreignObject") {
				c.setDisplay("none")
			}
		}
	}
	if c.Display == None {
		return
	}
	value := displays[c.display]
	if n.Namespace != "math" {
		// Only MathML has a layout of its own for this.
		switch value {
		case "math":
			value = "inline"
		case "block math":
			value = "block"
		}
	}
	switch {
	case c.Contents:
	case root, c.Detached(), c.Float == "left", c.Float == "right", parent.HoldsItems():
		value = blockified(value)
	case parent.rubyInside:
		value = inlinified(value)
	}
	if value != displays[c.display] {
		if root || value == inlinified(value) && !strings.HasPrefix(displays[c.display], "table-") {
			c.setDisplay(value)
		}
		// The box tree makes the box of any other item a block, and gives the
		// parts of a table that are in a ruby a table on the line.
		c.display, c.RunIn = displayIndex[value], strings.HasPrefix(value, "run-in")
	}
	through := c.Contents || value == "inline" || value == "inline list-item"
	c.itemsInside = c.Contents && parent.HoldsItems()
	c.rubyInside = strings.HasSuffix(value, "ruby") || strings.HasPrefix(value, "ruby-") || through && parent.rubyInside
	if n.Namespace != "" {
		return
	}
	switch n.DataAtom {
	case atom.Button:
		if !c.Contents && c.Display != None && !c.Display.ItemsInside() {
			c.Table, c.TableCell, c.TableCaption, c.ListItem, c.RunIn, c.TablePart = false, false, false, false, false, ""
			c.FlowRoot = true
			c.Display = Block
			// One that would be part of a table stays in the line instead.
			if strings.HasPrefix(value, "inline") || strings.HasPrefix(value, "table-") {
				c.Display = InlineBlock
			}
		}
	case atom.Textarea, atom.Input, atom.Select:
		// An image input can show its fallback text in the surrounding line.
		if n.DataAtom == atom.Input && c.Display == Inline {
			if kind, _ := state.Attr(n, "type"); strings.EqualFold(kind, "image") {
				break
			}
		}
		if c.Display == Inline && !c.Contents || c.TablePart != "" || c.TableCell || c.TableCaption {
			c.Display, c.TablePart, c.TableCell, c.TableCaption = InlineBlock, "", false, false
		}
	case atom.Fieldset:
		c.Table = false
		if c.TablePart != "" || c.TableCell || c.TableCaption {
			c.Display, c.TablePart, c.TableCell, c.TableCaption = Block, "", false, false
		} else if c.Display == Inline && !c.Contents {
			c.Display = InlineBlock
		}
	}
}

// HoldsItems reports whether what is directly inside an element is a flex or
// grid item. That is so of an element with no box if it is in a container.
func (c *Computed) HoldsItems() bool { return c.itemsInside || c.Display.ItemsInside() }

func blockified(value string) string {
	if inside, ok := strings.CutPrefix(value, "run-in"); ok && inside != "" {
		value = strings.TrimSpace(inside)
		if value == "ruby" {
			return "block ruby"
		}
		return value
	}
	switch value {
	case "inline-flex", "inline-grid", "inline-table", "inline-grid-lanes":
		return strings.TrimPrefix(value, "inline-")
	case "inline grid-lanes", "inline list-item", "inline flow-root list-item":
		return strings.TrimPrefix(value, "inline ")
	case "ruby", "math":
		return "block " + value
	case "-webkit-inline-box":
		return "-webkit-box"
	case "none", "contents", "flow-root", "flex", "grid", "grid-lanes", "table", "list-item", "flow-root list-item", "block ruby", "block math", "-webkit-box":
		return value
	}
	return "block"
}

func inlinified(value string) string {
	switch value {
	case "block", "flow-root", "table-cell", "table-caption", "table-row", "table-row-group", "table-header-group", "table-footer-group", "table-column", "table-column-group":
		return "inline-block"
	case "flex", "grid", "table", "grid-lanes":
		return "inline-" + value
	case "list-item", "flow-root list-item":
		return "inline flow-root list-item"
	case "block ruby", "block math":
		return strings.TrimPrefix(value, "block ")
	}
	return value
}

// Scrolls reports whether what is outside a box can be scrolled to.
func (c Computed) Scrolls() bool { return c.ScrollX || c.ScrollY }

// ScrollsX reports whether the contents can scroll across, and ScrollsY down.
// What only clips them doesn't let a box be smaller than they need.
func (c *Computed) ScrollsX() bool { return c.ClipX && !c.hardX }
func (c *Computed) ScrollsY() bool { return c.ClipY && !c.hardY }

// Moves reports which ways scripts can scroll a box, which they can when what
// is outside it is hidden too.
func (c Computed) Moves() (x, y bool) { return c.ClipX && !c.hardX, c.ClipY && !c.hardY }

// overflowAxis maps logical overflow properties to the physical axes used by
// both the cascade and computed style reads.
func (c *Computed) overflowAxis(name string) string {
	if name != "overflow-inline" && name != "overflow-block" {
		return name
	}
	if (name == "overflow-inline") != c.Sideways {
		return "overflow-x"
	}
	return "overflow-y"
}

// pairOverflow makes an axis that is visible scroll if the other one hides or
// scrolls what is outside the box.
func (c *Computed) pairOverflow() {
	x, y := c.ClipX && !c.hardX, c.ClipY && !c.hardY
	if y && !c.ClipX {
		c.ClipX, c.ScrollX = true, true
	}
	if x && !c.ClipY {
		c.ClipY, c.ScrollY = true, true
	}
}

// ScrollsBack reports whether what overflows a box goes to the left of where it
// starts, and above it, as its writing mode, direction and any reversed flex
// lines say.
func (c *Computed) ScrollsBack() (left, up bool) {
	left = c.RTL
	if c.Sideways && !c.Physical {
		left, up = c.VerticalRL, c.RTL != c.BottomUp
	}
	if c.Display == Flex || c.Display == InlineFlex {
		down, across := c.Reverse, c.WrapReverse
		if c.Column == (c.Sideways && !c.Physical) {
			down, across = across, down
		}
		left, up = left != across, up != down
	}
	return left, up
}
