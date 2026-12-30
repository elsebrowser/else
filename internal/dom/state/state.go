// Package state reads attributes and live element state from the retained HTML tree.
package state

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// FirstBody identifies the body whose overflow can propagate to the
// viewport. A hidden first body does not promote a later one.
func FirstBody(n *html.Node) bool {
	if n == nil || n.DataAtom != atom.Body || n.Parent == nil || n.Parent.DataAtom != atom.Html || n.Parent.Parent == nil || n.Parent.Parent.Type != html.DocumentNode {
		return false
	}
	for prev := n.PrevSibling; prev != nil; prev = prev.PrevSibling {
		if prev.DataAtom == atom.Body || prev.DataAtom == atom.Frameset {
			return false
		}
	}
	return true
}

// Attr returns the first attribute with the given key, including an empty value.
func Attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// A native checkbox can differ from its original HTML attribute.
const toggledMark = "\x00toggled"

// Checked returns the live state of a checkbox or radio button.
func Checked(n *html.Node) bool {
	_, on := Attr(n, "checked")
	_, toggled := Attr(n, toggledMark)
	return on != toggled
}

// ToggleCheckbox preserves the checked attribute for selectors and form reset.
func ToggleCheckbox(n *html.Node) {
	for i, a := range n.Attr {
		if a.Key == toggledMark {
			n.Attr = slices.Delete(n.Attr, i, i+1)
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: toggledMark})
}

// SchemeMark is on the document of a frame, with the scheme that its element has.
const SchemeMark = "\x00scheme"

// PrefersDark is whether the preferred colour scheme of the page that a node is
// in is dark. A page that names only one scheme for itself prefers that. A frame
// prefers what its element has, and any other page is light.
func PrefersDark(n *html.Node) bool {
	if n == nil {
		return false
	}
	for n.Parent != nil {
		n = n.Parent
	}
	scheme := strings.Fields(strings.ToLower(Meta(n, "color-scheme")))
	if dark := slices.Contains(scheme, "dark"); dark != slices.Contains(scheme, "light") {
		return dark
	}
	mark, _ := Attr(n, SchemeMark)
	return mark == "dark"
}

// DarkScheme is whether a color-scheme is dark on a page that prefers dark or not.
func DarkScheme(scheme string, prefers bool) bool {
	words := strings.Fields(strings.ToLower(scheme))
	return slices.Contains(words, "dark") && (prefers || !slices.Contains(words, "light"))
}

// MarkScheme gives the document of a frame the scheme that its element has, and
// reports whether that is a change.
func MarkScheme(root *html.Node, dark bool) bool {
	i := slices.IndexFunc(root.Attr, func(a html.Attribute) bool { return a.Key == SchemeMark })
	if dark == (i >= 0) {
		return false
	}
	if dark {
		root.Attr = append(root.Attr, html.Attribute{Key: SchemeMark, Val: "dark"})
	} else {
		root.Attr = slices.Delete(root.Attr, i, i+1)
	}
	return true
}

// Meta reads a named document hint from the head, ignoring templates
// and metadata belonging to embedded documents.
func Meta(root *html.Node, name string) string {
	if root == nil {
		return ""
	}
	for element := range root.ChildNodes() {
		if element.DataAtom != atom.Html {
			continue
		}
		for head := range element.ChildNodes() {
			if head.DataAtom != atom.Head {
				continue
			}
			for n := range head.ChildNodes() {
				if n.DataAtom == atom.Meta {
					if key, _ := Attr(n, "name"); strings.EqualFold(key, name) {
						if content, ok := Attr(n, "content"); ok {
							return content
						}
					}
				}
			}
		}
	}
	return ""
}

// A script that focuses an element leaves these marks in the tree, where the
// name's NUL keeps them apart from any attribute a page can write. FocusMark
// is on the focused element, with the value "visible" when a focus ring is
// due, and FocusWithinMark on it and each ancestor in the flat tree.
// HoverMark and ActiveMark are on the element under the pointer, or pressed
// by it, and each of its ancestors. Only a test's input driver sets those.
// ScrollMark has how far a script scrolled a box, across and down.
// SelectionMark is on what a script selected. On text it has where that starts
// and ends, in bytes.
const (
	XMLDocument     = "\x00xml-document"
	ImplicitDoctype = "\x00implicit-doctype"
	CanvasMark      = "\x00canvas"
	FocusMark       = "\x00focus"
	FocusWithinMark = "\x00focus-within"
	HoverMark       = "\x00hover"
	ActiveMark      = "\x00active"
	ScrollMark      = "\x00scroll"
	HighlightMark   = "\x00highlights"
	SelectionEdge   = "\x00selection-edge"
	SelectionMark   = "\x00selection"
	// SizeMark has the last size of the contents of a box that
	// contain-intrinsic-size: auto remembers, inline then block. An absent axis is -1.
	SizeMark = "\x00size"
	// RevealMark asks layout to check proximity using a scroll target's
	// actual enclosing boxes before falling back to estimated sizes.
	RevealMark = "\x00reveal"
)

// Scrolled reads how far a script has scrolled a box, in the pixels of its own
// zoom, and returns that in those of the page.
func Scrolled(n *html.Node, zoom float64) (image.Point, bool) {
	x, y, ok := ScrollOffset(n)
	whole := func(v float64) int { return int(math.Floor(v*zoom + 0.5)) }
	return image.Pt(whole(x), whole(y)), ok
}

// ScrollOffset keeps subpixel positions for client rectangles.
func ScrollOffset(n *html.Node) (x, y float64, ok bool) {
	mark, ok := Attr(n, ScrollMark)
	if !ok {
		return 0, 0, false
	}
	if _, err := fmt.Sscan(mark, &x, &y); err != nil {
		return 0, 0, false
	}
	return x, y, true
}

// parsedMark starts the name of a mark once HTML that has it is parsed, as a
// parser replaces NUL.
const parsedMark = "\uFFFD"

// RestoreMarks names the marks in a document parsed from a snapshot as they
// were in it. Its own page must have had no such names, for which see DropParsed.
func RestoreMarks(root *html.Node) {
	for n := range root.Descendants() {
		for i, a := range n.Attr {
			if name, ok := strings.CutPrefix(a.Key, parsedMark); ok && a.Namespace == "" {
				n.Attr[i].Key = "\x00" + name
			}
		}
	}
}

// DropParsed takes out what a page wrote that would become a mark in
// RestoreMarks.
func DropParsed(n *html.Node) {
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return strings.HasPrefix(a.Key, parsedMark) })
}

// FillMark is on the document of a drawing that a page shows at a size of its
// own choosing, whatever size the drawing asks for.
const FillMark = "\x00fill"

// FrameMark holds the HTML of a frame's document once a script has changed it.
const FrameHighlights = "\x00frame-highlights"
const FrameMark = "\x00frame"

// A script's worker records state the tree does not hold in these marks,
// whose names no page can write: a control's current value, and the names
// of states such as modal or defined.
const (
	ValueMark = "\x00value"
	StateMark = "\x00state"
	// Match popovers to their invoking elements even when neither has an id.
	TopLayerMark      = "\x00top-layer-order"
	InvokerMark       = "\x00invoker"
	PopoverSourceMark = "\x00popover-source"
)

// AdoptedState marks the style element that stands for the sheets a script
// has a document adopt.
const AdoptedState = "adopted"

// Flagged reports whether a script's worker gave an element a named state.
func Flagged(n *html.Node, name string) bool {
	value, _ := Attr(n, StateMark)
	for flag := range strings.FieldsSeq(value) {
		if flag == name {
			return true
		}
	}
	return false
}

// ElementID reads the unqualified id attribute, ignoring xml:id.
func ElementID(n *html.Node) string {
	for _, a := range n.Attr {
		if a.Key == "id" && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

// HighlightSpan is one layer of a custom highlight in paint order. Offsets
// are byte positions in a text node, or both zero on a replaced element.
type HighlightSpan struct {
	Caret    string `json:",omitempty"`
	Target   bool   `json:",omitempty"`
	Name     string
	From, To int
}
