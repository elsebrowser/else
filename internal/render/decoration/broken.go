package decoration

import (
	"fmt"
	"image"
	"image/color"
	"sync"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"golang.org/x/net/html"
)

func drawn(size int, body string) func() image.Image {
	return sync.OnceValue(func() image.Image {
		budget := 1 << 16
		return svg.DecodeImage(fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%[1]d">%s</svg>`, size, body), &budget, budget)
	})
}

// BrokenIcon is a torn picture, 16 pixels square, for one that did not load.
var BrokenIcon = drawn(16, `<path d="M.5 .5H11.5L15.5 4.5V9L9 15.5H.5Z" fill="#fff" stroke="#a9a9a9"/>`+
	`<path d="M2 2H11V5H14V8.5L8.5 14H2Z" fill="#c3d5f7"/>`+
	`<path d="M3.5 6.5A1.5 1.5 0 0 1 5 4.8A1.7 1.7 0 0 1 8 5.2A1 1 0 0 1 8 6.5Z" fill="#fff"/>`+
	`<path d="M2 14V12.5Q4.500 8.500 8 9.500L11 11.500L8.500 14Z" fill="#58a33e"/>`+
	`<path d="M11.500 .5V4.500H15.500" fill="#fff" stroke="#a9a9a9"/>`)

// resizeGrip has a light line under each dark one, to show on any background.
var resizeGrip = drawn(15, `<path d="M13 7L6 14M13 11L10 14" fill="none" stroke="#fff" stroke-width=".8" stroke-opacity=".6"/>`+
	`<path d="M13 6L6 13M13 10L10 13" fill="none" stroke="#000" stroke-width=".8" stroke-opacity=".7"/>`)

// ResizeGrip is the corner of a box with the resize property.
func ResizeGrip(n *html.Node, box image.Rectangle) paint.Command {
	img := resizeGrip()
	return paint.Command{Bounds: image.Rectangle{Min: box.Max.Sub(image.Pt(15, 15)), Max: box.Max}, Node: n, Image: img}
}

// BrokenPicture fills the space of a picture that did not load with a frame and the
// icon. As in Chrome, nothing shows in a very small one, such as a spacer.
func BrokenPicture(n *html.Node, box image.Rectangle) []paint.Command {
	if min(box.Dx(), box.Dy()) <= 8 {
		return nil
	}
	silver := color.RGBA{192, 192, 192, 255}
	icon, at := BrokenIcon(), box.Min.Add(image.Pt(2, 2))
	out := []paint.Command{{Bounds: image.Rectangle{Min: at, Max: at.Add(image.Pt(16, 16))}, Node: n, Image: icon}}
	for _, r := range []image.Rectangle{
		{Min: box.Min, Max: image.Pt(box.Max.X, box.Min.Y+1)}, {Min: image.Pt(box.Min.X, box.Max.Y-1), Max: box.Max},
		{Min: box.Min, Max: image.Pt(box.Min.X+1, box.Max.Y)}, {Min: image.Pt(box.Max.X-1, box.Min.Y), Max: box.Max},
	} {
		out = append(out, paint.Command{Bounds: r, Colour: silver, Node: n})
	}
	return out
}
