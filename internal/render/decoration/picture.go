package decoration

import (
	"cmp"
	"image"
	"math"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// EmptyVideo stands in for a video with no artwork loaded. Video is a
// replaced element even then, as its children are only for clients that do not
// understand it.
var EmptyVideo = &image.RGBA{Pix: []byte{51, 51, 51, 255}, Stride: 4, Rect: image.Rect(0, 0, 1, 1)}

var transparent = image.NewRGBA(image.Rect(0, 0, 1, 1))

// IsVideoPlaceholder identifies the visible box of a video without artwork.
func IsVideoPlaceholder(img image.Image) bool {
	return img == EmptyVideo || img == transparent
}

// VideoFrame supplies the display ratio. Its downscaled pixel dimensions
// are not the intrinsic size of the original movie.
type VideoFrame struct {
	image.Image
	Size image.Point // The movie's own size, or zero if it is not known.
}

// Picture returns the command that paints a replaced element's picture in its
// content box, or false if none of the picture is inside the box. The picture
// is nil for a video with no artwork. The exact edges of the box, from the left
// and the top, decide the size of the picture.
func Picture(n *html.Node, c *styles.Computed, img image.Image, density float64, box image.Rectangle, exact [4]float64) (paint.Command, bool) {
	placed := *c
	density = Density(density, c.Zoom)
	switch n.DataAtom {
	case atom.Svg:
		// The drawing places itself in the box.
		placed.ObjectFit, placed.ObjectPosition = "fill", styles.ObjectPosition{}
		if drawing, ok := img.(*svg.Scalable); ok {
			img = drawing.Fill(box.Size())
		}
	case atom.Video:
		if frame, ok := img.(*VideoFrame); ok {
			img = frame.Image
		} else if _, blank := img.(content.Blank); blank || img == nil || img == EmptyVideo {
			// Leave authored backgrounds and artwork beneath overlays visible.
			// Keep the image command so transforms and clips retain the box.
			img = EmptyVideo
			if c.Detached() || c.Background.A != 0 || len(c.Backgrounds.Images) != 0 {
				img = transparent
			}
			// The neutral frame fills the element regardless of poster fitting.
			placed.ObjectFit, placed.ObjectPosition = "fill", styles.ObjectPosition{}
		}
	}
	if _, blank := img.(content.Blank); blank {
		// As above, the command keeps the box.
		img = transparent
		placed.ObjectFit, placed.ObjectPosition = "fill", styles.ObjectPosition{}
	}
	if img == nil {
		return paint.Command{}, false
	}
	if n.DataAtom != atom.Svg && !IsVideoPlaceholder(img) {
		if whole, ok := viewed(box, c, img, density); ok {
			if drawing, ok := img.(*svg.Scalable); ok {
				img = drawing.Fill(whole.Size())
			}
			cmd := paint.Command{Bounds: whole, Node: n, Image: img, Pixelated: c.Pixelated}
			if !c.Spills {
				cmd.Clip = &box
			}
			return cmd, c.Spills || whole.Overlaps(box)
		}
	}
	if drawing, ok := img.(*svg.Scalable); ok && n.DataAtom != atom.Svg && !box.Empty() {
		size := naturalSize(img, density).fit(placed.ObjectFit, box.Size()).round()
		if size.X > 0 && size.Y > 0 && size.X <= 4096 && size.Y <= 4096 {
			// It is drawn at the size that it is shown, and what doesn't fit is
			// clipped.
			at := box.Min.Add(image.Pt(placed.ObjectPosition.Offset(0, box.Dx()-size.X), placed.ObjectPosition.Offset(1, box.Dy()-size.Y)))
			cmd := paint.Command{Bounds: image.Rectangle{Min: at, Max: at.Add(size)}, Node: n, Image: drawing.Fill(size)}
			if !c.Spills && !cmd.Bounds.In(box) {
				cmd.Clip = &box
			}
			return cmd, c.Spills || cmd.Bounds.Overlaps(box)
		}
	}
	dst, src := fit(box, exact, img.Bounds(), &placed, density)
	cmd := paint.Command{Bounds: dst, Node: n, Image: img, Pixelated: c.Pixelated}
	if src != img.Bounds() {
		cmd.Source = new(src)
	} else if !c.Spills && !dst.In(box) {
		cmd.Clip = &box
	}
	if size := [2]float64{exact[2] - exact[0], exact[3] - exact[1]}; n.DataAtom == atom.Svg && size != [2]float64{float64(box.Dx()), float64(box.Dy())} {
		cmd.Exact = new(size)
	}
	return cmd, !dst.Empty()
}

// Shown returns the part of a picture that object-view-box shows, in CSS
// pixels. It returns false for all of it, as of one with no size of its own.
func Shown(c *styles.Computed, img image.Image, density float64) ([4]float64, bool) {
	if c.ViewBox == nil {
		return [4]float64{}, false
	}
	own := naturalSize(img, density)
	return c.ViewArea(own.Width, own.Height)
}

// Fitted is where the whole of a picture goes for a box, by object-fit and
// object-position.
func Fitted(box image.Rectangle, c *styles.Computed, img image.Image) image.Rectangle {
	size := naturalSize(img, 0).fit(c.ObjectFit, box.Size()).round()
	at := box.Min.Add(image.Pt(c.ObjectPosition.Offset(0, box.Dx()-size.X), c.ObjectPosition.Offset(1, box.Dy()-size.Y)))
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

// viewed places a picture so that the part that object-view-box shows fits its
// box as a whole picture would. The rest of it shows where there is room.
func viewed(box image.Rectangle, c *styles.Computed, img image.Image, density float64) (image.Rectangle, bool) {
	area, ok := Shown(c, img, density)
	if !ok || box.Empty() {
		return box, false
	}
	own, w, h := naturalSize(img, density), area[2]-area[0], area[3]-area[1]
	size := natural{Width: w, Height: h, Ratio: w / h}.fit(c.ObjectFit, box.Size()).round()
	x, y := float64(size.X)/w, float64(size.Y)/h
	at := func(axis, space int, start, scale float64) int {
		return c.ObjectPosition.Offset(axis, space) - int(math.Round(start*scale))
	}
	whole := image.Pt(int(math.Round(own.Width*x)), int(math.Round(own.Height*y)))
	if whole.X <= 0 || whole.Y <= 0 || max(whole.X, whole.Y) > 1<<15 {
		return box, false
	}
	start := box.Min.Add(image.Pt(at(0, box.Dx()-size.X, area[0], x), at(1, box.Dy()-size.Y, area[1], y)))
	return image.Rectangle{Min: start, Max: start.Add(whole)}, true
}

// fit places a picture in its box by object-fit and object-position, and only
// then rounds its edges to whole pixels, as Chrome does. It clips the source
// where the box ends between two of its pixels. Otherwise the whole of it is
// placed, to be clipped, so that no part of it moves. So it is if the page lets
// the picture reach outside its box.
func fit(box image.Rectangle, exact [4]float64, src image.Rectangle, c *styles.Computed, density float64) (image.Rectangle, image.Rectangle) {
	fill := c.ObjectFit == "" || c.ObjectFit == "fill"
	if box.Empty() || fill && c.ObjectPosition.Exact(0, 0) == 0 && c.ObjectPosition.Exact(1, 0) == 0 {
		return box, src
	}
	sx, sy := (exact[2]-exact[0])/float64(src.Dx()), (exact[3]-exact[1])/float64(src.Dy())
	natural := 1.
	if density > 0 {
		natural = 1 / density
	}
	scale := min(sx, sy)
	switch c.ObjectFit {
	case "cover":
		scale = max(sx, sy)
	case "cover scale-down":
		scale = min(natural, max(sx, sy))
	case "scale-down":
		scale = min(natural, scale)
	case "none":
		scale = natural
	}
	scales := [2]float64{scale, scale}
	if fill {
		scales = [2]float64{sx, sy}
	}
	whole := c.Spills
	axis := func(k, least, most, n int) (int, int, int, int) {
		size := float64(n) * scales[k]
		begin := exact[k] + c.ObjectPosition.Exact(k, exact[k+2]-exact[k]-size)
		start := int(math.Round(begin))
		end := max(start+1, int(math.Round(begin+size)))
		if whole && end-start <= 1<<15 {
			return start, end, 0, n
		}
		lo, hi := max(least, start), min(most, end)
		if lo >= hi {
			return 0, 0, 0, 0
		}
		each := float64(n) / float64(end-start)
		first, last := float64(lo-start)*each, float64(hi-start)*each
		from := min(n-1, int(math.Round(first)))
		to := max(from+1, min(n, int(math.Round(last))))
		if max(math.Abs(first-float64(from)), math.Abs(last-float64(to))) > 1e-6 && end-start <= 1<<15 {
			whole = true
		}
		return lo, hi, from, to
	}
	x, x2, u, u2 := axis(0, box.Min.X, box.Max.X, src.Dx())
	y, y2, v, v2 := axis(1, box.Min.Y, box.Max.Y, src.Dy())
	if whole && !image.Rect(x, y, x2, y2).Empty() {
		x, x2, u, u2 = axis(0, box.Min.X, box.Max.X, src.Dx())
		y, y2, v, v2 = axis(1, box.Min.Y, box.Max.Y, src.Dy())
	}
	return image.Rect(x, y, x2, y2), image.Rect(u, v, u2, v2).Add(src.Min)
}

// natural is the size and ratio that a picture has of its own, or zeros.
type natural svg.Natural

// Density is the density of a picture that the zoom property makes larger.
// Either can be 0, for 1.
func Density(density, zoom float64) float64 {
	if zoom == 0 {
		return density
	}
	return cmp.Or(density, 1) / zoom
}

func naturalSize(img image.Image, density float64) natural {
	size := img.Bounds().Size()
	n := natural{Width: float64(size.X), Height: float64(size.Y), Ratio: float64(size.X) / float64(size.Y)}
	if drawing, ok := img.(*svg.Scalable); ok {
		n = natural(drawing.Natural)
	}
	if density > 0 {
		n.Width, n.Height = n.Width/density, n.Height/density
	}
	return n
}

// extent is a size before it is rounded.
type extent struct{ X, Y float64 }

func (e extent) round() image.Point {
	return image.Pt(int(math.Round(e.X)), int(math.Round(e.Y)))
}

// fit returns the size of a picture in an area for a value of object-fit.
func (n natural) fit(how string, area image.Point) extent {
	switch how {
	case "none":
		return n.size(0, 0, area)
	case "contain", "cover":
		return n.around(area, how == "cover")
	case "cover scale-down":
		size := n.size(0, 0, area)
		cover := n.around(area, true)
		if cover.X < size.X || cover.Y < size.Y {
			return cover
		}
		return size
	case "scale-down":
		if size := n.size(0, 0, area); size.round().X <= area.X && size.round().Y <= area.Y {
			return size
		}
		return n.around(area, false)
	}
	return extent{float64(area.X), float64(area.Y)}
}

// around returns the largest size that fits in an area, or the smallest that
// covers it.
func (n natural) around(area image.Point, cover bool) extent {
	if !(n.Ratio > 0) {
		return extent{float64(area.X), float64(area.Y)}
	}
	if (float64(area.X) < float64(area.Y)*n.Ratio) != cover {
		return extent{float64(area.X), float64(area.X) / n.Ratio}
	}
	return extent{float64(area.Y) * n.Ratio, float64(area.Y)}
}

// size fills in what is missing of a size, each side of which can be zero.
func (n natural) size(w, h float64, area image.Point) extent {
	if w == 0 && h == 0 {
		if n.Empty != [2]bool{} {
			return extent{}
		}
		if w, h = n.Width, n.Height; w == 0 && h == 0 {
			return n.around(area, false)
		}
	}
	switch {
	case w == 0 && n.Ratio > 0:
		w = h * n.Ratio
	case h == 0 && n.Ratio > 0:
		h = w / n.Ratio
	case w == 0:
		w = cmp.Or(n.Width, float64(area.X))
	case h == 0:
		h = cmp.Or(n.Height, float64(area.Y))
	}
	return extent{w, h}
}
