package box

import (
	"image"
	"math"

	"github.com/elsebrowser/else/internal/render/raster"
)

// Limits on the work a shape from a picture can take, whatever size its box
// is. Past them only some of its pixels are looked at.
const (
	shapeRows    = 2048
	shapeColumns = 8192
)

// shapeRow is what one or more rows of pixels in a picture add to a shape.
type shapeRow struct{ x0, x1, y0, y1 float64 }

// pictured returns the rows of the picture that shape-outside gives a box,
// stretched to a content box of the given size, from the first to the last
// pixel in each that is more opaque than the threshold.
func (b *Box) pictured(w, h float64) []shapeRow {
	across, down := int(math.Ceil(w)), int(math.Ceil(h))
	if across <= 0 || down <= 0 {
		return nil
	}
	if b.shapeSize == (image.Point{X: across, Y: down}) {
		return b.shapeRows
	}
	b.shapeSize, b.shapeRows = image.Pt(across, down), nil
	img := b.shape
	if g := b.Style.ShapeImage.Gradient; g != nil {
		img = raster.Gradient(image.Rect(0, 0, across, down), g.Resolve(float64(across), float64(down)))
	}
	if img == nil || img.Bounds().Empty() {
		return nil
	}
	from := img.Bounds()
	limit := b.Style.ShapeThreshold
	stepX, stepY := (across-1)/shapeColumns+1, (down-1)/shapeRows+1
	solid := func(x, y int) bool {
		px := from.Min.X + min(from.Dx()-1, (2*x+1)*from.Dx()/(2*across))
		py := from.Min.Y + min(from.Dy()-1, (2*y+1)*from.Dy()/(2*down))
		_, _, _, a := img.At(px, py).RGBA()
		return float64(a>>8)/255 > limit
	}
	for y := 0; y < down; y += stepY {
		x0 := 0
		for x0 < across && !solid(x0, y) {
			x0 += stepX
		}
		if x0 >= across {
			continue
		}
		x1 := x0
		for x := x0 + (across-1-x0)/stepX*stepX; x > x0; x -= stepX {
			if solid(x, y) {
				x1 = x
				break
			}
		}
		row := shapeRow{float64(x0), min(w, float64(x1+stepX)), float64(y), min(h, float64(y+stepY))}
		if n := len(b.shapeRows); n > 0 {
			if last := &b.shapeRows[n-1]; last.x0 == row.x0 && last.x1 == row.x1 && last.y1 == row.y0 {
				last.y1 = row.y1
				continue
			}
		}
		b.shapeRows = append(b.shapeRows, row)
	}
	return b.shapeRows
}
