package forms

import (
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ClickCheckbox handles a page click when there is no script worker to
// perform the default action. A label can stand in for a CSS-hidden input.
func (d *Document) ClickCheckbox(target *html.Node) bool {
	for n := target; n != nil; n = n.Parent {
		switch n.DataAtom {
		case atom.Label, atom.Input:
			if n.DataAtom == atom.Label {
				n = labelControl(n)
			}
			id, ok := d.Index[n]
			return ok && d.Controls[id].Kind == "checkbox" && d.ClickControl(id)
		case atom.Button, atom.Select, atom.Textarea, atom.Details, atom.Embed, atom.Iframe:
			return false
		case atom.A, atom.Area:
			if has(n, "href") {
				return false
			}
		case atom.Audio, atom.Video:
			if has(n, "controls") {
				return false
			}
		case atom.Img:
			if has(n, "usemap") {
				return false
			}
		}
	}
	return false
}

func labelControl(label *html.Node) *html.Node {
	if id, explicit := state.Attr(label, "for"); explicit {
		if id == "" {
			return nil
		}
		root := label
		for root.Parent != nil {
			root = root.Parent
		}
		tree := state.TreeRoot(label)
		for n := range root.Descendants() {
			if attr(n, "id") == id && state.TreeRoot(n) == tree {
				return n
			}
		}
		return nil
	}
	for n := range label.Descendants() {
		switch n.DataAtom {
		case atom.Input:
			if !strings.EqualFold(attr(n, "type"), "hidden") {
				return n
			}
		case atom.Button, atom.Meter, atom.Output, atom.Progress, atom.Select, atom.Textarea:
			return n
		}
	}
	return nil
}

// ClickControl keeps native checkbox edits and resets in sync with :checked.
// The checked attribute remains the default, including for [checked] selectors.
func (d *Document) ClickControl(id int) bool {
	if id < 0 || id >= len(d.Controls) || d.Controls[id].Disabled {
		return false
	}
	c := d.Controls[id]
	changed := false
	for n, i := range d.Index {
		field := &d.Controls[i]
		if field.Kind != "checkbox" {
			continue
		}
		reset := c.Kind == "reset" && c.Form != 0 && field.Form == c.Form
		if i != id && (!reset || field.Checked == has(n, "checked")) {
			continue
		}
		state.ToggleCheckbox(n)
		field.Checked = state.Checked(n)
		changed = true
	}
	return changed
}
