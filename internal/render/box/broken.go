package box

import (
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/decoration"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// breakPicture lays out a picture that failed to load as Chrome does. One with
// alternative text is a box with an icon and the text, which has no size or
// ratio of its own if it is inline. One with an empty alt is a blank space of its size. One
// with no alt keeps its space, or has that of the icon.
func (b *Box) breakPicture(inline bool) {
	c := b.Style
	sized, icon := set(c.Width) && set(c.Height), styles.Length{Set: true, Value: 16 * c.Magnified()}
	if alternative(b.Node) != "" {
		b.Broken, b.Replaced = true, false
		if inline {
			// The atomic wrapper is internal. Column properties do not
			// turn inline alternative text into a multicolumn container.
			c.ColumnCount, c.ColumnWidth, c.ColumnHeight = 0, styles.Length{}, styles.Length{}
			c.AspectRatio = 0
			c.Width, c.Height = styles.Length{}, styles.Length{}
			c.Display, b.Kind = styles.InlineBlock, Atomic
		} else {
			if c.AspectRatio == 0 && !c.AutoRatio {
				c.AspectRatio = b.attributeRatio()
			}
			c.ClipX, c.ClipY = true, true
		}
		return
	}
	_, empty := state.Attr(b.Node, "alt")
	b.Broken = sized && !empty
	if b.contains(styles.ContainSize) {
		return // it has no size, for the icon or anything else
	}
	if empty || sized || c.AspectRatio > 0 {
		return
	}
	b.Image, b.Density = decoration.BrokenIcon(), 1
	c.ObjectFit, c.ObjectPosition = "none", styles.ObjectPosition{{Set: true}, {Set: true}}
	if inline {
		// A lone HTML dimension hint doesn't reserve a frame. Retain
		// explicit CSS sizing when the icon is the replaced content.
		_, width := state.Attr(b.Node, "width")
		_, height := state.Attr(b.Node, "height")
		if !set(c.Width) && !set(c.Height) || width || height {
			c.Width, c.Height = icon, icon
		}
	} else if !set(c.Height) {
		c.Height = icon
	}
}

// brokenIcon is the icon beside the text of a picture that failed to load.
func brokenIcon(b *Box) *Box {
	n := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img, Parent: b.Node}
	return &Box{Kind: Block, Node: n, Replaced: true, Image: decoration.BrokenIcon(), Style: &styles.Computed{Inherited: b.Style.Inherited, Display: styles.Block, Float: "left"}}
}
