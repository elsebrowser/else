package layout

import (
	"image"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/document"
)

func TestPlainText(t *testing.T) {
	long := strings.Repeat("a line of text\n", 90000)
	for _, tc := range []struct {
		text   string
		height int
		last   string
		bounds image.Rectangle
	}{
		{"", 16, "", image.Rect(0, 0, 400, 16)},
		{"one\n", 34, "one", image.Rect(8, 8, 37, 26)},
		{"<b>\n\n  two", 70, "  two", image.Rect(8, 44, 56, 62)},
		// Taller than the widest box, which must not limit it.
		{long, 90000*18 + 16, "a line of text", image.Rect(8, 90000*18-10, 143, 90000*18+8)},
	} {
		page := &document.Page{Body: []document.Block{{Text: tc.text, Preformatted: true}}}
		p := &Prepared{Page: page}
		list, err := p.LayoutViewport(400, 300, 1)
		if err != nil {
			t.Fatal(err)
		}
		last := list.Commands[len(list.Commands)-1]
		if list.Bounds != image.Rect(0, 0, 400, tc.height) || last.Text != tc.last || last.Bounds != tc.bounds {
			t.Errorf("%.20q: page %v ends with %q at %v", tc.text, list.Bounds, last.Text, last.Bounds)
		}
		if page.DOM != nil {
			t.Error("plain text page was given a document")
		}
	}
}
