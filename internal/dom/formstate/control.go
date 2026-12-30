// Package formstate evaluates live HTML control state and validation constraints.
package formstate

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func inputType(n *html.Node) string {
	kind, _ := state.Attr(n, "type")
	switch kind = syntax.ASCIILower(kind); kind {
	case "hidden", "search", "tel", "url", "email", "password", "date", "month", "week", "time", "datetime-local", "number",
		"range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button":
		return kind
	}
	return "text"
}

// TextField reports whether a control takes typed text.
func TextField(n *html.Node) bool {
	switch n.Data {
	case "textarea":
		return true
	case "input":
		switch inputType(n) {
		case "text", "search", "tel", "url", "email", "password", "number", "date", "month", "week", "time", "datetime-local":
			return true
		}
	}
	return false
}

// ListBox reports whether a select shows several options at once.
func ListBox(n *html.Node) bool {
	size, _ := state.Attr(n, "size")
	rows, _ := value.WholeNumber(strings.TrimSpace(size))
	_, multiple := state.Attr(n, "multiple")
	return n.DataAtom == atom.Select && (rows > 1 || multiple)
}

func checked(n *html.Node) bool {
	_, on := state.Attr(n, "checked")
	return on
}

func disabledControl(n *html.Node, budget *int) (disabled, applicable bool) {
	_, disabled = state.Attr(n, "disabled")
	switch n.Data {
	case "option", "optgroup":
		for p := n.Parent; p != nil && !disabled; p = p.Parent {
			if p.Data == "select" {
				return disabledControl(p, budget)
			} else if p.Data != "optgroup" {
				break
			}
			_, disabled = state.Attr(p, "disabled")
		}
		return disabled, true
	case "input", "select", "textarea", "button", "fieldset":
	default:
		return false, false
	}
	if disabled {
		return true, true
	}
	// Only descendants of a disabled fieldset's first legend are exempt.
	for child := n; child.Parent != nil; child = child.Parent {
		*budget--
		if *budget < 0 {
			return false, false
		}
		if DisabledByFieldset(child, budget) {
			return true, true
		}
		if *budget < 0 {
			return false, false
		}
	}
	return false, true
}

// DisabledByFieldset checks a direct child's subtree, exempting the first
// legend. Native form collection passes nil for the selector work budget.
func DisabledByFieldset(child *html.Node, budget *int) bool {
	parent := child.Parent
	if parent == nil || parent.Data != "fieldset" {
		return false
	}
	if _, ok := state.Attr(parent, "disabled"); !ok {
		return false
	}
	if child.Data != "legend" {
		return true
	}
	for prev := child.PrevSibling; prev != nil; prev = prev.PrevSibling {
		if budget != nil {
			*budget--
			if *budget < 0 {
				return false
			}
		}
		if prev.Type == html.ElementNode && prev.Data == "legend" {
			return true
		}
	}
	return false
}

// radioGroup yields the radio buttons that share a name and a form owner.
func radioGroup(n *html.Node, budget *int) []*html.Node {
	name, _ := state.Attr(n, "name")
	if name == "" {
		return []*html.Node{n}
	}
	root := n
	for root.Parent != nil && root.Data != "form" {
		root = root.Parent
	}
	var group []*html.Node
	for c := range root.Descendants() {
		if *budget--; *budget < 0 {
			break
		}
		if c.Data == "input" && inputType(c) == "radio" {
			if other, _ := state.Attr(c, "name"); other == name {
				group = append(group, c)
			}
		}
	}
	return group
}

func radioGroupChecked(n *html.Node, budget *int) bool {
	for _, c := range radioGroup(n, budget) {
		if checked(c) {
			return true
		}
	}
	return false
}
