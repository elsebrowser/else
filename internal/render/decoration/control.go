package decoration

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/net/html"
)

// MenuArrow returns the commands that paint the arrow of a closed menu, given
// the content box of the menu and how far it is magnified. One too narrow for
// the arrow has none.
func MenuArrow(n *html.Node, colour color.RGBA, box image.Rectangle, zoom float64) []paint.Command {
	scaled := func(x float64) int { return int(math.Round(x * zoom)) }
	if box.Dx() < scaled(16) {
		return nil
	}
	budget := 1 << 16
	img := svg.DecodeImage(fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 6"><path d="M.7 .7L5 5L9.3 .7" fill="none" stroke="#%02x%02x%02x" stroke-opacity="%.3f" stroke-width="1.8"/></svg>`,
		colour.R, colour.G, colour.B, float64(colour.A)/255), &budget, budget)
	if img == nil {
		return nil
	}
	at := image.Pt(box.Max.X-scaled(11), box.Min.Y+box.Dy()/2-scaled(3))
	return []paint.Command{{Bounds: image.Rectangle{Min: at, Max: at.Add(image.Pt(scaled(10), scaled(6)))}, Node: n, Image: img}}
}

// The marks are drawings so that they stay sharp at any zoom.
var marks = sync.OnceValue(func() map[string]image.Image {
	drawn := map[string]image.Image{}
	for name, body := range map[string]string{
		"checkbox":              `<rect x=".5" y=".5" width="12" height="12" rx="2" fill="#fff" stroke="#767676"/>`,
		"checkbox checked":      `<rect width="13" height="13" rx="2.5" fill="#0075ff"/><path d="M2.8 6.8L5.3 9.3L10.2 3.8" fill="none" stroke="#fff" stroke-width="1.8"/>`,
		"radio":                 `<circle cx="6.5" cy="6.5" r="6" fill="#fff" stroke="#767676"/>`,
		"radio checked":         `<circle cx="6.5" cy="6.5" r="6" fill="#fff" stroke="#0075ff"/><circle cx="6.5" cy="6.5" r="4" fill="#0075ff"/>`,
		"dark checkbox":         `<rect x=".5" y=".5" width="12" height="12" rx="2" fill="#3b3b3b" stroke="#858585"/>`,
		"dark checkbox checked": `<rect width="13" height="13" rx="2.5" fill="#99c8ff"/><path d="M2.8 6.8L5.3 9.3L10.2 3.8" fill="none" stroke="#3b3b3b" stroke-width="1.8"/>`,
		"dark radio":            `<circle cx="6.5" cy="6.5" r="6" fill="#3b3b3b" stroke="#858585"/>`,
		"dark radio checked":    `<circle cx="6.5" cy="6.5" r="6" fill="#3b3b3b" stroke="#99c8ff"/><circle cx="6.5" cy="6.5" r="4" fill="#99c8ff"/>`,
	} {
		budget := 1 << 16
		drawn[name] = svg.DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 13 13">`+body+`</svg>`), &budget, budget)
	}
	return drawn
})

// Mark returns a drawing of a checkbox or a radio button, for a light or a dark
// colour scheme, or nil for any other kind of input.
func Mark(kind string, checked, dark bool) image.Image {
	if dark {
		kind = "dark " + kind
	}
	if checked {
		kind += " checked"
	}
	return marks()[kind]
}
