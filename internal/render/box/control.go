package box

import (
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/render/control"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// sized reports whether an element is a form control, which has a natural
// size whatever is in it. A list of several choices is laid out as its
// options, and a button element as its contents.
func sized(n *html.Node) bool {
	if n.Namespace != "" {
		return false
	}
	switch n.DataAtom {
	case atom.Input, atom.Textarea, atom.Meter, atom.Progress, atom.Audio:
		return true
	case atom.Select:
		return !formstate.ListBox(n)
	}
	return false
}

// hugs reports whether a block is only as wide as its contents, as controls
// and buttons are, unless its container stretches it.
func (b *Box) hugs() bool {
	return b.Control || b.Node != nil && b.Node.DataAtom == atom.Button
}

// native reports whether the platform draws the whole of a control.
func (b *Box) native() bool { return b.Field != nil && !control.PageMenu(b.Field) }

// label returns the text a control draws on one line, apart from what is
// typed into it.
func label(n *html.Node) string {
	switch {
	case n.DataAtom == atom.Select:
		return control.SelectLabel(n)
	case n.DataAtom == atom.Input:
		return control.ButtonLabel(n)
	}
	return ""
}

// control returns the size of a control's content box where CSS leaves it
// automatic, and the baseline of a text field within that.
func (e *engine) control(b *Box, u edges) (size point, base unit) {
	if b.contains(styles.ContainSize) {
		size, base = e.control(b.emptied(), u)
		menu := b.Node.DataAtom == atom.Select // which has its arrow whatever is in it
		if menu && !b.native() {
			size.X = 0
			if !b.Style.NoAppearance {
				size.X = scaled(px(control.SelectInset), b.Style.Magnified())
			}
		}
		if l := b.Style.IntrinsicWidth; b.contains(styles.ContainWidth) && (l.Set || !menu) {
			size.X = resolve(l, 0)
		}
		if l := b.Style.IntrinsicHeight; b.contains(styles.ContainHeight) && (l.Set || !menu) {
			size.Y = resolve(l, 0)
		}
		return size, base
	}
	n, c := b.Node, b.Style
	// Native metrics describe the inline advance and line thickness.
	// CSS width and height are applied later, in physical coordinates.
	if c.Sideways {
		defer func() { size = pt(size.Y, size.X); base = 0 }()
	}
	if b.native() && !c.FieldContent {
		return whole(control.Native(b.Field, c, e.faces)), 0
	}
	line := e.leading(&c.Inherited)
	switch n.DataAtom {
	case atom.Audio:
		return pt(scaled(px(300), c.Magnified()), scaled(px(54), c.Magnified())), 0
	case atom.Meter:
		return pt(units(c.Size*5), units(c.Size)), 0
	case atom.Progress:
		return pt(units(10*c.Size), units(c.Size)), 0
	case atom.Textarea:
		return whole(control.Textarea(n, c, e.faces)), 0
	case atom.Select:
		tall, rise := line.rise+line.drop, line.rise // which Chrome leaves at a part of a pixel
		if c.BaseSelect {
			tall = max(tall, scaled(px(control.MinWidth), c.Magnified())-u.inner(0, 2))
		} else if !c.NoAppearance {
			// A menu is as tall as its font, whatever line height it has.
			font := e.glyphs(&c.Inherited)
			pad := scaled(px(control.SelectPad), c.Magnified())
			tall, rise = font.rise+font.drop+2*pad, font.rise+pad
		}
		if b.Field == nil && len(b.Children) > 0 {
			rise = 0 // its label is laid out, and has the baseline
		}
		width := px(control.SelectWidth(n, c, e.faces))
		if c.BaseSelect {
			width = max(width, scaled(px(control.MinWidth), c.Magnified())-u.inner(1, 3))
		}
		return pt(width, tall), rise
	}
	if control.InputKind(n) == "file" || b.Broken && alternative(n) != "" {
		input, _ := control.Input(n, c, e.faces)
		height, base := line.rise+line.drop, line.rise
		width := px(input.X) - u.inner(1, 3)
		look := c.FileButton
		if control.InputKind(n) != "file" {
			look = nil
		}
		if look != nil {
			_, status := control.FileParts(n)
			_, width = e.faces.Measure(c.Style, status)
		}
		if look != nil && look.Display != styles.None {
			button := &Box{Style: look}
			edges, text := used(button, 0), e.leading(&look.Inherited)
			h := text.rise + text.drop
			if definite(look.Height) {
				h = button.contentHeight(look.Height, -1, edges, 0)
			}
			h += edges.inner(0, 2) + edges.margin[0] + edges.margin[2]
			name, _ := control.FileParts(n)
			_, wide := e.faces.Measure(look.Style, name)
			if definite(look.Width) {
				wide = max(0, borderWidth(look.Width, 0, edges.inner(1, 3), look.BorderBox)-edges.inner(1, 3))
			}
			width += wide + edges.inner(1, 3) + edges.margin[1] + edges.margin[3]
			if h > height {
				// The button label is vertically centered within the extra height.
				base += (h - height) / 2
				height = h
			}
		}
		return pt(max(0, width), height), base
	}
	if size, descent, ok := control.TextInput(n, c, e.faces); ok {
		field, base := whole(size), px(size.Y-descent)
		if tall := line.rise + line.drop; c.Line.Set && tall > units(c.Size) {
			// Chrome leaves a line height at a part of a pixel, and takes the
			// font's own only instead of one no taller than the font size.
			field.Y, base = tall, line.rise
		}
		if c.TrimStart || c.TrimEnd {
			edge := e.textEdge(&c.Inherited)
			if c.TrimStart {
				field.Y += edge.rise - base
				base = edge.rise
			}
			if c.TrimEnd {
				field.Y = base + edge.drop
			}
		}
		return field, base
	}
	input, _ := control.Input(n, c, e.faces)
	size = whole(input).Sub(pt(u.inner(1, 3), u.inner(0, 2)))
	// Padding and borders go around a button's label, which is as tall as its
	// font whatever line height the page has, unless the button has its own.
	if text := label(n); text != "" || n.DataAtom == atom.Input && control.IsButton(n) {
		_, width := e.faces.Measure(c.Style, text)
		font := e.glyphs(&c.Inherited)
		if c.Line.Set {
			font = line
		}
		size = pt(width, font.rise+font.drop)
		if lines := strings.Split(text, "\n"); len(lines) > 1 {
			size.X = 0
			for _, v := range lines {
				_, w := e.faces.Measure(c.Style, v)
				size.X = max(w, size.X)
			}
			size.Y *= unit(len(lines))
		}
	}
	return pt(max(0, size.X), max(0, size.Y)), 0
}
