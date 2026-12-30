package decoration

import (
	"image"
	"image/color"
	"math"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
)

// areas are the boxes that background-origin and background-clip name, and the
// canvas when the background is to cover all of that instead.
type areas struct {
	border, padding, content, canvas, view image.Rectangle
	lost, lostContent                      [2]float64 // to rounding, from the left and top
}

func (b Box) areas() areas {
	a := areas{border: b.Bounds, padding: b.PaddingBox(), content: b.Content(), canvas: b.Canvas, view: b.View, lost: b.Lost}
	if b.Exact != [4]float64{} {
		a.lostContent = [2]float64{b.Exact[0] - float64(a.content.Min.X), b.Exact[1] - float64(a.content.Min.Y)}
	}
	return a
}

func (b areas) sub(p image.Point) areas {
	b.border, b.padding, b.content, b.canvas = b.border.Sub(p), b.padding.Sub(p), b.content.Sub(p), b.canvas.Sub(p)
	b.view = b.view.Sub(p)
	return b
}

func (b areas) get(name string) image.Rectangle {
	switch name {
	case "view-box":
		if !b.view.Empty() {
			return b.view
		}
		return b.border
	case "border-box", "stroke-box", "text", "border-area", "border-area text":
		return b.border
	case "no-clip":
		return Unbounded(b.border)
	case "content-box", "fill-box":
		return b.content
	}
	return b.padding
}

// Unbounded is an area around a box that anything it paints is in.
func Unbounded(r image.Rectangle) image.Rectangle { return r.Inset(-1 << 20) }

// place sizes, positions and repeats one background layer.
// It is sized and placed by one box's areas and shows in those of another.
func place(cmd *paint.Command, layer styles.BackgroundLayer, whole, boxes areas) {
	area, clip := whole.get(layer.Origin), boxes.get(layer.Clip)
	if !boxes.canvas.Empty() {
		clip = boxes.canvas
	}
	// The positioning area can be empty while an explicit size and
	// natural ratio produce a visible image inside a larger clip.
	if clip.Empty() {
		return
	}
	var own natural
	if cmd.Image != nil {
		if cmd.Image.Bounds().Empty() {
			return
		}
		density := layer.Density
		if _, drawn := cmd.Image.(*svg.Scalable); drawn {
			density = 0 // a drawing has no pixels to be dense
		}
		own = naturalSize(cmd.Image, Density(density, layer.Zoom))
	}
	exact := extent{float64(area.Dx()), float64(area.Dy())}
	switch w, h := layer.Size.Width, layer.Size.Height; {
	case w.Set || h.Set:
		var across, down float64
		if w.Set {
			across = w.CSSPixels(float64(area.Dx()))
		}
		if h.Set {
			down = h.CSSPixels(float64(area.Dy()))
		}
		if w.Set && across <= 0 || h.Set && down <= 0 {
			return
		}
		exact = own.size(across, down, area.Size())
	case layer.Size.Mode != "":
		exact = own.fit(layer.Size.Mode, area.Size())
	default:
		exact = own.fit("none", area.Size())
	}
	// An extreme intrinsic ratio can collapse a contained image to
	// zero at layout precision, before device-pixel snapping.
	if layer.Size.Mode == "contain" && (math.Round(exact.X*64) == 0 || math.Round(exact.Y*64) == 0) {
		return
	}
	if exact.X <= 0 || exact.Y <= 0 {
		return
	}
	// A positive tile still paints when it rounds below one device pixel.
	size := exact.round()
	size.X, size.Y = max(1, size.X), max(1, size.Y)
	// A round image is stretched or squeezed until a whole number fit, and
	// its other side keeps its shape if that has no size of its own.
	room := area.Size()
	before := size
	fitted := func(length, room int) int {
		return int(math.Round(float64(room) / max(1, math.Round(float64(room)/float64(length)))))
	}
	if layer.Fit[0] == "round" {
		size.X = max(1, fitted(size.X, room.X))
	}
	if layer.Fit[1] == "round" {
		size.Y = max(1, fitted(size.Y, room.Y))
	}
	if auto := !layer.Size.Width.Set && !layer.Size.Height.Set && layer.Size.Mode == ""; auto || layer.Size.Width.Set != layer.Size.Height.Set {
		if layer.Fit[0] == "round" && layer.Fit[1] != "round" && (auto || !layer.Size.Height.Set) {
			size.Y = max(1, int(math.Round(float64(before.Y)*float64(size.X)/float64(before.X))))
		} else if layer.Fit[1] == "round" && layer.Fit[0] != "round" && (auto || !layer.Size.Width.Set) {
			size.X = max(1, int(math.Round(float64(before.X)*float64(size.Y)/float64(before.Y))))
		}
	}
	if size != before {
		exact = extent{float64(size.X), float64(size.Y)}
	}
	if cmd.Gradient != nil {
		cmd.Gradient = cmd.Gradient.Resolve(float64(size.X), float64(size.Y))
	}
	origin := area.Min
	if pos := layer.Position; pos[0].Set {
		origin = origin.Add(image.Pt(pos.Offset(0, area.Dx()-size.X), pos.Offset(1, area.Dy()-size.Y)))
	}
	// Spaced images start at the edge with the room left over shared between
	// them. One alone is placed as if it did not repeat.
	var gap image.Point
	if n := room.X / size.X; layer.Fit[0] == "space" && n > 1 {
		origin.X, gap.X = area.Min.X, (room.X-n*size.X)/(n-1)
	} else if layer.Fit[0] == "space" {
		layer.Repeat[0] = false
	}
	if n := room.Y / size.Y; layer.Fit[1] == "space" && n > 1 {
		origin.Y, gap.Y = area.Min.Y, (room.Y-n*size.Y)/(n-1)
	} else if layer.Fit[1] == "space" {
		layer.Repeat[1] = false
	}
	// An image that isn't repeated moves from where its box is before rounding,
	// and only then to a whole pixel, unless it starts outside the box.
	for axis, at := range []*int{&origin.X, &origin.Y} {
		if layer.Repeat[axis] || !layer.Position[0].Set {
			continue
		}
		lost := whole.lost[axis]
		if layer.Origin == "content-box" {
			lost = whole.lostContent[axis]
		}
		start, space := area.Min.X, float64(room.X)-exact.X
		if axis == 1 {
			start, space = area.Min.Y, float64(room.Y)-exact.Y
		}
		by := layer.Position.Exact(axis, space)
		if by > 0 {
			by += lost
		}
		*at = start + int(math.Floor(by+0.5))
	}
	if drawing, ok := cmd.Image.(*svg.Scalable); ok {
		// A cover image can be thousands of pixels larger than its clip.
		// Preserve its viewport but rasterize only the visible part.
		tile := image.Rectangle{Min: origin, Max: origin.Add(size)}
		if (size.X > 4096 || size.Y > 4096) && (layer.Repeat == [2]bool{} || clip.In(tile)) && tile.Overlaps(clip) {
			visible := clip.Intersect(tile)
			if crop := drawing.FillRegion(size, visible.Sub(origin)); crop != nil {
				cmd.Image, cmd.Bounds, cmd.ImageSize = crop, visible, visible.Size()
				return
			}
		}
		cmd.Image = drawing.Fill(size)
	}
	cmd.ImageSize = size
	cmd.Bounds = image.Rectangle{Min: origin, Max: origin.Add(size)}
	repeat := layer.Repeat
	if cmd.Bounds.Min.X <= clip.Min.X && cmd.Bounds.Max.X >= clip.Max.X {
		repeat[0] = false
	}
	if cmd.Bounds.Min.Y <= clip.Min.Y && cmd.Bounds.Max.Y >= clip.Max.Y {
		repeat[1] = false
	}
	if repeat[0] {
		cmd.Bounds.Min.X, cmd.Bounds.Max.X = clip.Min.X, clip.Max.X
	}
	if repeat[1] {
		cmd.Bounds.Min.Y, cmd.Bounds.Max.Y = clip.Min.Y, clip.Max.Y
	}
	if repeat[0] || repeat[1] {
		cmd.Pattern = &paint.Pattern{Offset: origin.Sub(cmd.Bounds.Min), Repeat: repeat, Gap: gap}
	}
	if !cmd.Bounds.In(clip) {
		cmd.Clip = &clip
	}
}

// Sample premultiplied inputs lazily, avoiding a full-size intermediate
// bitmap for every animated cross-fade.
type blendedImage struct {
	images  []image.Image
	weights []float64
	size    image.Point
}

func (images Images) picture(layer styles.LayerImage) image.Image {
	if layer.Mix == nil {
		return images[layer.ImageSource]
	}
	b := &blendedImage{weights: layer.Mix.Weights}
	var w, h, sum float64
	for i, source := range layer.Mix.Sources {
		img := images[source]
		if img == nil || img.Bounds().Empty() {
			return nil
		}
		b.images = append(b.images, img)
		weight := b.weights[i]
		sum += weight
		w += weight * float64(img.Bounds().Dx())
		h += weight * float64(img.Bounds().Dy())
	}
	if sum == 0 {
		return nil
	}
	b.size = image.Pt(int(math.Round(w/sum)), int(math.Round(h/sum)))
	return b
}
func (b *blendedImage) Bounds() image.Rectangle { return image.Rectangle{Max: b.size} }
func (b *blendedImage) ColorModel() color.Model { return color.RGBAModel }
func (b *blendedImage) At(x, y int) color.Color {
	if !image.Pt(x, y).In(b.Bounds()) {
		return color.RGBA{}
	}
	var r, g, blue, a float64
	for i, img := range b.images {
		rect := img.Bounds()
		rr, gg, bb, aa := img.At(rect.Min.X+x*rect.Dx()/b.size.X, rect.Min.Y+y*rect.Dy()/b.size.Y).RGBA()
		scale := b.weights[i] / 257
		r += float64(rr) * scale
		g += float64(gg) * scale
		blue += float64(bb) * scale
		a += float64(aa) * scale
	}
	return color.RGBA{uint8(r + .5), uint8(g + .5), uint8(blue + .5), uint8(a + .5)}
}
