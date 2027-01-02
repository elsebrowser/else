// Package box lays pages out. It builds a tree of CSS
// boxes from the styled document, lays it out into a tree of fragments, and
// derives the display list and script geometry from those fragments.
//
// Sizes are measured and laid out by the same functions, so a box cannot be
// given a different width from the one its container reserved for it.
//
// The work runs in this order:
//
//   - tree.go builds the boxes, which box.go defines. table_tree.go adds the
//     parts a table is missing.
//   - layout.go sizes one box and lays out its contents as a [Fragment]. Each
//     kind of content has a file: flow.go, lines.go, flex.go, grid.go,
//     table.go, replaced.go and control.go. inline.go turns inline content
//     into the items that lines.go breaks, and baseline.go lines them up.
//     size.go and space.go hold what they share.
//   - columns.go fills columns with a finished fragment, which cut.go splits
//     into pieces, and position.go adds the positioned boxes to it.
//   - layer.go puts the fragments in stacking order and paint.go draws them.
//     spot.go tracks where each one lands on the page.
//   - links.go records what the view needs to know apart from the picture:
//     links, form controls and boxes that scroll.
//   - result.go is the way in, and reports geometry to scripts.
package box

import (
	"image"
	"image/color"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type Kind uint8

const (
	Block       Kind = iota // block-level block container
	Inline                  // inline box, split across lines
	Text                    // run of text inside an inline formatting context
	Atomic                  // inline-level block container, such as inline-block
	Break                   // forced line break
	Placeholder             // where a positioned box was written, taking no room
)

// Format is the formatting context a block container gives its children.
type Format uint8

const (
	Flow       Format = iota // blocks stacked vertically
	Lines                    // inline content broken into line boxes
	FlexRow                  // flex row
	Grid                     // columns from grid-template-columns
	FlexColumn               // flex column
	Table                    // table, holding rows, row groups and captions
)

// Part is what a box is inside a table. Other boxes have none.
type Part string

const (
	TableRow     Part = "row"
	TableGroup   Part = "group" // a header, body or footer
	TableColumn  Part = "column"
	TableCaption Part = "caption"
	TableCell    Part = "cell"
)

type Box struct {
	fate     fate
	Kind     Kind
	Format   Format
	Out      bool
	Replaced bool
	// Control marks a form control, which has a natural size whatever its
	// contents. Its only contents are its label or a text area's text.
	Control bool
	// noStart and noEnd mark a part of a split inline box that has lost
	// its left or right edge to another part.
	noStart, noEnd bool
	splitPlace     bool // empty place kept for an inline split around a block
	// faded marks a block inside an inline box that is partly transparent or masked.
	faded bool
	// spread is how much wider a cell draws its borders than it has them,
	// where it draws the table's half of a line around the table too.
	spread [4]int
	joins  *[4]color.RGBA // winning solid border at each collapsed table junction
	// carried lists enclosing inline containing blocks, innermost first.
	carried []*Box
	// Named inline ancestors split around this block.
	splitAnchors []*Box
	masked       []*Box // the inline boxes around it that have masks, which it shows through too
	// kept marks a block inside an inline box that holds fixed boxes, as one
	// with a filter does. It can't go across columns.
	kept bool
	// base is the block, in a ruby's pair of blocks, with the text that the
	// other annotates. The pair sits on a line by the baseline of that text.
	base *Box

	// shape is the picture that shape-outside takes the shape of a float from,
	// and shapeRows what was found in it, or in a gradient, at one size.
	shape     image.Image
	shapeRows []shapeRow
	shapeSize image.Point

	Node        *html.Node       // nil for an anonymous box
	Style       *styles.Computed // Text shares its parent's style and reads only Inherited.
	Text        string
	Children    []*Box
	Parent      *Box
	scopeParent *Box // Closest ancestor declaring anchor-scope, including display:contents.
	seq         int  // position in document order
	Highlights  []*styles.Computed
	Selected    bool // text or a picture that a script selected
	Part        Part
	grid        *tableGrid      // of a table
	own         *styles.Borders // of a table part, before they are collapsed
	// Chain lists the inline boxes around a text run or atomic, outermost first.
	Chain []*Box
	// Image is the picture of a replaced box, which has no children. A
	// replaced box with no picture loaded still takes its declared size.
	Image image.Image
	// Broken marks a picture that failed to load, drawn as an icon beside its
	// alternative text or in a frame.
	Broken bool
	// Field is set for a control that the platform draws.
	Field *forms.Control
	// Density is the picture's pixels to each CSS pixel, or 0 for one.
	Density    float64
	borderZoom float64
	// Bullet is the shape that marks a list item: disc, circle or square.
	// Marker is anything else beside its first line. A marker inside the item is
	// part of its contents instead.
	Bullet string
	Marker *Box
	// Legend is the first legend of a fieldset, which sits in its top border.
	Legend *Box
	// For an absolutely or fixed positioned box, Out is true. It is outside the
	// flow. A placeholder takes its place there, with the box in Held. Flex, grid
	// and table boxes have no such place, and keep theirs in Outs.
	Held *Box
	Outs []*Box
	// Foreign is the foreignObject elements of an inline SVG.
	Foreign []*Box
	cache   *fragmentCache
	// sub is the columns and rows that a subgrid takes from the grid around it.
	sub [2]*borrowed
}

// body returns the box of the body in that of the root element, if it has one.
func (b *Box) body() *Box {
	for _, kids := range [][]*Box{b.Children, b.Outs} {
		for _, k := range kids {
			if k.Held != nil {
				k = k.Held
			}
			// An inline body can be split into anonymous line boxes.
			if k.Node == nil && k.Format == Lines {
				if body := k.body(); body != nil {
					return body
				}
			}
			if k.Node != nil && k.Node.DataAtom == atom.Body {
				return k
			}
		}
	}
	return nil
}

func (b *Box) inlineLevel() bool { return b.Kind != Block }

// onLine reports whether a positioned box would be on a line if it
// were not positioned.
func (b *Box) onLine() bool {
	d := b.Style.Display
	return d == styles.Inline || d == styles.InlineBlock || d == styles.InlineFlex || d == styles.InlineGrid
}

func blank(b *Box) bool {
	return b.Kind == Placeholder || b.Kind == Text && b.Style.Space == styles.Normal && collapses(b.Text)
}

// empty reports whether something among inline content adds no height to its
// line: space, a float, or an inline box with nothing in it or at its sides.
func empty(b *Box) bool {
	if b.Kind != Inline {
		return blank(b) || floated(b)
	}
	first, last := b.ends()
	return (b.noStart || !b.sided(first)) && (b.noEnd || !b.sided(last)) && !slices.ContainsFunc(b.Children, func(k *Box) bool { return !empty(k) })
}

// sided reports whether an inline box has a margin, border or padding on a side.
func (b *Box) sided(side int) bool {
	m := b.Style.Margin[side]
	return b.edged(side) || set(m) && m.Evaluate(100) != 0
}

func floated(b *Box) bool {
	return b.Kind != Text && b.Node != nil && (b.Style.Float == "left" || b.Style.Float == "right")
}

func name(b *Box) string {
	if b.Node == nil {
		return "(anonymous)"
	}
	if id, ok := state.Attr(b.Node, "id"); ok {
		return b.Node.Data + "#" + id
	}
	return b.Node.Data
}
