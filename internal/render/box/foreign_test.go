package box_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
)

// The clip paths of a drawing clip the HTML in it.
func TestForeignObjectClip(t *testing.T) {
	for shape, want := range map[string]image.Rectangle{
		`<rect x="10" y="5" width="20" height="30"/>`: image.Rect(20, 10, 60, 70),
		`<circle cx="20" cy="20" r="10"/>`:            image.Rect(20, 20, 60, 60),
		`<polygon points="0,0 10,0 10,10"/>`:          image.Rect(0, 0, 20, 20),
		`<polygon points="0,0 10,10"/>`:               {},
	} {
		r, _ := lay(t, `<style>*{margin:0} svg{display:block}</style><body><svg width=200 height=100><clipPath id=c>`+shape+`</clipPath><g clip-path="url(#c)" transform="scale(2)"><foreignObject width=100 height=50><p id=x style="height:50px;background:red"></p></foreignObject></g></svg>`, 800)
		for _, b := range r.Paint(nil).Boxes {
			if id, _ := state.Attr(b.Node, "id"); id == "x" && (b.Clip == nil || *b.Clip != want && !(b.Clip.Empty() && want.Empty())) {
				t.Errorf("%s: clipped to %v, want %v", shape, b.Clip, want)
			}
		}
	}
}

// HTML in an inline SVG is laid out, and goes where the drawing puts it.
func TestForeignObject(t *testing.T) {
	const css = `<style>*{margin:0;padding:0} svg{display:block} p{height:10px}</style><body>`
	for _, tc := range []struct {
		name, svg string
		want      image.Rectangle
	}{
		{"zoomed viewport", `<svg style="zoom:200%" width=200 height=100><foreignObject x=5 y=10 width=50 height=40><p id=x></p></foreignObject></svg>`, image.Rect(10, 20, 110, 40)},
		{"at its own place", `<svg width=200 height=100><foreignObject x=20 y=30 width=50 height=40><p id=x></p></foreignObject></svg>`, image.Rect(20, 30, 70, 40)},
		{"a share of the drawing", `<svg width=200 height=100><foreignObject width="50%" height=40><p id=x></p></foreignObject></svg>`, image.Rect(0, 0, 100, 10)},
		{"in a group", `<svg width=200 height=100><g transform="translate(5 6)"><foreignObject width=50 height=40><p id=x></p></foreignObject></g></svg>`, image.Rect(5, 6, 55, 16)},
		{"no size", `<svg width=200 height=100><foreignObject><p id=x style="width:30px"></p></foreignObject></svg>`, image.Rect(0, 0, 30, 10)},
		{"positioned in it", `<svg width=200 height=100><foreignObject x=20 y=30 width=50 height=40><p id=x style="position:fixed;right:0;bottom:0;width:10px"></p></foreignObject></svg>`, image.Rect(60, 60, 70, 70)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, g := lay(t, css+tc.svg, 800)
			if got := g["x"].Bounds; got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
