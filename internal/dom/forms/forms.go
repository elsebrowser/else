// Package forms describes the controls for one native document.
package forms

import (
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type Option = ipc.Option
type Control = ipc.Control
type Form = ipc.Form

type Document struct {
	Forms       []Form
	Controls    []Control
	Index       map[*html.Node]int
	HasCheckbox bool
}

func attr(n *html.Node, name string) string { v, _ := state.Attr(n, name); return v }

func has(n *html.Node, name string) bool { _, ok := state.Attr(n, name); return ok }

func text(n *html.Node) string {
	var b strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

func label(n *html.Node) string { return strings.Join(strings.Fields(text(n)), " ") }

// Reject an oversized form as a whole. Truncating controls could drop
// required fields, change ownership or omit password restrictions.
const (
	MaxForms    = 256
	MaxControls = 512
	MaxOptions  = 4096
	maxFormText = 2 << 20
)

var errLimit = errors.New("page exceeds native form limits")

func destination(page *document.Page, raw, method, encoding string, skip bool) Form {
	f := Form{Method: "get", NoValidate: skip}
	switch strings.ToLower(method) {
	case "post", "dialog":
		f.Method = strings.ToLower(method)
	}
	switch strings.ToLower(encoding) {
	case "multipart/form-data", "text/plain":
		f.Encoding = strings.ToLower(encoding)
	}
	action := page.URL
	if raw = strings.TrimSpace(raw); raw != "" {
		action = page.Upgrade.Resolve(page.BaseURL, raw)
	}
	if action != nil && action.User == nil && (action.Scheme == "https" || weburl.LocalHTTP(page.URL) && weburl.LocalHTTP(action)) {
		f.Action = action.String()
		f.Blocked = weburl.SameOrigin(page.URL, action) && !page.FormActions.Allows(page.URL, action)
	}
	return f
}

func length(n *html.Node, name string) *int {
	v, err := strconv.ParseInt(attr(n, name), 10, 32)
	if err != nil || v < 0 {
		return nil
	}
	i := int(v)
	return &i
}

func Parse(page *document.Page) (*Document, error) {
	options, remaining := 0, maxFormText
	d := &Document{Index: make(map[*html.Node]int)}
	if page.DOM == nil {
		return d, nil
	}
	type radioGroup struct {
		form int
		name string
	}
	checked := map[radioGroup]int{}
	owners := map[*html.Node]int{}
	search := map[int]bool{}
	ids := map[string]int{}
	labels := map[string]string{}
	for n := range page.DOM.Descendants() {
		switch n.DataAtom {
		case atom.Form:
			if len(d.Forms) >= MaxForms {
				return nil, errLimit
			}
			f := destination(page, attr(n, "action"), attr(n, "method"), attr(n, "enctype"), has(n, "novalidate"))
			remaining -= len(f.Action)
			if remaining < 0 {
				return nil, errLimit
			}
			d.Forms = append(d.Forms, f)
			owners[n] = len(d.Forms)
			if f.Method == "get" && strings.EqualFold(attr(n, "role"), "search") {
				search[len(d.Forms)] = true
			}
			if id := attr(n, "id"); id != "" && ids[id] == 0 {
				ids[id] = len(d.Forms)
			}
		case atom.Label:
			if id := attr(n, "for"); id != "" {
				labels[id] = label(n)
				remaining -= len(labels[id])
				if remaining < 0 {
					return nil, errLimit
				}
			}
		}
	}
	for n := range page.DOM.Descendants() {
		switch n.DataAtom {
		case atom.Input, atom.Textarea, atom.Button, atom.Select:
		default:
			continue
		}
		if len(d.Controls) >= MaxControls {
			return nil, errLimit
		}
		c := Control{
			ID: len(d.Controls), Kind: n.Data, Selected: -1,
			Name: attr(n, "name"), Value: state.ControlValue(n),
			Label: attr(n, "aria-label"), Placeholder: attr(n, "placeholder"),
			Checked: state.Checked(n), Disabled: has(n, "disabled"),
			ReadOnly: has(n, "readonly"), Required: has(n, "required"),
		}
		c.Multiple = has(n, "multiple")
		c.Min, c.Max, c.Step = attr(n, "min"), attr(n, "max"), attr(n, "step")
		c.MinLength, c.MaxLength = length(n, "minlength"), length(n, "maxlength")
		c.Accept = attr(n, "accept")
		remaining -= len(c.Min) + len(c.Max) + len(c.Step) + len(c.Accept)
		if v, ok := state.Attr(n, "pattern"); ok {
			c.Pattern = &v
			remaining -= len(v)
		}
		if c.Label == "" {
			c.Label = labels[attr(n, "id")]
		}
		for child := n; child.Parent != nil; child = child.Parent {
			a := child.Parent
			switch a.DataAtom {
			case atom.Datalist, atom.Template:
				c.Disabled = true
			case atom.Form:
				c.Form = owners[a]
			case atom.Label:
				if c.Label == "" {
					c.Label = label(a)
				}
			case atom.Fieldset:
				if formstate.DisabledByFieldset(child, nil) {
					c.Disabled = true
				}
			}
		}
		if id, ok := state.Attr(n, "form"); ok {
			c.Form = ids[id]
		}
		native := true
		switch n.DataAtom {
		case atom.Input, atom.Button:
			c.Kind = strings.ToLower(attr(n, "type"))
			if n.DataAtom == atom.Button {
				if c.Kind != "button" && c.Kind != "reset" {
					c.Kind = "submit"
				}
				if caption := label(n); caption != "" {
					c.Label = caption
				} else if c.Form == 0 || c.Kind == "button" {
					// Preserve icon-only buttons without a form action. A native
					// control would cover the icon with a generated title.
					native = false
				}
			} else if c.Kind == "submit" || c.Kind == "reset" || c.Kind == "button" {
				c.Label = c.Value
			}
			switch c.Kind {
			case "checkbox", "radio":
				if c.Kind == "checkbox" && !c.Disabled {
					d.HasCheckbox = true
				}
				if !has(n, "value") {
					c.Value = "on"
				}
				if c.Kind == "radio" && c.Checked && c.Name != "" {
					key := radioGroup{c.Form, c.Name}
					if old, ok := checked[key]; ok {
						d.Controls[old].Checked = false
					}
					checked[key] = c.ID
				}
			case "file", "password":
				c.Value = ""
			case "hidden", "submit", "reset", "search", "email", "url", "tel", "number", "text",
				"date", "time", "datetime-local", "month", "week", "range", "color":
			case "image":
				c.Disabled = true
			case "button":
				// The app handles reader tabs and built-in page buttons directly, without scripts.
				c.Disabled = c.Disabled || !page.Scripted && page.Search == nil && (page.URL == nil || !weburl.IsHelpPage(page.URL.String()) && page.URL.String() != "about:settings" && page.URL.String() != "about:favourites" && page.URL.String() != "about:rss" && page.URL.String() != "about:history")
			default:
				c.Kind = "text"
			}
			if c.Kind == "submit" && c.Form > 0 && (has(n, "formaction") || has(n, "formmethod") || has(n, "formenctype") || has(n, "formnovalidate")) {
				base := d.Forms[c.Form-1]
				get := func(name, fallback string) string {
					if v, ok := state.Attr(n, name); ok {
						return v
					}
					return fallback
				}
				f := destination(page, get("formaction", base.Action), get("formmethod", base.Method), get("formenctype", base.Encoding), base.NoValidate || has(n, "formnovalidate"))
				if !has(n, "formaction") {
					f.Action, f.Blocked = base.Action, base.Blocked
				}
				c.Override = &f
				remaining -= len(f.Action)
			}
		case atom.Textarea:
			// Some search forms use a growing combobox for a single query.
			role := attr(n, "role")
			c.SearchArea = search[c.Form] && c.Name != "" && attr(n, "rows") == "1" &&
				(strings.EqualFold(role, "combobox") || strings.EqualFold(role, "searchbox"))
		case atom.Select:
			size, _ := value.WholeNumber(attr(n, "size"))
			for opt := range n.Descendants() {
				if opt.DataAtom != atom.Option {
					continue
				}
				v, ok := state.Attr(opt, "value")
				if !ok {
					v = label(opt)
				}
				title := attr(opt, "label")
				if title == "" {
					title = label(opt)
				}
				disabled := has(opt, "disabled") || opt.Parent.DataAtom == atom.Optgroup && has(opt.Parent, "disabled")
				if len(c.Options) == 0 && !c.Multiple && size <= 1 && opt.Parent == n && v == "" {
					c.PlaceholderOption = true
				}
				if !c.Multiple && (has(opt, "selected") || size <= 1 && c.Selected < 0 && !disabled) {
					c.Selected = len(c.Options)
				}
				options++
				remaining -= len(title) + len(v)
				if options > MaxOptions || remaining < 0 {
					return nil, errLimit
				}
				c.Options = append(c.Options, Option{Selected: has(opt, "selected"), Label: title, Value: v, Disabled: disabled})
			}
		}
		remaining -= len(c.Name) + len(c.Value) + len(c.Label) + len(c.Placeholder)
		if remaining < 0 {
			return nil, errLimit
		}
		if native {
			d.Index[n] = c.ID
		}
		d.Controls = append(d.Controls, c)
	}
	return d, nil
}

type Field = ipc.Field

// Preserve repeated names and document order, including line breaks in textareas.
func Encode(fields []Field) string {
	var parts []string
	replacer := strings.NewReplacer("%2A", "*", "~", "%7E")
	escape := func(s string) string {
		return replacer.Replace(url.QueryEscape(lineBreaks(s)))
	}
	for _, f := range fields {
		parts = append(parts, escape(f.Name)+"="+escape(f.Value))
	}
	return strings.Join(parts, "&")
}

func lineBreaks(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}
