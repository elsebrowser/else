package layout

import (
	"image"
	"math"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A recording says which element boxes layout adds to the display list. Boxes
// of form controls are always there, as the view places controls by them.
type recording int

const (
	recordNone recording = iota
	// Scripts measure the original tree, before ads are hidden, and see an
	// inline element as the text and pictures in it.
	recordScript
	// The inspector sees the same tree and layers as the view, and adds a box
	// with its own edges for each line of an inline element.
	recordInspector
	recordContainers
)

// InspectLayout records the box of every element, in stacking order. Unlike
// script measurements it uses the same hidden nodes and sticky layers as the view.
func (p *Prepared) InspectLayout(width, height int, zoom float64) (*paint.List, error) {
	return p.layoutViewport(width, height, zoom, recordInspector)
}

// Geometry describes a CSS box at the initial scroll position.
type Geometry struct {
	AnchorValues  *paint.AnchorValues
	AnchorInsets  [2]bool    // automatic insets resolved to zero by anchor positioning, X then Y
	ExactSize     [2]float64 // Untransformed border box before pixel snapping.
	Turned        bool       // It has a transform, which the two around this leave out.
	Seen          [4]float64 // With the transform: from Bounds to its corner, then its size.
	Fraction      [2]float64 // From Bounds to the origin before pixel snapping.
	timelineShift image.Point
	StickyOffset  image.Point
	Margin        [4]int
	Bounds        image.Rectangle
	Size          image.Point // of Bounds without any transforms
	Rects         []image.Rectangle
	Client        image.Rectangle
	flat          image.Rectangle // Bounds before any transforms
	edge          image.Point     // from the corner of flat to that of the padding
	Inside        image.Point     // the size of Client before it is moved to whole pixels
	Scroll        image.Point
	OffsetParent  *html.Node
	Offset        image.Point
	Drawn         bool            // something in an SVG, which has no more than bounds
	Skips         bool            // content-visibility: auto is skipping its contents
	Tracks        *[2]string      // the used columns and rows of a grid
	Pad           [4]int          // as laid out, clockwise from the top
	Snap          *paint.SnapPort // of a box that scrolls, or the page, if it snaps
}

// Hits are the areas where the pointer is on each element, with those on top
// last. Fixed ones are placed in the window and are above the rest.
type Hits struct{ Page, Fixed []paint.Hit }

// Measure runs network-free layout without requiring a background or border
// to be painted. Client rects are not intersected with ancestor clips.
func (p Prepared) Measure(width, height int) (map[*html.Node]Geometry, error) {
	return p.MeasureWithCleanup(width, height, nil)
}

// MeasureWithCleanup allows a constrained script worker to reclaim the box tree
// before allocating the per-node geometry map.
func (p Prepared) MeasureWithCleanup(width, height int, cleanup func()) (map[*html.Node]Geometry, error) {
	// Use the same cascade for laying out boxes and resolving offsets.
	if height > 0 {
		p.ensureFullViewport(width, height)
	} else {
		p.EnsureStyles(width)
	}
	list, err := p.layoutViewport(width, height, 1, recordScript)
	if err != nil {
		return nil, err
	}
	if p.Hits != nil {
		p.Hits.Page, p.Hits.Fixed = list.Hits, nil
		if list.Fixed != nil {
			p.Hits.Fixed = list.Fixed.Hits
		}
	}
	if cleanup != nil {
		cleanup()
	}
	result := p.geometry(list, width, height)
	if p.probe != nil {
		p.probe.Recycle(list)
	}
	for _, port := range list.Snaps {
		g := result[port.Node]
		g.Snap = port
		result[port.Node] = g
	}
	for n := range p.idle {
		g := result[n]
		g.Skips = true
		result[n] = g
	}
	return result, nil
}

// seenOf measures a transformed box more finely than in the whole pixels that
// it covers.
func seenOf(b *paint.ElementBox, bounds image.Rectangle) (out [4]float64) {
	x, y, w, h := b.Fraction[0], b.Fraction[1], b.ExactSize[0], b.ExactSize[1]
	low, high := affine.Extent(b.Transform.Polygon([][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}))
	by := bounds.Min.Sub(b.Bounds.Min)
	round := func(v float64) float64 { return math.Round(v*1e4) / 1e4 }
	return [4]float64{round(low[0] - float64(by.X)), round(low[1] - float64(by.Y)), round(high[0] - low[0]), round(high[1] - low[1])}
}

func (p *Prepared) geometry(list *paint.List, width, height int) map[*html.Node]Geometry {
	result := make(map[*html.Node]Geometry)
	textEnd := make(map[*html.Node]image.Point)
	lines := make(map[*html.Node]bool)
	scrolls := make(map[*html.Node]image.Point)
	for _, layer := range []*paint.List{list, list.Fixed} {
		if layer == nil {
			continue
		}
		for i := range layer.Boxes {
			b := &layer.Boxes[i]
			n, r := b.Node, b.Transformed()
			if b.Drawn {
				result[n] = Geometry{Bounds: r, Size: r.Size(), Rects: []image.Rectangle{r}, flat: b.Bounds.Sub(b.Moved), Drawn: true}
				continue
			}
			// A translation changes the exact origin but preserves size.
			// Bounds still enclose the transformed box in whole pixels.
			fraction, turned := b.Fraction, b.Transform != nil
			if m := b.Transform; m != nil && m.Flat() && m[0] == 1 && m[1] == 0 && m[3] == 0 && m[4] == 1 {
				fraction[0] += float64(b.Bounds.Min.X-r.Min.X) + m[2]
				fraction[1] += float64(b.Bounds.Min.Y-r.Min.Y) + m[5]
				turned = false
			}
			var seen [4]float64
			if turned {
				seen = seenOf(b, r)
			}
			if b.Inline {
				// Each line of it has a box, so its contents add nothing.
				g := result[n]
				// A block interrupting an inline paints before the text on
				// either side. Its first line still comes first in getClientRects.
				if len(g.Rects) > 0 && !b.Continued {
					g.Rects = append([]image.Rectangle{r}, g.Rects...)
				} else {
					g.Rects = append(g.Rects, r)
				}
				if len(g.Rects) == 1 || !r.Empty() {
					g.Bounds, g.flat = g.Bounds.Union(r), g.flat.Union(b.Bounds.Sub(b.Moved))
				}
				g.Size = g.Bounds.Size()
				if len(g.Rects) == 1 {
					g.ExactSize, g.Fraction, g.Turned, g.Seen = b.ExactSize, fraction, turned, seen
				} else {
					g.ExactSize, g.Fraction = [2]float64{}, [2]float64{}
				}
				result[n], lines[n] = g, true
				continue
			}
			if !b.Content {
				client := image.Rect(r.Min.X+b.Border[3], r.Min.Y+b.Border[0], r.Max.X-b.Border[1], r.Max.Y-b.Border[2])
				if g, ok := result[n]; ok && b.Continued {
					// The pieces make one box as wide as a column.
					g.Rects, g.Bounds, g.flat = append(g.Rects, r), g.Bounds.Union(r), g.flat.Union(b.Bounds.Sub(b.Moved))
					g.Client.Max.Y += client.Dy()
					g.Inside.Y += b.Inside.Y
					g.Scroll = g.Client.Size()
					delete(scrolls, n)
					g.Size = g.Bounds.Size()
					result[n] = g
					continue
				}
				result[n] = Geometry{AnchorValues: b.AnchorValues, AnchorInsets: b.AnchorInsets, ExactSize: b.ExactSize, Fraction: fraction, Turned: turned, Seen: seen, timelineShift: b.TimelineShift.Sub(b.Moved), StickyOffset: b.StickyOffset, Margin: b.Margin, Bounds: r, Size: b.Size, Rects: []image.Rectangle{r}, Client: client, flat: b.Bounds.Sub(b.Moved), edge: image.Pt(b.Border[3], b.Border[0]), Inside: b.Inside, Scroll: client.Size(), Tracks: b.Tracks, Pad: b.Padding}
				if b.Scrolls != nil {
					scrolls[n] = *b.Scrolls
				}
				continue
			}
			// Combine adjacent text runs into one fragment per inline line.
			if n.Type == html.TextNode {
				// Keep the text node's fragments for Range.selectNodeContents,
				// including direct text children of block containers.
				g := result[n]
				if last := len(g.Rects) - 1; last >= 0 && g.Rects[last].Min.Y == r.Min.Y {
					g.Rects[last] = g.Rects[last].Union(r)
				} else {
					g.Rects = append(g.Rects, r)
				}
				g.Bounds, g.flat = g.Bounds.Union(r), g.flat.Union(b.Bounds.Sub(b.Moved))
				result[n] = g
				n = n.Parent
				end := textEnd[n]
				textEnd[n] = image.Pt(max(end.X, r.Max.X), max(end.Y, r.Max.Y))
			}
			// A picture has a box of its own, unlike other content of an inline block.
			for ; n != nil && (p.Styles[n].Display == styles.Inline || n == b.Node && p.Styles[n].Display == styles.InlineBlock); n = n.Parent {
				if n.Type != html.ElementNode || lines[n] || result[n].Client != (image.Rectangle{}) {
					break
				}
				g := result[n]
				if k := len(g.Rects) - 1; k >= 0 && g.Rects[k].Min.Y == r.Min.Y {
					g.Rects[k] = g.Rects[k].Union(r)
				} else {
					g.Rects = append(g.Rects, r)
				}
				g.Bounds, g.flat = g.Bounds.Union(r), g.flat.Union(b.Bounds.Sub(b.Moved))
				g.Size = g.Bounds.Size()
				result[n] = g
			}
		}
	}
	// Propagate visible overflow from children, stopping at scroll containers.
	// An absolutely positioned box overflows what holds it, which is nil for
	// the page, and not the boxes between.
	out := map[*html.Node]image.Point{}
	var visit func(n, positioned, holder *html.Node) image.Point
	visit = func(n, positioned, holder *html.Node) image.Point {
		c := p.Styles[n]
		g, boxed := result[n]
		// A column spanner participates directly in its multicol container.
		// Its descendants skip positioned ancestors between those boxes.
		if c.SpanAll && !c.Detached() {
			for up := n.Parent; up != nil; up = up.Parent {
				parent := p.Styles[up]
				if parent.ColumnCount > 0 || parent.ColumnWidth.Set && !parent.ColumnWidth.Auto || parent.ColumnHeight.Set && !parent.ColumnHeight.Auto {
					if parent.Places() {
						positioned, holder = up, up
					}
					break
				}
				if parent.Holds() || parent.Detached() {
					break
				}
			}
		}
		if n.DataAtom != atom.Body {
			g.Offset = g.flat.Min
			// A fixed box is measured from the page, unless something holds it.
			held := false
			for up := n.Parent; up != nil && c.Position == "fixed" && !held; up = up.Parent {
				style := p.Styles[up]
				held = style.Holds()
			}
			// The top layer escapes positioned ancestors, including a
			// popover containing another independently raised popover.
			if !c.Overlay && (c.Position != "fixed" || held) {
				positioned := positioned
				// Static descendants measure from the nearest table or cell,
				// even though that table does not contain absolute positioning.
				if c.Position == "" || c.Position == "static" {
					for up := n.Parent; up != nil && up != positioned; up = up.Parent {
						if up.DataAtom == atom.Table || up.DataAtom == atom.Td || up.DataAtom == atom.Th {
							if _, exists := result[up]; exists {
								positioned = up
								break
							}
						}
					}
				}
				g.OffsetParent = positioned
				// Scrolling a box doesn't change the offsets of what is in it.
				// One that is absolutely positioned only moves with what holds it.
				out := c.Position == "absolute"
				for up := n.Parent; up != nil && up.Parent != nil && up.Parent.Type != html.DocumentNode; up = up.Parent {
					style := p.Styles[up]
					if out && !style.Places() {
						continue
					}
					out = style.Position == "absolute"
					if by, ok := state.Scrolled(up, p.Styles.ScrollZoom(up)); ok {
						g.Offset = g.Offset.Add(by)
					}
					if up == positioned {
						break
					}
				}
				if positioned != nil && (positioned.DataAtom != atom.Body || p.Styles[positioned].Position != "" && p.Styles[positioned].Position != "static") {
					g.Offset = g.Offset.Sub(result[positioned].flat.Min.Add(result[positioned].edge))
				}
			}
		}
		// What holds absolutely positioned boxes is measured from, as a
		// positioned box is.
		if n.DataAtom == atom.Body || c.Places() {
			positioned = n
		}
		outer := holder
		if c.Places() {
			holder = n
		}
		extent := textEnd[n]
		extent.X = max(extent.X, g.Client.Max.X)
		extent.Y = max(extent.Y, g.Client.Max.Y)
		for child := range n.ChildNodes() {
			if child.Type != html.ElementNode {
				continue
			}
			end := visit(child, positioned, holder)
			extent.X = max(extent.X, end.X)
			extent.Y = max(extent.Y, end.Y)
		}
		if n.DataAtom == atom.Svg {
			extent = g.Client.Max // it cuts off what is in it
		}
		if holder == n {
			extent.X, extent.Y = max(extent.X, out[n].X), max(extent.Y, out[n].Y)
		}
		if n.DataAtom == atom.Html {
			g.Client, g.Inside = image.Rect(0, 0, width, height), image.Pt(width, height)
			extent.X = max(extent.X, width, out[nil].X)
			c.PrincipalFlow(n, p.Styles)
			if left, up := c.ScrollsBack(); left || up {
				// A descendant can overflow toward the start of the page
				// even when the body itself fits the viewport.
				if left {
					extent.X = max(extent.X, g.Inside.X+scrolls[n].X)
				}
				if up {
					extent.Y = max(extent.Y, g.Inside.Y+scrolls[n].Y)
				}
				for child := range n.ChildNodes() {
					if child.DataAtom != atom.Body {
						continue
					}
					body := result[child]
					if left {
						extent.X = max(extent.X, width-body.Bounds.Min.X+max(0, body.Margin[3]))
					}
					if up {
						extent.Y = max(extent.Y, height-body.Bounds.Min.Y+max(0, body.Margin[0]))
					}
					break
				}
			}
			extent.Y = max(extent.Y, height, out[nil].Y, list.Bounds.Dy())
		}
		// Even a box with no height of its own has what overflows it.
		if most, ok := scrolls[n]; boxed && (ok || !g.Client.Empty()) {
			g.Scroll = extent.Sub(g.Client.Min)
			if ok && n.DataAtom != atom.Html && n.DataAtom != atom.Body {
				g.Scroll = g.Client.Size().Add(most)
			}
			// It is rounded as the size inside is, so that they match if all fits.
			g.Scroll = g.Scroll.Add(g.Inside.Sub(g.Client.Size()))
			if n.DataAtom == atom.Input && formstate.TextField(n) && state.ControlValue(n) == "" {
				g.Scroll.X = g.Inside.X
			}
		}
		if boxed {
			if c.Skipped && p.LockedScroll != nil {
				g.Scroll = p.LockedScroll(n, g.Inside, g.Scroll)
			}
			result[n] = g
		}
		if c.Position == "fixed" || boxed && g.Bounds.Size() == (image.Point{}) && extent == g.Client.Max {
			return image.Point{}
		}
		// When the body transfers its overflow to the viewport, its
		// descendants still extend the document's scrolling area.
		if state.FirstBody(n) && !c.Confined() {
			if root := p.Styles[n.Parent]; !root.ClipX && !root.ClipY && !root.Confined() {
				c.ClipX, c.ClipY = false, false
			}
		}
		limit := g.Bounds.Max
		if x, y := c.Clips(); c.ClipMargin > 0 && (x || y) && c.Within&styles.ContainLayout == 0 {
			c.ClipMargin *= c.Magnified()
			edge := decoration.Overflow(&c, decoration.Box{
				Bounds: g.Bounds, Padding: g.Pad,
				Border: [4]int{
					g.Client.Min.Y - g.Bounds.Min.Y, g.Bounds.Max.X - g.Client.Max.X,
					g.Bounds.Max.Y - g.Client.Max.Y, g.Client.Min.X - g.Bounds.Min.X,
				},
			})
			limit = edge.Max
		}
		if c.ClipX || c.Enclosed() {
			extent.X = min(limit.X, extent.X)
		}
		if c.ClipY || c.Enclosed() {
			extent.Y = min(limit.Y, extent.Y)
		}
		end := image.Pt(max(g.Bounds.Max.X, extent.X), max(g.Bounds.Max.Y, extent.Y))
		if c.Position == "absolute" && n.Parent != outer {
			out[outer] = image.Pt(max(out[outer].X, end.X), max(out[outer].Y, end.Y))
			return image.Point{}
		}
		return end
	}
	visit(p.root(), nil, nil)
	return result
}

// Move moves a box, as scrolling what it is in does.
func (g *Geometry) Move(by image.Point) {
	g.Bounds, g.flat = g.Bounds.Add(by), g.flat.Add(by)
	if g.Client != (image.Rectangle{}) {
		g.Client = g.Client.Add(by)
	}
	for i, r := range g.Rects {
		g.Rects[i] = r.Add(by)
	}
}

// TimelineBounds returns the box before transforms and sticky positioning.
func (g Geometry) TimelineBounds() image.Rectangle {
	return g.flat.Sub(g.timelineShift)
}
