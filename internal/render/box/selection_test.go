package box_test

import (
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"

	xhtml "golang.org/x/net/html"
)

// Selected text has a background of its own, and is laid out as it was.
func TestSelectedText(t *testing.T) {
	const sheet = `<!doctype html><style>body{margin:0;font:20px/30px sans-serif}.own::selection{background:rgb(0 128 0/.5);color:#fff}.solid::selection{background:rgb(0 128 0)}.bare::selection{background:transparent}.bad::selection{color:foo;background:bar}.back::selection{background:red;background:revert}a:visited::selection{background:rgb(0 128 0/.5)}</style>`
	paintOf := func(markup, mark string) *paint.List {
		page, err := html.Parse([]byte(sheet + markup))
		if err != nil {
			t.Fatal(err)
		}
		for n := range page.DOM.Descendants() {
			if mark != "" && n.Type == xhtml.TextNode && strings.HasPrefix(n.Data, "Some") {
				n.Attr = append(n.Attr, xhtml.Attribute{Key: state.SelectionMark, Val: mark})
			}
		}
		list, err := (&layout.Prepared{Page: &page}).LayoutViewport(400, 300, 1)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	text := func(l *paint.List) (words []string, end int, colours []color.RGBA, back []paint.Command) {
		for _, c := range l.Commands {
			switch {
			case c.Text != "":
				words, end, colours = append(words, c.Text), c.Bounds.Max.X, append(colours, c.Colour)
			case c.Node != nil && c.Node.Type == xhtml.TextNode:
				back = append(back, c)
			}
		}
		return
	}
	for _, tc := range []struct {
		name, markup, mark string
		words              []string
		back               color.RGBA // none if transparent
		ink                color.RGBA // of the selected word
	}{
		{"part of a word", `<p>Something else`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{181, 213, 255, 255}, color.RGBA{0, 0, 0, 255}},
		{"its own colours", `<p class=own>Something else`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{0, 64, 0, 128}, color.RGBA{255, 255, 255, 255}},
		{"a solid colour", `<p class=solid>Something else`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{0, 128, 0, 255}, color.RGBA{0, 0, 0, 255}},
		{"no background", `<p class=bare>Something else`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{}, color.RGBA{0, 0, 0, 255}},
		{"invalid colours", `<p class=bad>Something else`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{181, 213, 255, 255}, color.RGBA{0, 0, 0, 255}},
		{"back to the browser's", `<p class=back>Something else`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{181, 213, 255, 255}, color.RGBA{0, 0, 0, 255}},
		{"a visited link", `<p><a href="" style="color:#000;text-decoration:none">Something else</a>`, "2 6", []string{"So", "meth", "ing", "else"}, color.RGBA{0, 64, 0, 128}, color.RGBA{0, 0, 0, 255}},
		{"not to be selected", `<p style="user-select:none">Something else`, "2 6", []string{"Something", "else"}, color.RGBA{}, color.RGBA{0, 0, 0, 255}},
		{"out of range", `<p>Something else`, "2 600", []string{"Something", "else"}, color.RGBA{}, color.RGBA{0, 0, 0, 255}},
	} {
		words, end, colours, back := text(paintOf(tc.markup, tc.mark))
		_, plain, _, _ := text(paintOf(tc.markup, ""))
		if !slices.Equal(words, tc.words) || end != plain {
			t.Errorf("%s: words %q end at %d, not %d", tc.name, words, end, plain)
			continue
		}
		if tc.back == (color.RGBA{}) != (len(back) == 0) || len(back) > 0 && (len(back) != 1 || back[0].Colour != tc.back || back[0].Bounds.Dy() != 30) {
			t.Errorf("%s: backgrounds %+v", tc.name, back)
		}
		if colours[len(colours)/2-1] != tc.ink {
			t.Errorf("%s: colours %v", tc.name, colours)
		}
	}
	// A word isn't broken where the selection starts.
	words, _, _, _ := text(paintOf(`<p style="width:1px">Something`, "2 6"))
	tops := map[int]bool{}
	for _, c := range paintOf(`<p style="width:1px">Something`, "2 6").Commands {
		if c.Text != "" {
			tops[c.Bounds.Min.Y] = true
		}
	}
	if len(words) != 3 || len(tops) != 1 {
		t.Errorf("%q on %d lines", words, len(tops))
	}
}

func TestHighlightDecoration(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>div{container-type:size;width:200px;height:100px}::highlight(note){text-decoration:underline green;text-decoration-thickness:4cqh;text-underline-offset:2cqw}</style><div>notes</div>`))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Type == xhtml.TextNode && n.Data == "notes" {
			n.Attr = append(n.Attr, xhtml.Attribute{Key: state.HighlightMark, Val: `[{"Name":"note","From":1,"To":4}]`})
		}
	}
	list, err := (&layout.Prepared{Page: &page}).LayoutViewport(800, 600, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Commands {
		if c.Colour == (color.RGBA{G: 128, A: 255}) && c.Bounds.Dy() == 4 {
			return
		}
	}
	t.Fatal("missing 4px highlight underline")
}
