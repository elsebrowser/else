package state

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/bidi"
)

// Direction resolves the dir attribute as :dir() sees it. The CSS direction
// property has no effect.
func Direction(n *html.Node, budget *int) string {
	for ; n != nil && *budget > 0; n = TreeParent(n) {
		*budget--
		if n.Type != html.ElementNode || n.Namespace != "" {
			continue
		}
		if dir := OwnDirection(n, budget); dir != "" {
			return dir
		}
	}
	return "ltr"
}

// OwnDirection returns the direction that an element sets itself, if any.
func OwnDirection(n *html.Node, budget *int) string {
	dir, _ := Attr(n, "dir")
	switch dir = syntax.ASCIILower(dir); {
	case dir == "ltr" || dir == "rtl":
		return dir
	case dir == "auto" || n.DataAtom == atom.Bdi:
		if n.DataAtom == atom.Input {
			// Only the types that hold text take their direction from it.
			dir = "ltr"
			switch kind, _ := Attr(n, "type"); syntax.ASCIILower(kind) {
			case "date", "month", "week", "time", "datetime-local", "number", "range", "color", "checkbox", "radio", "file", "image":
			default:
				dir = strongDirection(ControlValue(n))
			}
		} else if n.DataAtom == atom.Textarea {
			dir = strongDirection(ControlValue(n))
		} else {
			dir = contentDirection(n, budget)
		}
		if dir == "" {
			dir = "ltr"
		}
		return dir
	case n.DataAtom == atom.Input:
		if kind, _ := Attr(n, "type"); strings.EqualFold(kind, "tel") {
			return "ltr"
		}
	}
	return ""
}

func contentDirection(n *html.Node, budget *int) string {
	for child := range n.ChildNodes() {
		*budget--
		if *budget <= 0 {
			break
		}
		dir := ""
		if child.Type == html.TextNode {
			dir = strongDirection(child.Data)
		} else if child.Type == html.ElementNode {
			switch child.DataAtom {
			case atom.Bdi, atom.Script, atom.Style, atom.Textarea:
				continue
			}
			own, _ := Attr(child, "dir")
			switch syntax.ASCIILower(own) {
			case "ltr", "rtl", "auto":
				continue
			}
			dir = contentDirection(child, budget)
		}
		if dir != "" {
			return dir
		}
	}
	return ""
}

func strongDirection(s string) string {
	for _, r := range s {
		p, _ := bidi.LookupRune(r)
		switch p.Class() {
		case bidi.L:
			return "ltr"
		case bidi.R, bidi.AL:
			return "rtl"
		}
	}
	return ""
}
