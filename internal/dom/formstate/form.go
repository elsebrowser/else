package formstate

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// DefaultChecked reports the original checked or selected state, which
// scripts preserve separately once they start changing the live value.
func DefaultChecked(n *html.Node) bool {
	name := "checked"
	if n.Data == "option" {
		name = "selected"
	}
	_, on := state.Attr(n, name)
	return state.Flagged(n, "default-checked") || !state.Flagged(n, "dirty-checked") && on
}

// Matches reports whether a node matches a form pseudo-class.
func Matches(n *html.Node, pseudo string, budget *int) bool {
	switch pseudo {
	case "checked":
		switch n.Data {
		case "input":
			kind, _ := state.Attr(n, "type")
			return checked(n) && (strings.EqualFold(kind, "checkbox") || strings.EqualFold(kind, "radio"))
		case "option":
			_, selected := state.Attr(n, "selected")
			return selected
		}
	case "enabled", "disabled":
		disabled, ok := disabledControl(n, budget)
		return ok && disabled == (pseudo == "disabled")
	case "required", "optional":
		switch n.Data {
		case "input":
			kind, _ := state.Attr(n, "type")
			switch strings.ToLower(kind) {
			case "hidden", "button", "submit", "reset", "image", "range", "color":
				return false
			}
		case "select", "textarea":
		default:
			return false
		}
		_, required := state.Attr(n, "required")
		return required == (pseudo == "required")
	case "valid", "invalid":
		ok, candidate := valid(n, budget)
		return candidate && ok == (pseudo == "valid")
	case "user-valid", "user-invalid":
		if n.Data == "form" || n.Data == "fieldset" || !state.Flagged(n, "user") {
			return false
		}
		ok, candidate := valid(n, budget)
		return candidate && ok == (pseudo == "user-valid")
	case "in-range", "out-of-range":
		in, limited := ranged(n, budget)
		return limited && in == (pseudo == "in-range")
	case "placeholder-shown":
		_, ok := state.Attr(n, "placeholder")
		if !ok || !TextField(n) || state.ControlValue(n) != "" {
			return false
		}
		if n.Data == "input" {
			switch inputType(n) {
			case "date", "month", "week", "time", "datetime-local":
				return false
			}
		}
		return true
	case "read-write", "read-only":
		write := false
		if TextField(n) {
			_, readonly := state.Attr(n, "readonly")
			disabled, _ := disabledControl(n, budget)
			write = !readonly && !disabled
		} else {
			for p := n; p != nil && p.Type == html.ElementNode; p = p.Parent {
				if editable, ok := state.Attr(p, "contenteditable"); ok {
					write = syntax.ASCIILower(editable) != "false"
					break
				}
			}
		}
		return write == (pseudo == "read-write")
	case "indeterminate":
		switch {
		case n.Data == "progress":
			_, has := state.Attr(n, "value")
			return !has
		case n.Data != "input":
			return false
		case inputType(n) == "checkbox":
			return state.Flagged(n, "indeterminate")
		case inputType(n) == "radio":
			return !radioGroupChecked(n, budget)
		}
		return false
	case "default":
		switch n.Data {
		case "option":
			return DefaultChecked(n)
		case "input":
			kind := inputType(n)
			if kind == "checkbox" || kind == "radio" {
				return DefaultChecked(n)
			}
			if kind != "submit" && kind != "image" {
				return false
			}
		case "button":
			if kind, _ := state.Attr(n, "type"); kind != "" && syntax.ASCIILower(kind) != "submit" {
				return false
			}
		default:
			return false
		}
		// A form's default button is its first submit button.
		form := n.Parent
		for form != nil && form.Data != "form" {
			form = form.Parent
		}
		if form == nil {
			return false
		}
		for c := range form.Descendants() {
			if *budget--; *budget < 0 {
				return false
			}
			submit := c.Data == "input" && (inputType(c) == "submit" || inputType(c) == "image")
			if c.Data == "button" {
				kind, _ := state.Attr(c, "type")
				submit = kind == "" || syntax.ASCIILower(kind) == "submit"
			}
			if submit {
				return c == n
			}
		}
	}
	return false
}
