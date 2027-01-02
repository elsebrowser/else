// Package paint describes retained drawing commands in document CSS pixels.
package paint

import (
	"image"
	"image/color"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/style/anchor"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"
)

// Sticky describes the allowed document-space origins of a foreground.
type Sticky struct {
	Start int `json:"start"`
	End   int `json:"end"`
	Top   int `json:"top"`
}

// StickyBand stores a bar at its pinned offset in the foreground texture.
type StickyBand struct{ Start, Top, Height int }

type List struct {
	Dark        bool       // whether the root element has a dark colour scheme
	CanvasColor color.RGBA // Explicit canvas colour before compositing onto the default backdrop.
	Bands       []StickyBand
	Pins        map[*html.Node]*Sticky // Independent sticky elements sharing a foreground.
	// StickyOnly marks snapshots with invariant document pixels. The inclusive
	// interval is empty when the foreground elements never all pin together.
	StickyOnly      *[2]int
	ScrollDependent bool
	ScrollTop       int
	ScrollLeft      int // of the page in a frame
	Sticky          *Sticky
	Backdrop        *List   // Optional stationary viewport behind transparent document tiles.
	Fixed           *List   // Optional transparent foreground in viewport coordinates.
	Zoom            float64 // Layout zoom, independent of the backing scale. Zero means 1.
	Bounds          image.Rectangle
	Commands        []Command
	Links           []Link
	Cursors         []Cursor
	Hits            []Hit // for a page that changes with the pointer; the last one at a point wins
	Boxes           []ElementBox
	Snaps           []*SnapPort // each comes after those around it

	// mark identifies the commands, and from those of the list that edits
	// were made to for these.
	mark, from *mark
	edits      []Edit
}

// Scroller is a box that scrolls what is in it, in document CSS pixels. Min is
// below zero for one that starts at its right.
type Scroller struct {
	Placed           bool // it has been scrolled, rather than being where it starts
	ID               int
	Offset, Min, Max image.Point
}

// Gradient interpolates premultiplied colours along a line, out from a centre,
// or around one. Resolve makes everything a share of the size it covers.
type Gradient struct {
	Space, Hue string // interpolation space and hue direction, empty for legacy sRGB
	Kind       GradientKind
	Repeat     bool
	Stops      []ColourStop

	X, Y   float64 // Linear: the unit vector it follows, or only signs if Corner.
	Corner bool    // It points so that the other two corners have the same colour.

	Centre [2]Extent // Radial and Conic
	Radii  [2]Extent // Radial, unless Reach is set
	Reach  string    // Radial: closest-side, farthest-corner and so on
	Circle bool
	From   float64 // Conic: the turn that it starts at, clockwise from the top
}

type GradientKind uint8

const (
	Linear GradientKind = iota
	Radial
	Conic
)

// Extent is a share of a size plus a distance.
type Extent struct{ Share, Pixels float64 }

func (e Extent) Of(size float64) float64 { return e.Share*size + e.Pixels }

// Times returns a gradient with its distances multiplied, but not its shares.
func (g *Gradient) Times(by float64) *Gradient {
	if g == nil {
		return nil
	}
	r := *g
	r.Stops = slices.Clone(g.Stops)
	for i := range r.Stops {
		r.Stops[i].Pixels *= by
	}
	for i := range 2 {
		r.Centre[i].Pixels *= by
		r.Radii[i].Pixels *= by
	}
	return &r
}

// Resolve fits a gradient to a size in CSS pixels. It returns a new one if
// anything depends on the size, since boxes share a declaration.
func (g *Gradient) Resolve(w, h float64) *Gradient {
	r := *g
	length := math.Abs(g.X)*w + math.Abs(g.Y)*h
	switch {
	case g.Kind == Conic:
		r.Centre = [2]Extent{{Share: g.Centre[0].Of(w) / w}, {Share: g.Centre[1].Of(h) / h}}
		return &r
	case g.Kind == Radial:
		x, y := g.Centre[0].Of(w), g.Centre[1].Of(h)
		rx, ry := g.radii(x, y, w, h)
		r.Reach = ""
		r.Centre = [2]Extent{{Share: x / w}, {Share: y / h}}
		r.Radii = [2]Extent{{Share: rx / w}, {Share: ry / h}}
		length = rx
	case g.Corner:
		n := math.Hypot(w, h)
		r.X, r.Y, r.Corner = g.X*h/n, g.Y*w/n, false
		length = 2 * w * h / n
	case !slices.ContainsFunc(g.Stops, func(s ColourStop) bool { return s.Pixels != 0 }):
		return g
	}
	r.Stops = slices.Clone(g.Stops)
	r.ResolveStops(length)
	return &r
}

// radii are those of a radial gradient centred at x,y in a box. None is zero,
// where everything is past the last stop.
func (g *Gradient) radii(x, y, w, h float64) (float64, float64) {
	rx, ry := g.Radii[0].Of(w), g.Radii[1].Of(h)
	if g.Reach != "" {
		pick := func(a, b float64) float64 { return max(a, b) }
		if strings.HasPrefix(g.Reach, "closest") {
			pick = func(a, b float64) float64 { return min(a, b) }
		}
		rx, ry = pick(math.Abs(x), math.Abs(w-x)), pick(math.Abs(y), math.Abs(h-y))
		corner := strings.HasSuffix(g.Reach, "corner")
		switch {
		case g.Circle && corner:
			rx = math.Hypot(rx, ry)
			ry = rx
		case g.Circle:
			rx = pick(rx, ry)
			ry = rx
		case corner: // through it, with the shape of the ellipse to the sides
			rx, ry = rx*math.Sqrt2, ry*math.Sqrt2
		}
	}
	return max(rx, 1e-6), max(ry, 1e-6)
}

type ColourStop struct {
	Position float64 // along the line, as a share of it
	Pixels   float64 // added to that
	Auto     bool
	Current  bool // takes the colour of the element using this gradient
	Hint     bool // no stop, but where the colours of those around it are half mixed
	Colour   color.RGBA
	Written  colour.Colour // the same before it was fitted to sRGB, if known
	Curve    float64       // the power of the way from the stop before that is mixed, or 0 for 1
}

// In is the colour of a stop in a space, with all that sRGB has no room for.
func (s ColourStop) In(space string) colour.Colour {
	if s.Written.Space != "" {
		return s.Written.To(space)
	}
	return colour.Opaque(color.NRGBAModel.Convert(s.Colour).(color.NRGBA)).To(space)
}

// ResolveStops fixes stop order and distributes omitted positions after
// converting absolute distances to fractions of the gradient line.
func (g *Gradient) ResolveStops(length float64) {
	last := 0
	for i := range g.Stops {
		s := &g.Stops[i]
		if s.Auto {
			continue
		}
		if s.Pixels != 0 {
			s.Position += s.Pixels / length
			s.Pixels = 0
		}
		if i == 0 {
			continue
		}
		from := g.Stops[last].Position
		s.Position = max(from, s.Position)
		for k := last + 1; k < i; k++ {
			g.Stops[k].Position = from + (s.Position-from)*float64(k-last)/float64(i-last)
			g.Stops[k].Auto = false
		}
		last = i
	}
	g.hints()
}

// hintSteps is how many straight changes of colour stand for a curved one.
const hintSteps = 32

// hints puts stops where the hints are, along the curve that each asks for.
func (g *Gradient) hints() {
	if !slices.ContainsFunc(g.Stops, func(s ColourStop) bool { return s.Hint }) {
		return
	}
	var out []ColourStop
	curve := 0.
	for i, s := range g.Stops {
		if !s.Hint {
			if curve != 0 {
				s.Curve, curve = curve, 0
			}
			out = append(out, s)
			continue
		}
		if i == 0 || i == len(g.Stops)-1 {
			continue
		}
		a, b := g.Stops[i-1], g.Stops[i+1]
		width := b.Position - a.Position
		at := 0.0
		if width > 0 {
			at = (s.Position - a.Position) / width
		}
		switch s.Hint = false; {
		case at <= 0:
			s.Colour, s.Written = b.Colour, b.Written
			out = append(out, s)
		case at >= 1:
			s.Colour, s.Written = a.Colour, a.Written
			out = append(out, s)
		case at != .5 && g.Space != "":
			// Steps between hues could each go the long way round.
			curve = math.Log(.5) / math.Log(at)
		case at != .5:
			power := math.Log(at) / math.Log(.5)
			for k := 1; k < hintSteps; k++ {
				share := float64(k) / hintSteps
				mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*share)) }
				out = append(out, ColourStop{Position: a.Position + width*math.Pow(share, power), Colour: color.RGBA{
					R: mix(a.Colour.R, b.Colour.R), G: mix(a.Colour.G, b.Colour.G), B: mix(a.Colour.B, b.Colour.B), A: mix(a.Colour.A, b.Colour.A)}})
			}
		}
	}
	g.Stops = out
}

// Backdrop filters already painted pixels within the element's bounds.
type Backdrop struct {
	Corners [4]image.Point
	Filters []Filter
}

// Reach is how far away the pixels that a backdrop is filtered from may be.
func (b *Backdrop) Reach() float64 {
	reach := 0.
	for _, f := range b.Filters {
		if f.Shadow != nil {
			offset := f.Shadow.Offset
			reach += float64(max(offset.X, -offset.X, offset.Y, -offset.Y))
		}
		if f.Blur > 0 {
			reach += 3*f.Blur + 1
		}
	}
	return reach
}

// Bounds covers the line box for text, or the destination for fills and images.
// Dot preserves the fractional baseline origin for each text run.
type Command struct {
	// Transform is relative to Bounds.Min so later layout moves preserve it.
	Transform *affine.Matrix
	Layers    []Layer
	Mask      []MaskLayer // of the group, first underneath
	Letters   *Letters    // that a background shows only through, if any
	Cut       *Outline    // the group shows only inside this
	Pattern   *Pattern
	Gradient  *Gradient
	Backdrop  *Backdrop
	Scroller  *Scroller
	Group     *Group           // The innermost that it fades with, if any.
	Clip      *image.Rectangle // Intersection of ancestor overflow clips in document coordinates.
	Rounds    *RoundClip       // the corners of those clips that are round
	Box       *Box
	Line      *Line // Bounds is where a solid line would be.
	Bounds    image.Rectangle
	Colour    color.RGBA
	Crop      bool // The clip is of the group once it is filtered.
	RTL       bool // the text runs right to left, from the right of Bounds
	Central   bool // align glyphs by the centre of the em in vertical text
	Joined    bool // the text follows other text with no space between them
	Node      *html.Node
	Text      string
	Drawn     string   // the forms of its letters, if they join, a character for each
	Shadows   []Shadow // of the text
	Dot       fixed.Point26_6
	Style     *typography.Style // immutable, shared by text runs in a frame
	Image     image.Image
	DarkImage bool             // render an embedded SVG with a dark color scheme
	Pixelated bool             // the image is enlarged in blocks, not smoothly
	Source    *image.Rectangle // cropped source, nil for the whole image
	ImageClip *ImageClip
	// ImageSize retains the unclipped destination size of a background.
	ImageSize image.Point
	// Exact is the size of an inline SVG before it is rounded, if it isn't
	// whole. Its contents have this scale in Bounds, which has the whole size.
	Exact *[2]float64
}

// ImageSource returns the part of the image to draw.
func (c *Command) ImageSource() image.Rectangle {
	if c.Source != nil {
		return *c.Source
	}
	if c.Image == nil {
		return image.Rectangle{}
	}
	return c.Image.Bounds()
}

// FontStyle returns a copy so raster scaling cannot change other runs.
func (c *Command) FontStyle() typography.Style {
	if c.Style == nil {
		return typography.Style{}
	}
	return *c.Style
}

// Letters are the text and lines in an element, in black. Commands that are
// painted after the background are added to them.
type Letters struct {
	Commands []Command
	// Text points at glyphs collected after a border-area text mask is created.
	Text *Letters
}

// Moved returns the letters somewhere else.
func (l *Letters) Moved(by image.Point) *Letters {
	if l == nil {
		return nil
	}
	moved := &Letters{Commands: slices.Clone(l.Commands), Text: l.Text.Moved(by)}
	for i := range moved.Commands {
		cmd := &moved.Commands[i]
		cmd.Bounds, cmd.Rounds = cmd.Bounds.Add(by), cmd.Rounds.Moved(by)
		cmd.Dot = cmd.Dot.Add(fixed.P(by.X, by.Y))
		if cmd.Clip != nil {
			clip := cmd.Clip.Add(by)
			cmd.Clip = &clip
		}
	}
	return moved
}

// MaskLayer is an image that a group shows through, placed relative to the
// bounds of its command.
type MaskLayer struct {
	Luminance bool
	Content   Command
	Composite string // with the layers under it: add, subtract, intersect or exclude
}

// Outline is a shape made of closed lines, in CSS pixels from the bounds of its
// command.
type Outline struct {
	Lines   [][][2]float64
	EvenOdd bool // rather than all that the lines go round
	// Letters are lines around each letter that is inside too. The Letters of
	// the command draw those.
	Letters [][][2]float64
	// Depth tells the clips on an element apart. All of them apply, while those
	// of the same depth are for the parts of an element on several pages or lines.
	Depth int
}

// Shown returns the text to draw or measure. Text is the text to read.
func (c *Command) Shown() string {
	if c.Drawn != "" {
		return c.Drawn
	}
	return c.Text
}

// Group is an element that is partly transparent or has filters, a shape or a
// mask. Everything in it is painted first, then filtered, cut, masked and faded as one
// picture. Its commands are together in the list, as far as the paint order
// allows.
type Group struct {
	Parent  *Group
	Alpha   float64
	Filters []Filter
	Blend   string // mix-blend-mode, or empty
	// Through is set if the element filters what is behind it, which then shows
	// in the picture.
	Through bool
}

// Filter changes colours, blurs or adds a shadow, whichever is set.
type Filter struct {
	Reference string     // SVG filter URL with fragment
	Sheet     *html.Node `json:"-"`
	// Colours has a row for each of red, green, blue and alpha: what to take of
	// each of them, then what to add. They run from 0 to 1, not premultiplied.
	Colours *[4][5]float64
	Blur    float64 // the standard deviation, of the shadow if it has one
	Shadow  *Shadow
	Current bool // drop-shadow uses the element text colour
}

// Reach is how far filters may paint outside a picture.
func Reach(filters []Filter) int {
	reach := 0.
	for _, f := range filters {
		if f.Colours != nil {
			continue
		}
		reach += 4*f.Blur + 2
		if f.Shadow != nil {
			reach += float64(max(f.Shadow.Offset.X, -f.Shadow.Offset.X, f.Shadow.Offset.Y, -f.Shadow.Offset.Y))
		}
	}
	return int(math.Ceil(reach))
}

// In reports whether a group is another one or inside it.
func (g *Group) In(other *Group) bool {
	for ; g != nil; g = g.Parent {
		if g == other {
			return true
		}
	}
	return false
}

// Recolour returns what a colour filter makes of a premultiplied colour.
func Recolour(m *[4][5]float64, c color.RGBA) color.RGBA {
	if c.A == 0 { // No filter adds to alpha.
		return c
	}
	unit := func(v float64) float64 { return max(0, min(1, v)) }
	a := float64(c.A)
	r, g, b := float64(c.R)/a, float64(c.G)/a, float64(c.B)/a
	alpha := unit(m[3][0]*r+m[3][1]*g+m[3][2]*b+m[3][3]*a/255) * 255
	mix := func(k int) uint8 {
		return uint8(unit(m[k][0]*r+m[k][1]*g+m[k][2]*b+m[k][3]*a/255+m[k][4])*alpha + .5)
	}
	return color.RGBA{mix(0), mix(1), mix(2), uint8(alpha + .5)}
}

// Filtered returns a colour that covers the whole canvas as the filters of a
// group leave it. Blurs and shadows don't show on one.
func (g *Group) Filtered(c color.RGBA) color.RGBA {
	if g != nil {
		for _, f := range g.Filters {
			if f.Colours != nil {
				c = Recolour(f.Colours, c)
			}
		}
	}
	return c
}

// On returns a colour faded with a group into an opaque canvas.
func (g *Group) On(canvas, c color.RGBA) color.RGBA {
	alpha := 1.0
	if g != nil {
		alpha = g.Alpha
	}
	left := 1 - float64(c.A)/255*alpha
	mix := func(under, v uint8) uint8 { return uint8(float64(under)*left + float64(v)*alpha + .5) }
	return color.RGBA{mix(canvas.R, c.R), mix(canvas.G, c.G), mix(canvas.B, c.B), 255}
}

// Line is a line on text that isn't solid. Its pattern starts at the left of the
// command's bounds, and is drawn in whole device pixels.
type Line struct {
	Style string // double, dotted, dashed or wavy, or empty for solid
	Side  int    // of the text: 1 below, -1 above, or 0 through it
	// Gaps are the parts to leave out, where letters cross the line, in pixels
	// from its left.
	Gaps [][2]float64
}

// ImageClip keeps the rounded element box relative to the fitted image, or to
// a background.
// Object-fit can leave part of that box empty.
type ImageClip struct {
	Bounds  image.Rectangle
	Corners [4]image.Point
}

// AnchorValues are resolved in the containing block before fragmentation.
// Painted fragments can no longer recover these distances from their bounds.
type AnchorValues struct {
	Fallback   int
	AnchorAxes anchor.Axes
	ScrollAxes int // axes on which a fixed box follows its anchor (x=1, y=2)
	// Computed insets (TRBL), width and height before layout fills auto values.
	Computed                                 [6]string
	Insets                                   [4]float64
	Definite                                 [4]bool
	MinWidth, MinHeight, MaxWidth, MaxHeight string
}

// ElementBox records where layout placed an element, whether or not it paints
// anything. Layout moves and clips the boxes with the commands and links around
// them. Painters never read them.
type ElementBox struct {
	AnchorValues            *AnchorValues
	AnchorInsets            [2]bool
	PaddingBasis            float64
	ExactSize               [2]float64  // Border-box dimensions before pixel snapping.
	Fraction                [2]float64  // What snapping took from the box position.
	Size                    image.Point // Border-box size rounded independently of its position.
	Node                    *html.Node
	Bounds                  image.Rectangle  // The border box, before any transform.
	Transform               *affine.Matrix   // Relative to Bounds.Min, as for a Command.
	Clip                    *image.Rectangle // Intersection of ancestor overflow clips.
	Border, Padding, Margin [4]int           // Used widths, clockwise from the top.
	Inside                  image.Point      // The size within the borders, wherever it is.
	FloatBands              int
	Holds                   [2]float64   // The size within the padding, with its fractions of a pixel.
	Content                 bool         // Text or a picture in a line, not a whole element.
	Native                  bool         // A form control that the platform draws.
	Inline                  bool         // One line of an inline element.
	Continued               bool         // A later piece of a box split between columns.
	Drawn                   bool         // Something in an SVG, which has bounds but no box.
	TimelineShift           image.Point  // displacement from the untransformed flow position
	Moved                   image.Point  // by the transforms of it and what it is in
	StickyOffset            image.Point  // displacement to undo for scrollIntoView
	Scrolls                 *image.Point // How far a box can scroll each way, for scripts.
	Tracks                  *[2]string   // The columns and rows of a grid, for scripts.
}

// Transformed returns the bounds of the box after its transform.
func (b *ElementBox) Transformed() image.Rectangle {
	if b.Transform == nil {
		return b.Bounds
	}
	return b.Transform.Bounds(b.Bounds.Sub(b.Bounds.Min)).Add(b.Bounds.Min)
}

type Link struct {
	Bounds image.Rectangle
	Node   *html.Node
	URL    *url.URL
	Inert  bool // the mouse can't reach it, though the keyboard can
}

// Cursor is an area that shows a cursor. Those later in the list are on top.
type Cursor struct {
	Bounds image.Rectangle
	Node   *html.Node
	Kind   string // the CSS keyword, or empty for auto
}

func (l *List) HitTest(p image.Point) *Link {
	for i := len(l.Links) - 1; i >= 0; i-- {
		if p.In(l.Links[i].Bounds) && !l.Links[i].Inert {
			return &l.Links[i]
		}
	}
	return nil
}

// Box holds decoration geometry relative to the command's border box.
// Moving a command moves its shadows without changing document geometry.
type Box struct {
	Inner        bool // radii already fitted to the outer box before insetting
	Corners      [4]image.Point
	Border       [4]int
	BorderColour [4]color.RGBA
	Joins        *[4]color.RGBA // collapsed table corners, clockwise from top left
	BorderStyle  [4]string      // As in CSS, with unknown styles drawn solid.
	Shadows      []Shadow
}

type Shadow struct {
	Inset  bool
	Offset image.Point
	Blur   float64
	Spread int
	Colour color.RGBA
}

// Pattern positions a repeated background relative to its moving paint bounds.
type Pattern struct {
	Offset image.Point
	Repeat [2]bool
	Gap    image.Point // left clear between one image and the next
}

// Layer positions a background relative to its isolated element.
type Layer struct {
	Fixed   bool
	Mode    string
	Content Command
}

// Hit is an area where the pointer is on an element.
type Hit struct {
	Node   *html.Node
	Bounds image.Rectangle
	Text   bool     // of the element, and not its box
	Shape  *Shape   // of what is drawn in an SVG, or nil if it fills the bounds
	Cuts   []*Shape // that it is only inside
}
