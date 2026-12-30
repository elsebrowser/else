package raster

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

// Two disjoint rectangles at one depth are intersected with a third
// at another. Start below the top of the first rectangle, as a tile can.
func TestInterleavedClipDepths(t *testing.T) {
	rect := func(depth int, x0, y0, x1, y1 float64) *paint.Command {
		line := [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
		return &paint.Command{Cut: &paint.Outline{Depth: depth, Lines: [][][2]float64{line}}}
	}
	commands := []*paint.Command{
		rect(2, 0, -5, 4, 1.5),
		rect(1, 1, 0, 3, 5),
		rect(2, 0, 2.25, 4, 4),
	}
	c := New(4, 5)
	c.Fill(c.Image.Rect, color.White)
	c.cut(commands, image.Point{}, 1, nil)
	for y, alpha := range []uint8{255, 128, 191, 255, 0} {
		for x := range 4 {
			want := alpha
			if x == 0 || x == 3 {
				want = 0
			}
			if got := c.Image.RGBAAt(x, y).A; got != want {
				t.Errorf("alpha at (%d,%d) = %d, want %d", x, y, got, want)
			}
		}
	}
}

// A long edge on the left and a segmented one on the right.
func BenchmarkTallClip(b *testing.B) {
	for _, h := range []int{256, 1024, 4096} {
		b.Run(fmt.Sprint(h), func(b *testing.B) {
			line := [][2]float64{{0, 0}}
			for y := 0; y <= h; y++ {
				line = append(line, [2]float64{float64(5 + y%2), float64(y)})
			}
			line = append(line, [2]float64{0, float64(h)})
			commands := []*paint.Command{{Cut: &paint.Outline{Lines: [][][2]float64{line}}}}
			c := New(8, h)
			for b.Loop() {
				c.cut(commands, image.Point{}, 1, nil)
			}
		})
	}
}
