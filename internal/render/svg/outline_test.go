package svg

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/svg/pathdata"

	"golang.org/x/image/vector"
)

// dots is a wide drawing of many small paths, one for each column of dots.
func dots(columns int) []byte {
	var b bytes.Buffer
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="220" viewBox="0 0 1200 220">`)
	for i := range columns {
		fmt.Fprintf(&b, `<path fill="#f00" d="M%d 10h2v2h-2z M%[1]d 100h2v2h-2z"/>`, i*5)
	}
	b.WriteString(`</svg>`)
	return b.Bytes()
}

// Every small path is drawn, however large the canvas.
func TestManySmallPaths(t *testing.T) {
	budget := 1 << 24
	img := decode(dots(240), &budget, budget, 0, &Scalable{}, nil, nil)
	if img == nil {
		t.Fatal("not drawn")
	}
	for _, x := range []int{0, 600, 1195} {
		if got := img.RGBAAt(x, 100); got != (color.RGBA{R: 255, A: 255}) {
			t.Errorf("dot at %d: %v", x, got)
		}
	}
	if got := img.RGBAAt(1190, 50); got.A != 0 {
		t.Errorf("between dots: %v", got)
	}
}

// Drawing within the bounds of a path gives the pixels that drawing on the
// whole canvas does, also where the path leaves the canvas.
func TestOutlineArea(t *testing.T) {
	size := image.Pt(120, 90)
	shape := func(z pathdata.Sink, x, y float32) {
		z.MoveTo(x, y)
		z.LineTo(x+30.25, y+4.5)
		z.QuadTo(x+45, y+30, x+20.5, y+33)
		z.CubeTo(x+10, y+50, x-20, y+20, x+3, y+12.75)
		z.ClosePath()
	}
	for _, at := range [][2]float32{{40.5, 20.25}, {-12, 30}, {100, 70}, {50, -20}, {300, 300}} {
		want, got := image.NewRGBA(image.Rectangle{Max: size}), image.NewRGBA(image.Rectangle{Max: size})
		src := image.NewUniform(color.RGBA{10, 80, 40, 200})
		r := vector.NewRasterizer(size.X, size.Y)
		shape(r, at[0], at[1])
		r.Draw(want, want.Rect, src, image.Point{})
		var o outline
		shape(&o, at[0], at[1])
		o.draw(r, got, src, o.area(size))
		for i := range want.Pix {
			if d := int(want.Pix[i]) - int(got.Pix[i]); d < -1 || d > 1 {
				t.Fatalf("at %v: byte %d is %d, want %d", at, i, got.Pix[i], want.Pix[i])
			}
		}
	}
}

func BenchmarkManySmallPaths(b *testing.B) {
	data := dots(110)
	for b.Loop() {
		budget := 1 << 24
		if decode(data, &budget, budget, 0, &Scalable{}, nil, nil) == nil {
			b.Fatal("not drawn")
		}
	}
}
