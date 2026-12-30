package blur

import (
	"context"
	"image"
	"math"
	"math/bits"
)

// Region makes a wide blur on a smaller copy, as it leaves no detail. The
// copy's pixels are at the same places on the page whichever part is painted.
// It may leave what is outside the area that shows as it was.
func Region(ctx context.Context, img *image.RGBA, shown image.Rectangle, sigma float64, origin image.Point) {
	n := CellSize(sigma)
	if n == 1 {
		RGBA(ctx, img, sigma)
		return
	}
	small := image.NewRGBA(Bounds(img.Rect.Add(origin), n))
	Shrink(small, img, n, origin)
	RGBA(ctx, small, sigma/float64(n))
	Enlarge(img, shown, small, n, origin)
}

// CellSize is how many pixels across become one before a blur.
func CellSize(sigma float64) int {
	n := 1
	for sigma/float64(n) >= 8 {
		n *= 2
	}
	return n
}

func Floor(v, n int) int { return int(math.Floor(float64(v) / float64(n))) }

// Bounds has room for a cell beyond each edge of an area of the page.
func Bounds(page image.Rectangle, n int) image.Rectangle {
	return image.Rect(Floor(page.Min.X, n)-1, Floor(page.Min.Y, n)-1, Floor(page.Max.X-1, n)+2, Floor(page.Max.Y-1, n)+2)
}

func row(img *image.RGBA, y int) []byte {
	start := (y - img.Rect.Min.Y) * img.Stride
	return img.Pix[start : start+4*img.Rect.Dx()]
}

// Shrink sets the rows of a small copy that a picture reaches.
func Shrink(small, img *image.RGBA, n int, origin image.Point) {
	page := img.Rect.Add(origin)
	sums := make([]int, 4*small.Rect.Dx())
	cells := make([]int, page.Dx())
	for i := range cells {
		cells[i] = Floor(page.Min.X+i, n)
	}
	for y := Floor(page.Min.Y, n); y*n < page.Max.Y; y++ {
		clear(sums)
		for from := max(y*n, page.Min.Y); from < min(y*n+n, page.Max.Y); from++ {
			for i, v := range row(img, from-origin.Y) {
				sums[4*(cells[i/4]-small.Rect.Min.X)+i%4] += int(v)
			}
		}
		out := row(small, y)
		for i, sum := range sums {
			out[i] = uint8((sum + n*n/2) / (n * n))
		}
	}
}

// Enlarge fills an area of a picture from a small copy.
func Enlarge(img *image.RGBA, shown image.Rectangle, small *image.RGBA, n int, origin image.Point) {
	if shown.Empty() {
		return
	}
	// Each pixel is between the middles of the four nearest cells.
	between := func(v int) (at, share int) {
		at = int(math.Floor(float64(2*v+1-n) / float64(2*n)))
		return at, 2*v + 1 - n - 2*n*at
	}
	mixed := make([]int, 4*small.Rect.Dx())
	shift := 2 * bits.Len(uint(n)) // 4*n*n
	for y := shown.Min.Y; y < shown.Max.Y; y++ {
		cy, fy := between(y + origin.Y)
		above, below := row(small, cy), row(small, cy+1)
		for i := range mixed {
			mixed[i] = int(above[i])*(2*n-fy) + int(below[i])*fy
		}
		out := img.Pix[img.PixOffset(shown.Min.X, y):img.PixOffset(shown.Max.X, y)]
		cx, fx := between(shown.Min.X + origin.X)
		k := 4 * (cx - small.Rect.Min.X)
		for i := 0; i < len(out); i += 4 {
			p, near := out[i:i+4:i+4], mixed[k:k+8:k+8]
			for ch := range p {
				p[ch] = uint8((near[ch]*(2*n-fx) + near[ch+4]*fx + 2*n*n) >> shift)
			}
			if fx += 2; fx >= 2*n {
				fx -= 2 * n
				k += 4
			}
		}
	}
}

// RGBA blurs each channel, with nothing beyond the edges.
func RGBA(ctx context.Context, img *image.RGBA, sigma float64) {
	k := Gaussian(sigma)
	plane := image.NewAlpha(img.Rect)
	scratch := make([]byte, len(plane.Pix))
	for ch := range 4 {
		if ctx.Err() != nil {
			return
		}
		for i := range plane.Pix {
			plane.Pix[i] = img.Pix[4*i+ch]
		}
		k.AlphaWithScratch(plane, scratch)
		for i, v := range plane.Pix {
			img.Pix[4*i+ch] = v
		}
	}
	for i := 0; i < len(img.Pix); i += 4 { // Rounding may differ.
		a := img.Pix[i+3]
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = min(a, img.Pix[i]), min(a, img.Pix[i+1]), min(a, img.Pix[i+2])
	}
}
