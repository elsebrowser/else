package graphics

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/paint"
)

// Text in a drawing is clipped with the element that it is in.
func TestClipDrawnText(t *testing.T) {
	text := func(path string) (text paint.Command, cuts int) {
		page, err := html.Parse([]byte(`<!DOCTYPE html><style>body{margin:0}svg{display:block}</style><svg width=200 height=100><clipPath id=c>` + path + `</clipPath><g clip-path="url(#c)"><text y=20>x</text></g></svg>`))
		if err != nil {
			t.Fatal(err)
		}
		p, err := Prepare(t.Context(), client.New(), &page)
		if err != nil {
			t.Fatal(err)
		}
		list, err := p.LayoutViewport(400, 300, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range list.Commands {
			if cmd.Cut != nil {
				cuts++
			}
			if cmd.Text == "x" {
				text = cmd
			}
		}
		return text, cuts
	}
	if cmd, cuts := text(`<rect x="3" width="50" height="50"/>`); cmd.Clip == nil || *cmd.Clip != image.Rect(3, 0, 53, 50) || cuts != 0 {
		t.Error("clipped to", cmd.Clip, "with", cuts, "cuts")
	}
	if cmd, cuts := text(`<circle r="50"/>`); cmd.Group == nil || cuts != 1 {
		t.Error("in", cmd.Group, "with", cuts, "cuts")
	}
}
