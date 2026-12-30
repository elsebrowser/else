// Package background resolves CSS images, gradients and mask layers.
// Longhand lists cycle independently when a layer is read.
package background

import (
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

type ImageMix struct {
	Sources []ImageSource
	Weights []float64
}

type LayerImage struct {
	Mix *ImageMix
	ImageSource
	Gradient *paint.Gradient
	Density  float64 // how many of its pixels to one of the page's, or 0 for 1
}
type LayerSize struct {
	Width, Height value.Length
	Mode          string
}

// Keep longhand lists independent until the final image count is known.
// A shorter list cycles, including over explicit "none" layers.
type Backgrounds struct {
	Zoom           float64 // of pictures with a size of their own, or 0 for none
	Fixed          []bool
	Images         []LayerImage
	Positions      []value.Position
	Logical        [2]int8 // standalone axis keywords: -1 for start, 1 for end
	Sizes          []LayerSize
	Repeats        [][2]bool
	Fits           [][2]string // "space" or "round" for each axis that repeats so
	Origins, Clips []string
}
type Layer struct {
	Zoom  float64
	Fixed bool
	LayerImage
	Position     value.Position
	Size         LayerSize
	Repeat       [2]bool
	Fit          [2]string // "space" or "round"
	Origin, Clip string
}

func cycle[T any](list []T, i int, initial T) T {
	if len(list) == 0 {
		return initial
	}
	return list[i%len(list)]
}
func (b Backgrounds) Layer(i int) Layer {
	return Layer{
		Zoom:       b.Zoom,
		LayerImage: b.Images[i], Fixed: cycle(b.Fixed, i, false),
		Position: cycle(b.Positions, i, value.Position{}),
		Size:     cycle(b.Sizes, i, LayerSize{}),
		Repeat:   cycle(b.Repeats, i, [2]bool{true, true}),
		Fit:      cycle(b.Fits, i, [2]string{}),
		Origin:   cycle(b.Origins, i, "padding-box"),
		Clip:     cycle(b.Clips, i, "border-box"),
	}
}

// ColourClip returns the box that the colour covers, which is that of the
// last layer.
func (b Backgrounds) ColourClip() string {
	return cycle(b.Clips, max(0, len(b.Images)-1), "border-box")
}

// OnText reports whether the background colour, which goes with the last layer,
// shows only through the text.
func (b Backgrounds) OnText() bool {
	return cycle(b.Clips, max(0, len(b.Images)-1), "") == "text"
}

// Mask is the images that an element and its contents show through. They are
// placed as backgrounds are.
type Mask struct {
	Backgrounds
	Modes      []string
	Composites []string // how each is combined with those after it
}

// Unclipped reports whether some layer goes on past the box.
func (m Mask) Unclipped() bool { return slices.Contains(m.Clips, "no-clip") }

func (m Mask) Mode(i int) string { return cycle(m.Modes, i, "match-source") }

// Luminance reports whether this image masks by brightness times alpha.
func (m Mask) Luminance(i int) bool {
	return m.Mode(i) == "luminance"
}

func (m Mask) Layer(i int) (Layer, string) {
	return m.Backgrounds.Layer(i), cycle(m.Composites, i, "add")
}

// OnView reports whether every image is placed in the view of a drawing, and
// clipped to that.
func (m Mask) OnView() bool {
	other := func(box string) bool { return box != "view-box" }
	return len(m.Origins) > 0 && len(m.Clips) > 0 && !slices.ContainsFunc(m.Origins, other) && !slices.ContainsFunc(m.Clips, other)
}

// OnShape gives the mask with the names of the boxes of a shape for those that
// only a box on a page has.
func (m Mask) OnShape() *Mask {
	named := func(boxes []string) []string {
		out := slices.Clone(boxes)
		for i, box := range out {
			switch box {
			case "padding-box", "content-box":
				out[i] = "fill-box"
			}
		}
		return out
	}
	m.Origins, m.Clips = named(m.Origins), named(m.Clips)
	return &m
}

// ImageText is the list of images as a script reads it, or empty when one is
// a gradient or a relative address, which are not kept as written.
func (b Backgrounds) ImageText() string {
	var out []string
	for _, image := range b.Images {
		switch {
		case image.Gradient != nil || image.Mix != nil:
			return ""
		case image.Src == "":
			out = append(out, "none")
		default:
			if u, err := url.Parse(image.Src); err != nil || !u.IsAbs() {
				return ""
			}
			out = append(out, "url("+syntax.StringText(image.Src)+")")
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

func (b *Backgrounds) SetAxis(axis int, offsets []value.Length) {
	old := b.Positions
	origin := value.Position{{Set: true, Percent: true}, {Set: true, Percent: true}}
	b.Positions = make([]value.Position, max(len(old), len(offsets)))
	for i := range b.Positions {
		b.Positions[i] = cycle(old, i, origin)
		b.Positions[i][axis] = offsets[i%len(offsets)]
	}
}
