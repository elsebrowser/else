package style

import (
	"bytes"
	"reflect"

	"github.com/elsebrowser/else/internal/css/style/variable"

	"golang.org/x/net/html"
)

// Repaint takes on what painting reads of another style and layout does not.
func (c *Computed) Repaint(from *Computed) {
	c.Fade, c.Blend, c.BlendModes = from.Fade, from.Blend, from.BlendModes
	c.Filters, c.Backdrop, c.Mask = from.Filters, from.Backdrop, from.Mask
	c.PerspectiveOrigin = from.PerspectiveOrigin
	c.Route = from.Route
	c.OriginZ, c.Preserve3D, c.OneSided, c.Perspective = from.OriginZ, from.Preserve3D, from.OneSided, from.Perspective
	c.Transform, c.Origin, c.TransformBox, c.list = from.Transform, from.Origin, from.TransformBox, from.list
	c.Translate, c.Rotate, c.Scale, c.Untransformed = from.Translate, from.Rotate, from.Scale, from.Untransformed
	c.ClipPath, c.ClipRect, c.EmptyClip = from.ClipPath, from.ClipRect, from.EmptyClip
	c.Background, c.writtenBackground, c.currentBackground, c.Backgrounds, c.spacedBackground = from.Background, from.writtenBackground, from.currentBackground, from.Backgrounds, from.spacedBackground
	c.Outline, c.Shadows, c.Corners = from.Outline, from.Shadows, from.Corners
	c.lineAbove = from.lineAbove
	c.Underline, c.Overline, c.LineThrough = from.Underline, from.Overline, from.LineThrough
	c.FirstLine, c.OnFirstLine, c.specifiedColour, c.lineColour, c.lineStyle, c.thickness = from.FirstLine, from.OnFirstLine, from.specifiedColour, from.lineColour, from.lineStyle, from.thickness
	c.SVGFill, c.SVGStroke, c.SVGLine = from.SVGFill, from.SVGStroke, from.SVGLine
	c.WillChange, c.playing, c.promised, c.declared = from.WillChange, from.playing, from.promised, from.declared
	for i := range c.Borders {
		to, own := &c.Borders[i], from.Borders[i]
		to.Explicit, to.Colour, to.Written = own.Explicit, own.Colour, own.Written
	}
	c.Inherited.Repaint(&from.Inherited)
}

// Repaint takes on what painting reads of another style and layout does not.
func (c *Inherited) Repaint(from *Inherited) {
	c.TextStrokeColour, c.TextStrokeWidth = from.TextStrokeColour, from.TextStrokeWidth
	c.Colour, c.writtenColour, c.spacedColour, c.TextFill, c.TextShadows = from.Colour, from.writtenColour, from.spacedColour, from.TextFill, from.TextShadows
	c.Lines = from.Lines
	c.UnderlineOffset, c.UnderlineFrom, c.UnderlineSide, c.SkipInk = from.UnderlineOffset, from.UnderlineFrom, from.UnderlineSide, from.SkipInk
	c.Invisible, c.Cursor, c.Untouchable, c.PointerOn, c.UserSelect = from.Invisible, from.Cursor, from.Untouchable, from.PointerOn, from.UserSelect
	c.vars = from.vars
}

// Repaints reports whether an element whose style becomes another only has to
// be painted again, as its layout stays the same.
func (c Computed) Repaints(to *Computed) bool {
	// What an element holds, and the parts of a table to paint, are found by layout.
	if c.Holds() != to.Holds() || c.Places() != to.Places() || (c.Backdrop == nil) != (to.Backdrop == nil) || c.Display == Inline && c.Apart() != to.Apart() {
		return false
	}
	// The font of a first line, and the edges of what is on it, take up room.
	same := func(was, now *Computed) bool { return was == now || was != nil && now != nil && was.Repaints(now) }
	if !same(c.FirstLine, to.FirstLine) || !same(c.OnFirstLine, to.OnFirstLine) {
		return false
	}
	shown := func(c *Computed) bool { return c.Background.A != 0 || len(c.Backgrounds.Images) > 0 }
	if c.TablePart != "" && shown(&c) != shown(to) || c.CollapseBorders && (c.Borders != to.Borders || c.Colour != to.Colour) {
		return false
	}
	c.Repaint(to)
	return reflect.DeepEqual(&c, to)
}

// Recolours reports whether an element whose style becomes another only changes
// what its own boxes and text are painted with. Anything else, such as how it
// fades or clips what is in it, can change how other elements are painted.
func (c Computed) Recolours(to *Computed) bool {
	c.Background, c.writtenBackground, c.currentBackground, c.spacedBackground = to.Background, to.writtenBackground, to.currentBackground, to.spacedBackground
	c.Shadows = to.Shadows
	c.Underline, c.Overline, c.LineThrough = to.Underline, to.Overline, to.LineThrough
	c.specifiedColour, c.lineColour, c.lineStyle, c.thickness = to.specifiedColour, to.lineColour, to.lineStyle, to.thickness
	c.playing, c.declared, c.vars = to.playing, to.declared, to.vars
	for i := range c.Borders {
		c.Borders[i].Explicit, c.Borders[i].Colour, c.Borders[i].Written = to.Borders[i].Explicit, to.Borders[i].Colour, to.Borders[i].Written
	}
	c.Colour, c.writtenColour, c.spacedColour, c.TextFill, c.TextShadows = to.Colour, to.writtenColour, to.spacedColour, to.TextFill, to.TextShadows
	c.Lines, c.TextStrokeColour = to.Lines, to.TextStrokeColour
	c.UnderlineOffset, c.UnderlineFrom, c.UnderlineSide, c.SkipInk = to.UnderlineOffset, to.UnderlineFrom, to.UnderlineSide, to.SkipInk
	return reflect.DeepEqual(&c, to)
}

// Turns reports whether an element whose style becomes another is turned, moved
// or made larger in another way, which can change how far down the page goes.
func (c *Computed) Turns(to *Computed) bool {
	return !reflect.DeepEqual(c.Transform, to.Transform) || c.Translate != to.Translate || c.Rotate != to.Rotate || c.Scale != to.Scale || !reflect.DeepEqual(c.Origin, to.Origin) || !reflect.DeepEqual(c.Route, to.Route)
}

// Resizes reports whether an element whose style becomes another only changes
// how much room it and what is in it have, besides what Recolours covers. Its
// contents are placed and painted in the same order as before.
func (c Computed) Resizes(to *Computed) bool {
	if !c.ClipX && !c.ClipY {
		c.Corners, c.cornerShapes = to.Corners, to.cornerShapes
	}
	c.Width, c.MaxWidth, c.Height, c.MinHeight, c.MaxHeight = to.Width, to.MaxWidth, to.Height, to.MinHeight, to.MaxHeight
	c.Padding, c.Margin, c.Borders, c.BorderBox = to.Padding, to.Margin, to.Borders, to.BorderBox
	c.AspectRatio, c.AutoRatio = to.AspectRatio, to.AutoRatio
	order := c.Order
	c.FlexStyle, c.GridStyle = to.FlexStyle, to.GridStyle
	c.Order = order
	c.fontMeasure = to.fontMeasure
	was := c.Inherited
	c.Inherited = to.Inherited
	now := &c.Inherited
	now.CollapseBorders, now.Zoom, now.Collapsed, now.Invisible = was.CollapseBorders, was.Zoom, was.Collapsed, was.Invisible
	now.RTL, now.Sideways, now.SidewaysMode, now.VerticalRL, now.BottomUp = was.RTL, was.Sideways, was.SidewaysMode, was.VerticalRL, was.BottomUp
	now.EmphasisMark, now.ListStyle, now.ListInside, now.ListImage = was.EmphasisMark, was.ListStyle, was.ListInside, was.ListImage
	now.Dark, now.FrameDark, now.Untouchable, now.UserSelect, now.Cursor = was.Dark, was.FrameDark, was.Untouchable, was.UserSelect, was.Cursor
	return c.Recolours(to)
}

// Painted reports whether a box's copy of a style paints as the style does.
func (c Computed) Painted(box *Computed) bool {
	was := c
	c.Repaint(box)
	return reflect.DeepEqual(&was, &c)
}

// Painted reports whether a box's copy of a style paints as the style does.
func (c Inherited) Painted(box *Inherited) bool {
	was := c
	c.Repaint(box)
	return reflect.DeepEqual(&was, &c)
}

// adopt gives the style of a new node for generated content to the one it had
// before, so that what refers to that is still right.
func (m Map) adopt(old, made *html.Node) *html.Node {
	if old == nil || made == nil || old == made || !alike(old, made) {
		return made
	}
	var move func(old, made *html.Node)
	move = func(old, made *html.Node) {
		if c, ok := m[made]; ok {
			m[old] = c
			delete(m, made)
		}
		for a, b := old.FirstChild, made.FirstChild; a != nil; a, b = a.NextSibling, b.NextSibling {
			move(a, b)
		}
	}
	move(old, made)
	return old
}

func alike(x, y *html.Node) bool {
	if x.Type != y.Type || x.Data != y.Data || !reflect.DeepEqual(x.Attr, y.Attr) {
		return false
	}
	a, b := x.FirstChild, y.FirstChild
	for ; a != nil && b != nil; a, b = a.NextSibling, b.NextSibling {
		if !alike(a, b) {
			return false
		}
	}
	return a == b
}

// Alike reports whether a style lays out and paints as another does. The
// nodes that they name, such as a marker or the sheet that a picture's address
// is from, belong to their own pages and are not compared, and neither are
// custom properties.
func (c *Computed) Alike(to *Computed, known Likeness) bool {
	if c == to {
		return true
	}
	if c == nil || to == nil {
		return false
	}
	return alikeFields(c, to, known)
}

//go:generate go run ./gen

func sameField[T any](a, b *T, known Likeness) bool {
	return sameValue(reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem(), known)
}

var nodeType = reflect.TypeFor[html.Node]()

// Likeness remembers comparisons of objects shared by the styles of two
// pages during one relayout. Addressable values keep the objects alive.
type Likeness map[comparison]bool

type comparison struct {
	a, b   reflect.Value
	length int // zero for pointers, otherwise the number of slice elements
}

func sameValue(a, b reflect.Value, known Likeness) bool {
	switch a.Kind() {
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() == b.Uint()
	case reflect.Float32, reflect.Float64:
		return a.Float() == b.Float()
	case reflect.String:
		return a.String() == b.String()
	case reflect.Struct:
		for i := range a.NumField() {
			if !sameValue(a.Field(i), b.Field(i), known) {
				return false
			}
		}
		return true
	case reflect.Array:
		return sameElements(a, b, known)
	case reflect.Slice:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		if a.Len() == 0 {
			return true
		}
		if a.Type().Elem().Kind() == reflect.Uint8 {
			return bytes.Equal(a.Bytes(), b.Bytes())
		}
		pair := comparison{a.Index(0), b.Index(0), a.Len()}
		if pair.a == pair.b {
			return true
		}
		if known == nil || a.Len() < 32 {
			return sameElements(a, b, known)
		}
		if same, ok := known[pair]; ok {
			return same
		}
		same := sameElements(a, b, known)
		known[pair] = same
		return same
	case reflect.Pointer:
		if a.Equal(b) || a.Type() == reflect.TypeFor[*variable.Scope]() {
			return true
		}
		if a.IsNil() || b.IsNil() {
			return false
		}
		if a.Type().Elem() == nodeType {
			return true
		}
		pair := comparison{a: a.Elem(), b: b.Elem()}
		if same, ok := known[pair]; ok {
			return same
		}
		same := sameValue(pair.a, pair.b, known)
		if known != nil {
			known[pair] = same
		}
		return same
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return a.Elem().Type() == b.Elem().Type() && sameValue(a.Elem(), b.Elem(), known)
	case reflect.Map:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		for it := a.MapRange(); it.Next(); {
			other := b.MapIndex(it.Key())
			if !other.IsValid() || !sameValue(it.Value(), other, known) {
				return false
			}
		}
		return true
	case reflect.Func:
		return a.IsNil() && b.IsNil()
	case reflect.Chan:
		return a.Equal(b)
	}
	return false
}

func sameElements(a, b reflect.Value, known Likeness) bool {
	for i := range a.Len() {
		if !sameValue(a.Index(i), b.Index(i), known) {
			return false
		}
	}
	return true
}
