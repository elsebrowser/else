package style

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Containment is the ways in which what is inside a box can't affect what is
// outside it. https://drafts.csswg.org/css-contain-2/
type Containment uint8

const (
	ContainWidth Containment = 1 << iota
	ContainHeight
	ContainLayout
	ContainPaint
	ContainStyle
	ContainSize = ContainWidth | ContainHeight
)

// Contained is an element's containment. Contain is what the contain property
// says, and Within what is in force: other properties add to that, and some
// boxes can't have it.
type Contained struct {
	Contain, Within Containment
	Visibility      string // content-visibility
	Skipped         bool   // the contents are laid out but never seen
	Skippable       bool   // content-visibility: auto, which skips them while they are far from view
	// IntrinsicWidth and IntrinsicHeight take the place of the size of contents
	// that don't count. The size last seen is used first if a page asks for it.
	IntrinsicWidth, IntrinsicHeight Length
	RememberWidth, RememberHeight   bool
	// flowWide and flowTall are set when those sizes were given along and
	// across the lines, which is the other way round when lines run down.
	flowWide, flowTall bool
}

// Enclosed reports whether an element keeps its layout or its paint inside it.
func (c *Computed) Enclosed() bool { return c.Within&(ContainLayout|ContainPaint) != 0 }

// Confined reports whether an element keeps its background and overflow from
// the page around it, as the root element or the body.
func (c *Computed) Confined() bool { return c.Contain != 0 || c.Visibility != "" }

// Clips reports whether the contents are clipped along each axis.
func (c *Computed) Clips() (x, y bool) {
	paint := c.Within&ContainPaint != 0
	return c.ClipX || paint, c.ClipY || paint
}

// promises are what an element does because will-change names a property that
// could make it do so. https://drafts.csswg.org/css-will-change/
type promises uint8

const (
	promisesStack      promises = 1 << iota // it is a stacking context
	promisesLayer                           // it is one if its z-index counts
	promisesPlace                           // absolutely positioned boxes are placed in it
	promisesHold                            // so are fixed ones
	promisesDeep                            // it has one side in a space that it shares
	promisesStackPlace = promisesStack | promisesPlace
	promisesAll        = promisesStackPlace | promisesHold
)

// promise returns what naming a property in will-change does to an element.
// Transforms and containment need a box that can have them, and filters on the
// root element apply to the whole canvas and hold nothing.
func promise(name string, boxed, root bool) promises {
	switch standardName(name) {
	case "position":
		return promisesStackPlace
	case "z-index":
		return promisesLayer
	case "opacity", "clip-path", "mask", "mask-image", "mask-border", "mix-blend-mode", "isolation", "view-transition-name":
		return promisesStack
	case "filter", "backdrop-filter":
		if root {
			return promisesStack
		}
		return promisesAll
	case "contain", "transform", "translate", "rotate", "scale", "perspective", "transform-style", "offset-path":
		if boxed {
			return promisesAll
		}
	}
	return 0
}

// settlePromises works out what will-change does, once the display of the
// element is known, and whether it is the root element.
func (c *Computed) settlePromises(n *html.Node, boxed bool) {
	c.promised, c.unmoved = c.promised&promisesDeep, !boxed
	c.canvas = n.DataAtom == atom.Html && n.Parent != nil && n.Parent.Type == html.DocumentNode
	if c.Contents || c.Display == None {
		c.promised = 0
		return
	}
	if c.promised != 0 {
		c.promised |= promisesAll
	}
	for _, name := range c.playing {
		c.promised |= promise(name, boxed, c.canvas)
	}
	if c.WillChange == "" {
		return
	}
	for _, name := range syntax.SplitValues(c.WillChange, true) {
		c.promised |= promise(strings.TrimSpace(name), boxed, c.canvas)
	}
}

// Places reports whether an element is what absolutely positioned boxes in it
// are placed in.
func (c *Computed) Places() bool {
	return c.Position != "" && c.Position != "static" || c.promised&promisesPlace != 0 || c.Holds()
}

// Apart reports whether an element is painted as a unit, even one on a line
// whose blocks have boxes of their own.
func (c *Computed) Apart() bool { return c.Grouped() || c.promised&promisesStack != 0 }

// Snapped reports whether an element is painted from a whole pixel, and what is
// in it from there, as Chrome does for those with paint containment and those
// it expects to turn or scale.
func (c *Computed) Snapped() bool {
	return c.Within&ContainPaint != 0 || c.will("transform", "rotate", "scale", "perspective")
}

// will reports whether will-change names any of some properties.
func (c *Computed) will(names ...string) bool {
	return c.WillChange != "" && slices.ContainsFunc(syntax.SplitValues(c.WillChange, true), func(name string) bool {
		return slices.Contains(names, syntax.ASCIILower(strings.TrimSpace(name)))
	})
}

// WillTransform reports whether will-change says that an element will be
// transformed, which places its backgrounds as if it were.
func (c *Computed) WillTransform() bool { return c.will("transform", "translate", "rotate", "scale") }

func containment(value string) Containment {
	switch value {
	case "strict":
		return ContainSize | ContainLayout | ContainPaint | ContainStyle
	case "content":
		return ContainLayout | ContainPaint | ContainStyle
	}
	var out Containment
	for _, word := range strings.Fields(value) {
		out |= map[string]Containment{"size": ContainSize, "inline-size": ContainWidth, "layout": ContainLayout, "paint": ContainPaint, "style": ContainStyle}[word]
	}
	return out
}

func (c *Computed) containProperty(name, value string, root float64) {
	switch name {
	case "contain":
		c.Contain = containment(value)
	case "content-visibility":
		if c.Visibility = value; value == "visible" {
			c.Visibility = ""
		}
	case "contain-intrinsic-size":
		if list, ok := longhands(name, value); ok {
			for _, d := range list {
				c.containProperty(d.Name, d.Value, root)
			}
		}
	case "contain-intrinsic-width", "contain-intrinsic-height":
		size, remember := &c.IntrinsicWidth, &c.RememberWidth
		if name == "contain-intrinsic-height" {
			size, remember = &c.IntrinsicHeight, &c.RememberHeight
		}
		value, *remember = strings.CutPrefix(value, "auto ")
		*size = Length{}
		if value = strings.TrimSpace(value); value != "none" {
			if d, ok := cssvalue.ParseViewportLength(value, c.Size, root, c.viewport, c.viewportHeight); ok {
				*size = d
			}
		}
	}
}

// Elements drawn as a whole are boxes even on a line.
var pictured = []atom.Atom{atom.Img, atom.Canvas, atom.Video, atom.Audio, atom.Iframe, atom.Object, atom.Embed}

// Replaces is whether a gradient takes the place of an element's contents. Those
// of a pseudo-element are items beside others.
func (c *Computed) Replaces(n *html.Node) bool {
	return c.Drawn != nil && n != nil && n.Namespace == "" && !strings.HasPrefix(n.Data, "::")
}

// settleContainment works out the containment in force, once the display of
// the element is known.
func (c *Computed) settleContainment(n *html.Node) {
	c.Within = c.Contain
	if c.AnchorContainer {
		c.Within |= ContainStyle
	}
	if c.SizeContainer {
		c.Within |= ContainWidth | ContainStyle
	}
	if c.BlockContainer {
		c.Within |= ContainHeight
	}
	if c.Sideways {
		if c.Within&ContainSize == ContainWidth {
			c.Within ^= ContainSize
		}
		w, h, rw, rh := c.IntrinsicWidth, c.IntrinsicHeight, c.RememberWidth, c.RememberHeight
		if c.flowWide {
			c.IntrinsicHeight, c.RememberHeight = w, rw
		}
		if c.flowTall {
			c.IntrinsicWidth, c.RememberWidth = h, rh
		}
		if c.flowWide != c.flowTall {
			if c.flowWide {
				c.IntrinsicWidth, c.RememberWidth = Length{}, false
			} else {
				c.IntrinsicHeight, c.RememberHeight = Length{}, false
			}
		}
		c.flowWide, c.flowTall = false, false
	}
	picture := n.Namespace == "" && slices.Contains(pictured, n.DataAtom) || n.Namespace == "svg" && n.Data == "svg" || c.Replaces(n)
	name := displays[c.display]
	line := c.Display == Inline && slices.Contains([]string{"inline", "inline list-item"}, name) || strings.HasPrefix(name, "ruby")
	boxed := c.Display != None && !c.Contents && tableParts[name] == "" && (picture || !line)
	c.settlePromises(n, picture || !line)
	sized := boxed && !slices.Contains([]string{"table", "inline-table", "table-cell"}, name)
	c.Skipped = c.Visibility == "hidden" && sized
	c.Skippable = c.Visibility == "auto" && sized
	// With automatic visibility, the supplied intrinsic size is the
	// fallback until the box has been rendered at least once.
	if c.Skippable {
		c.RememberWidth, c.RememberHeight = true, true
	}
	// A box whose size its contents decide, as a table's is, still keeps its
	// layout and paint to itself.
	switch {
	case c.Skipped:
		c.Within |= ContainSize | ContainLayout | ContainPaint | ContainStyle
	case c.Visibility != "":
		c.Within |= ContainLayout | ContainPaint | ContainStyle
	}
	if c.Contents {
		c.Within = 0
	}
	if !sized {
		c.Within &^= ContainSize
	}
	if !boxed {
		c.Within &^= ContainLayout | ContainPaint
	}
}
