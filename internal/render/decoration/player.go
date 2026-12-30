package decoration

import (
	"image"
	"image/color"
	"sync"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var playerIcons = sync.OnceValue(func() map[string]image.Image {
	drawn := map[string]image.Image{}
	for name, body := range map[string]string{
		"play":   `<path fill="#fff" d="M8 5V19L19 12Z"/>`,
		"more":   `<path fill="#fff" d="M10 4H14V8H10ZM10 10H14V14H10ZM10 16H14V20H10Z"/>`,
		"full":   `<path fill="#fff" fill-opacity=".3" d="M5 5H10V7H7V10H5ZM14 5H19V10H17V7H14ZM5 14H7V17H10V19H5ZM17 14H19V19H14V17H17Z"/>`,
		"volume": `<path fill="#fff" fill-opacity=".3" d="M3 9V15H7L12 20V4L7 9ZM14 8C17 9.500 17 14.500 14 16ZM14 3.200C23.500 5.500 23.500 18.500 14 20.800V18.700C21 16.500 21 7.500 14 5.300Z"/>`,
	} {
		budget := 1 << 16
		drawn[name] = svg.DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`+body+`</svg>`), &budget, budget)
	}
	return drawn
})

// PlayerShade is how far up from the bottom of a video its controls reach.
const PlayerShade = 106

// Player returns the commands that paint the controls of a video over its
// picture, if it asks for them or no script could supply others. They are placed
// as Chrome places them. Nothing plays, so they are always those of a video at
// its start.
func Player(n *html.Node, c *styles.Computed, box image.Rectangle, clip *paint.ImageClip, scripted bool) []paint.Command {
	if _, ok := state.Attr(n, "controls"); n.DataAtom != atom.Video || !ok && scripted || box.Dx() < 48 || box.Dy() < 60 {
		return nil
	}
	shade := box
	shade.Min.Y = max(box.Min.Y, box.Max.Y-PlayerShade)
	dark := &paint.Gradient{Kind: paint.Linear, Y: 1}
	for _, s := range []struct {
		up    float64 // from the bottom
		alpha uint8
	}{{PlayerShade, 0}, {92, 20}, {80, 47}, {68, 86}, {56, 131}, {38, 196}, {26, 230}, {14, 249}, {0, 255}} {
		dark.Stops = append(dark.Stops, paint.ColourStop{Position: 1, Pixels: -s.up, Colour: color.RGBA{A: s.alpha}})
	}
	cmd := paint.Command{Node: n, Bounds: shade, Gradient: dark.Resolve(float64(shade.Dx()), float64(shade.Dy()))}
	if clip != nil {
		moved := *clip
		moved.Bounds = moved.Bounds.Sub(shade.Min)
		cmd.ImageClip = &moved
	}
	out := []paint.Command{cmd}
	middle := box.Max.Y - 48
	icon := func(name string, x int) {
		img := playerIcons()[name]
		out = append(out, paint.Command{Node: n, Bounds: image.Rect(x-10, middle-10, x+10, middle+10), Image: img})
	}
	icon("more", box.Max.X-24)
	if box.Dx() >= 140 {
		icon("play", box.Min.X+24)
		style := c.Style
		style.Size, style.LetterSpacing, style.WordSpacing, style.Bold, style.Italic = 14, 0, 0, false, false
		out = append(out, paint.Command{
			Node: n, Text: "0:00", Style: &style, Colour: color.RGBA{255, 255, 255, 255},
			Bounds: image.Rect(box.Min.X+48, middle-10, box.Min.X+80, middle+10), Dot: fixed.P(box.Min.X+48, middle+5),
		})
		for i, name := range []string{"full", "volume"} {
			if x := box.Max.X - 72 - 48*i; x-10 >= box.Min.X+88 {
				icon(name, x)
			}
		}
	}
	bar := image.Rect(box.Min.X+16, box.Max.Y-24, box.Max.X-16, box.Max.Y-20)
	round := image.Pt(2, 2)
	return append(out, paint.Command{Node: n, Bounds: bar, Colour: color.RGBA{77, 77, 77, 77}, Box: &paint.Box{Corners: [4]image.Point{round, round, round, round}}})
}
