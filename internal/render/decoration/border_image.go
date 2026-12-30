package decoration

import (
	"image"
	"math"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// BorderImageArea is where a border image is drawn: the border box and
// whatever the image reaches outside it.
func BorderImageArea(box Box, border *styles.BorderImage) image.Rectangle {
	area := box.Bounds
	var out [4]int
	for i := range out {
		out[i] = int(math.Round(min(border.Outset[i].Used(box.Border[i], 0), 1<<20)))
	}
	area.Min = area.Min.Sub(image.Pt(out[3], out[0]))
	area.Max = area.Max.Add(image.Pt(out[1], out[2]))
	return area
}

// span is part of an axis.
type span struct{ from, to int }

func (s span) len() int { return max(0, s.to-s.from) }

// maxBorderTiles bounds the pieces of one border image. A piece that would need
// more of them is stretched.
const maxBorderTiles = 4096

// BorderSlices draws the pieces of a picture along the edges of an area. The
// corners stretch to the widths of the image's sides. What is between them is
// stretched or repeated.
func BorderSlices(n *html.Node, box Box, area image.Rectangle, im image.Image, border *styles.BorderImage, pixelated bool) (out []paint.Command) {
	src := im.Bounds()
	if src.Empty() || area.Empty() {
		return nil
	}
	var cut, wide [4]float64 // the slices of the picture, and how wide they are drawn
	for i := range cut {
		picture, base := float64(src.Dy()), float64(area.Dy())
		if i%2 == 1 {
			picture, base = float64(src.Dx()), float64(area.Dx())
		}
		cut[i] = math.Round(min(border.Slice[i].Evaluate(picture), picture))
		wide[i] = border.Width[i].Used(box.Border[i], base)
		if border.Width[i].Auto {
			wide[i] = cut[i]
		}
	}
	// Sides that would overlap are all made smaller alike.
	fit := 1.0
	if both := wide[1] + wide[3]; both > 0 {
		fit = min(fit, float64(area.Dx())/both)
	}
	if both := wide[0] + wide[2]; both > 0 {
		fit = min(fit, float64(area.Dy())/both)
	}
	var drawn [4]int
	for i := range wide {
		drawn[i] = int(math.Round(wide[i] * fit))
	}
	sx := [3]span{{src.Min.X, src.Min.X + int(cut[3])}, {src.Min.X + int(cut[3]), src.Max.X - int(cut[1])}, {src.Max.X - int(cut[1]), src.Max.X}}
	sy := [3]span{{src.Min.Y, src.Min.Y + int(cut[0])}, {src.Min.Y + int(cut[0]), src.Max.Y - int(cut[2])}, {src.Max.Y - int(cut[2]), src.Max.Y}}
	dx := [3]span{{area.Min.X, area.Min.X + drawn[3]}, {area.Min.X + drawn[3], area.Max.X - drawn[1]}, {area.Max.X - drawn[1], area.Max.X}}
	dy := [3]span{{area.Min.Y, area.Min.Y + drawn[0]}, {area.Min.Y + drawn[0], area.Max.Y - drawn[2]}, {area.Max.Y - drawn[2], area.Max.Y}}
	// scale is how much a side is enlarged, which what is beside it follows.
	// The middle follows the first of its sides that there is.
	scale := func(sides ...int) float64 {
		for _, i := range sides {
			if cut[i] > 0 && drawn[i] > 0 {
				return float64(drawn[i]) / cut[i]
			}
		}
		return 1
	}
	for i := range 3 {
		for j := range 3 {
			from := image.Rect(sx[i].from, sy[j].from, sx[i].from+sx[i].len(), sy[j].from+sy[j].len())
			to := image.Rect(dx[i].from, dy[j].from, dx[i].from+dx[i].len(), dy[j].from+dy[j].len())
			if from.Empty() || to.Empty() || i == 1 && j == 1 && !border.Fill {
				continue
			}
			across, down := []span{dx[i]}, []span{dy[j]}
			if i == 1 {
				sides := [3][]int{{0}, {0, 2}, {2}}[j]
				across = tiles(dx[i], float64(from.Dx())*scale(sides...), border.Repeat[0])
			}
			if j == 1 {
				sides := [3][]int{{3}, {3, 1}, {1}}[i]
				down = tiles(dy[j], float64(from.Dy())*scale(sides...), border.Repeat[1])
			}
			if len(across)*len(down) > maxBorderTiles {
				across, down = []span{dx[i]}, []span{dy[j]}
			}
			for _, y := range down {
				for _, x := range across {
					cmd := paint.Command{Node: n, Image: im, Source: &from, Bounds: image.Rect(x.from, y.from, x.to, y.to), Pixelated: pixelated}
					if cmd.Bounds.Empty() {
						continue
					}
					if !cmd.Bounds.In(to) {
						cmd.Clip = &to
					}
					out = append(out, cmd)
				}
			}
		}
	}
	return out
}

// tiles places copies of a piece along a side, as border-image-repeat says to.
func tiles(side span, size float64, repeat string) []span {
	length := float64(side.len())
	if repeat == "stretch" || size <= 0 || length/size > maxBorderTiles {
		return []span{side}
	}
	start, step, count := 0.0, size, 0
	switch repeat {
	case "round": // a whole number of them fill it
		count = int(max(1, math.Round(length/size)))
		size = length / float64(count)
		step = size
	case "space": // with the room left over around and between them
		if count = int(length / size); count == 0 {
			return nil
		}
		start = (length - float64(count)*size) / float64(count+1)
		step = size + start
	default: // from the middle, cut off at the ends
		before := math.Ceil((length - size) / 2 / size)
		start = (length-size)/2 - max(0, before)*size
		count = int(math.Ceil((length - start) / size))
	}
	list := make([]span, 0, count)
	for i := range count {
		at := float64(side.from) + start + float64(i)*step
		list = append(list, span{int(math.Round(at)), int(math.Round(at + size))})
	}
	return list
}
