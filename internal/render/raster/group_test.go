package raster

import (
	"bytes"
	"image"
	"image/color"
	"runtime"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

func filled(g *paint.Group, r image.Rectangle, c color.RGBA) paint.Command {
	return paint.Command{Group: g, Bounds: r, Colour: c}
}

// What overlaps inside a group hides what is under it before the group fades.
func TestGroupsFadeAsOnePicture(t *testing.T) {
	red, blue, white := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 255, 255, 255}
	outer := &paint.Group{Alpha: .5}
	inner := &paint.Group{Alpha: .5, Parent: outer}
	list := &paint.List{Bounds: image.Rect(0, 0, 40, 10), Commands: []paint.Command{
		filled(nil, image.Rect(0, 0, 40, 10), white),
		filled(outer, image.Rect(0, 0, 20, 10), red),
		filled(outer, image.Rect(10, 0, 20, 10), blue),
		filled(inner, image.Rect(20, 0, 30, 10), red),
		filled(nil, image.Rect(35, 0, 40, 10), red),
	}}
	c, err := Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range map[int]color.RGBA{5: {255, 127, 127, 255}, 15: {127, 127, 255, 255}, 25: {255, 191, 191, 255}, 32: white, 37: red} {
		got := c.Image.RGBAAt(x, 5)
		for _, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B), int(got.A) - int(want.A)} {
			if d < -1 || d > 1 {
				t.Errorf("at %d: %v, want %v", x, got, want)
				break
			}
		}
	}
}

// A filter on a faded element sees what is behind it, and fades with it.
func TestGroupWithBackdrop(t *testing.T) {
	g := &paint.Group{Alpha: .5, Through: true}
	list := &paint.List{Bounds: image.Rect(0, 0, 20, 20), Commands: []paint.Command{
		filled(nil, image.Rect(0, 0, 20, 20), color.RGBA{100, 100, 100, 255}),
		{Group: g, Bounds: image.Rect(5, 5, 15, 15), Backdrop: &paint.Backdrop{Filters: []paint.Filter{brighter(2)}}},
	}}
	c, err := Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if in, out := c.Image.RGBAAt(10, 10), c.Image.RGBAAt(2, 2); in != (color.RGBA{150, 150, 150, 255}) || out != (color.RGBA{100, 100, 100, 255}) {
		t.Errorf("inside %v, outside %v", in, out)
	}
}

func TestGroupsAgreeAcrossTiles(t *testing.T) {
	outer := &paint.Group{Alpha: .7}
	inner := &paint.Group{Alpha: .3, Parent: outer}
	list := &paint.List{Bounds: image.Rect(0, 0, 60, 3000), Commands: []paint.Command{filled(nil, image.Rect(0, 0, 60, 3000), color.RGBA{255, 255, 255, 255})}}
	for y := 0; y < 2900; y += 30 {
		list.Commands = append(list.Commands,
			filled(outer, image.Rect(3, y, 40, y+50), color.RGBA{200, 0, 0, 255}),
			paint.Command{Group: inner, Bounds: image.Rect(10, y+5, 50, y+25), Colour: color.RGBA{0, 90, 0, 255}, Box: &paint.Box{Shadows: []paint.Shadow{{Blur: 4, Colour: color.RGBA{0, 0, 0, 255}}}}})
	}
	whole, err := Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	var p Painter
	defer p.Close()
	for y := 0; y < 3000; y += 250 {
		tile, err := p.Paint(list, image.Rect(0, y, 60, y+250), 1)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(tile.Image.Pix, whole.Image.Pix[y*whole.Image.Stride:(y+250)*whole.Image.Stride]) {
			t.Fatalf("tile at %d differs", y)
		}
	}
}

// Deeply nested groups on a large page can't take unlimited memory.
func TestGroupStorageIsLimited(t *testing.T) {
	r := image.Rect(0, 0, 4000, 4000)
	list := &paint.List{Bounds: r}
	var g *paint.Group
	for range 6 {
		g = &paint.Group{Alpha: .5, Parent: g}
	}
	list.Commands = []paint.Command{filled(g, r, color.RGBA{255, 0, 0, 255})}
	c, err := Paint(list, r, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Image.RGBAAt(9, 9).A; got < 60 || got > 68 {
		t.Errorf("two groups fit, so alpha should be about 64, not %d", got)
	}
}

// A group blends with what is under it, but only inside the group around it.
func TestGroupsBlend(t *testing.T) {
	yellow, blue := color.RGBA{255, 204, 0, 255}, color.RGBA{51, 204, 255, 255}
	outer := &paint.Group{Alpha: 1}
	list := &paint.List{Bounds: image.Rect(0, 0, 40, 10), Commands: []paint.Command{
		filled(nil, image.Rect(0, 0, 40, 10), yellow),
		filled(&paint.Group{Alpha: 1, Blend: "multiply"}, image.Rect(0, 0, 10, 10), blue),
		filled(&paint.Group{Alpha: 1, Blend: "multiply", Parent: outer}, image.Rect(10, 0, 20, 10), blue),
		filled(&paint.Group{Alpha: 1, Blend: "plus-lighter"}, image.Rect(20, 0, 30, 10), blue),
	}}
	c, err := Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range map[int]color.RGBA{5: {51, 163, 0, 255}, 15: blue, 25: {255, 255, 255, 255}, 35: yellow} {
		if got := c.Image.RGBAAt(x, 5); got != want {
			t.Errorf("at %d: %v, want %v", x, got, want)
		}
	}
}

// A tile of a large blurred and masked group agrees with the whole page, and
// painting more of them needs little more memory.
func TestBlurredGroupTiles(t *testing.T) {
	bounds := image.Rect(0, 0, 900, 900)
	fade := &paint.Gradient{Y: 1, Stops: []paint.ColourStop{{Colour: color.RGBA{A: 255}}, {Position: 1}}}
	masked := &paint.Group{Alpha: 1}
	blurred := &paint.Group{Alpha: 1, Parent: masked, Filters: []paint.Filter{{Blur: 24}}}
	list := &paint.List{Bounds: bounds, Commands: []paint.Command{
		filled(nil, bounds, color.RGBA{255, 255, 255, 255}),
		{Group: masked, Bounds: bounds, Mask: []paint.MaskLayer{{Content: paint.Command{Bounds: bounds, Gradient: fade}}}},
		filled(blurred, image.Rect(100, 90, 500, 800), color.RGBA{255, 0, 0, 255}),
		filled(blurred, image.Rect(400, 300, 850, 650), color.RGBA{0, 0, 255, 255}),
	}}
	whole, err := Paint(list, bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	var p Painter
	defer p.Close()
	paint := func() {
		for y := 0; y < 900; y += 300 {
			for x := 0; x < 900; x += 300 {
				area := image.Rect(x, y, x+300, y+300)
				tile, err := p.Paint(list, area, 1)
				if err != nil {
					t.Fatal(err)
				}
				for line := range 300 {
					if !bytes.Equal(row(tile.Image, tile.Image.Rect, line), row(whole.Image, area, y+line)) {
						t.Fatalf("tile %v differs in line %d", area, line)
					}
				}
			}
		}
	}
	paint()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	paint()
	runtime.ReadMemStats(&after)
	// The nine tiles themselves are 3 MB.
	if used := after.TotalAlloc - before.TotalAlloc; used > 6<<20 {
		t.Errorf("used %d MB", used>>20)
	}
}

// A wide blur is kept for the next frame, but only while what it is of stays the same.
func TestBlurKeptBetweenFrames(t *testing.T) {
	bounds := image.Rect(0, 0, 900, 900)
	frame := func(ink color.RGBA, alpha float64, dot int) *paint.List {
		blurred := &paint.Group{Alpha: alpha, Filters: []paint.Filter{{Blur: 24}}}
		return &paint.List{Bounds: bounds, Commands: []paint.Command{
			filled(nil, bounds, color.RGBA{255, 255, 255, 255}),
			filled(blurred, image.Rect(100, 90, 500, 800), ink),
			filled(nil, image.Rect(dot, 0, dot+10, 10), color.RGBA{A: 255}),
		}}
	}
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	var p Painter
	defer p.Close()
	for i, step := range []struct {
		list   *paint.List
		copies int
	}{{frame(red, 1, 0), 1}, {frame(red, 1, 20), 1}, {frame(red, .5, 20), 1}, {frame(blue, .5, 20), 2}, {frame(red, 1, 40), 2}} {
		got, err := p.Paint(step.list, bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		want, err := Paint(step.list, bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Image.Pix, want.Image.Pix) {
			t.Errorf("frame %d differs from one painted afresh", i)
		}
		if len(p.soft) != step.copies {
			t.Errorf("frame %d: %d copies, want %d", i, len(p.soft), step.copies)
		}
	}
}

func TestGroupRemainingPixels(t *testing.T) {
	b := image.Rect(0, 0, 4, 3)
	c := &Canvas{Image: image.NewRGBA(b)}
	group := &paint.Group{Alpha: 1}
	for _, left := range []int{0, 11, 12, 13} {
		used := maxGroupStorage - left
		g := groups{storage: used, bounds: map[*paint.Group]image.Rectangle{group: b}}
		over := g.enter(c, group, image.Point{}, 1)
		want := used
		if left >= 12 {
			want += 12
		}
		if (over != c) != (left >= 12) || g.storage != want {
			t.Fatalf("%d pixels left: separate layer %t, storage %d", left, over != c, g.storage)
		}
		g.leave()
		if g.storage != used {
			t.Errorf("storage after release = %d, want %d", g.storage, used)
		}
	}
}

func TestReusedLayerClearsPixels(t *testing.T) {
	var buf rgbaBuffer
	first := buf.surface(image.Rect(0, 0, 8, 8))
	start := &first.Pix[0]
	for i := range first.Pix {
		first.Pix[i] = 255
	}
	// Shrink and then expose the rest of the buffer again at a new origin.
	for _, area := range []image.Rectangle{image.Rect(1, 2, 4, 6), image.Rect(-2, -2, 6, 6)} {
		next := buf.surface(area)
		if next.Rect != area || len(next.Pix) != 4*area.Dx()*area.Dy() || &next.Pix[0] != start {
			t.Fatal("expected the same storage for", area)
		}
		if !bytes.Equal(next.Pix, image.NewRGBA(area).Pix) {
			t.Fatal("old pixels visible in", area)
		}
	}
}
