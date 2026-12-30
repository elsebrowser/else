package svg

import (
	"image"
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/render/svg/pathdata"
)

// Sample four horizontal lines per pixel. Each crossing flips parity,
// independent of contour direction, including self-intersections.
const samples = 4

type parityPath struct {
	x, y, startX, startY float32
	rows                 [][]float32
	left, right          float32 // of the crossings
	top, bottom          int     // the rows that have any
	work                 *int
}

// area is the part of a picture that the path covers.
func (p *parityPath) area(size image.Point) image.Rectangle {
	if p.top == p.bottom {
		return image.Rectangle{}
	}
	left, right := min(max(p.left, 0), float32(size.X)), min(max(p.right, 0), float32(size.X))
	return image.Rect(int(left), p.top/samples, int(math.Ceil(float64(right))), (p.bottom+samples-1)/samples).Intersect(image.Rectangle{Max: size})
}

func (p *parityPath) MoveTo(x, y float32) { p.x, p.y, p.startX, p.startY = x, y, x, y }
func (p *parityPath) ClosePath()          { p.LineTo(p.startX, p.startY) }
func (p *parityPath) LineTo(x, y float32) {
	a, b := p.x, p.y
	p.x, p.y = x, y
	if b == y {
		return
	}
	row := func(v float32) int { return int(math.Ceil(float64(v)*samples - .5)) }
	lo, hi := max(0, row(min(b, y))), min(len(p.rows), row(max(b, y)))
	if hi <= lo || *p.work < 0 {
		return
	}
	// Charge for storing and sorting crossings as well as generating them.
	*p.work -= 16 * (hi - lo)
	if *p.work < 0 {
		return
	}
	if p.top == p.bottom {
		p.left, p.right, p.top, p.bottom = min(a, x), max(a, x), lo, hi
	}
	p.left, p.right = min(p.left, a, x), max(p.right, a, x)
	p.top, p.bottom = min(p.top, lo), max(p.bottom, hi)
	for i := lo; i < hi; i++ {
		u := ((float32(i)+.5)/samples - b) / (y - b)
		p.rows[i] = append(p.rows[i], a+u*(x-a))
	}
}
func (p *parityPath) QuadTo(a, b, x, y float32) {
	p.CubeTo((p.x+2*a)/3, (p.y+2*b)/3, (x+2*a)/3, (y+2*b)/3, x, y)
}
func (p *parityPath) CubeTo(a, b, c, d, x, y float32) {
	pathdata.Flatten(p.x, p.y, a, b, c, d, x, y, p.work, p.LineTo)
}

// mask is how much of each pixel of an area the path covers.
func (p *parityPath) mask(area image.Rectangle) *image.Alpha {
	m := image.NewAlpha(area)
	coverage := make([]float32, area.Dx())
	start, end := float32(area.Min.X), float32(area.Max.X)
	for i := area.Min.Y * samples; i < area.Max.Y*samples; i++ {
		row := p.rows[i]
		slices.Sort(row)
		for j := 1; j < len(row); j += 2 {
			a, b := max(start, row[j-1]), min(end, row[j])
			for x := int(a); float32(x) < b; x++ {
				coverage[x-area.Min.X] += min(b, float32(x+1)) - max(a, float32(x))
			}
		}
		if (i+1)%samples == 0 {
			for x, v := range coverage {
				m.Pix[(i/samples-area.Min.Y)*m.Stride+x] = uint8(min(255, v*255/samples+.5))
			}
			clear(coverage)
		}
	}
	return m
}
