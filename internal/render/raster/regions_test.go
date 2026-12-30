package raster_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func articleList(t testing.TB, count int, zoom float64) *paint.List {
	t.Helper()
	const section = `<section><b>Reading a long document.</b> This paragraph includes a <a href="/more">link to another article</a> and
 <i>italic text</i> to exercise overhangs. When the page scrolls past the edge of a tile, the next line should continue without seams.
 <code>example()</code> is set in a different face.</section>`
	page, err := html.ParseAt([]byte(`<style>body{margin:0;background:white}section{display:block;margin:12px 20px;padding:12px;font-size:17px;background:#f8fafb;border-radius:6px;box-shadow:2px 5px 4px #5558}</style>`+strings.Repeat(section, count)), nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := (&layout.Prepared{Page: &page}).LayoutZoom(1024, zoom)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func regions(bounds image.Rectangle, scroll bool, tile int) []image.Rectangle {
	var result []image.Rectangle
	width, height, step := tile, tile, tile
	if scroll {
		width, height, step = bounds.Dx(), 1536, 768
	}
	for y := 0; y < bounds.Max.Y; y += step {
		for x := 0; x < bounds.Max.X; x += width {
			result = append(result, image.Rect(x, y, x+width, y+height).Intersect(bounds))
		}
		if y+height >= bounds.Max.Y {
			break
		}
	}
	return result
}

// One operation sweeps the entire document. Layout is outside the timer.
func BenchmarkArticlePaint(b *testing.B) {
	list := articleList(b, 90, 1)
	for _, mode := range []string{"tiles", "tiles256", "scroll"} {
		for _, scale := range []int{1, 2} {
			b.Run(fmt.Sprintf("%s/%dx", mode, scale), func(b *testing.B) {
				side := 512
				if mode == "tiles256" {
					side = 256
				}
				rects := regions(list.Bounds, mode == "scroll", side)
				var painter raster.Painter
				defer painter.Close()
				paintRegion := painter.Paint
				if mode == "scroll" {
					paintRegion = painter.Frame
				}
				b.ReportAllocs()
				for b.Loop() {
					for _, r := range rects {
						if _, err := paintRegion(list, r, scale); err != nil {
							b.Fatal(err)
						}
					}
				}
				b.ReportMetric(float64(len(rects)), "regions/op")
			})
		}
	}
}

func TestArticleRegions(t *testing.T) {
	var painter raster.Painter
	defer painter.Close()
	for _, zoom := range []float64{1, 1.25} {
		list := articleList(t, 16, zoom)
		for _, scale := range []int{1, 2} {
			full, err := raster.Paint(list, list.Bounds, scale)
			if err != nil {
				t.Fatal(err)
			}
			tiles := append(regions(list.Bounds, false, 512), regions(list.Bounds, false, 256)...)
			for _, r := range append(tiles, image.Rect(53, 487, 853, 1089)) {
				tile, err := painter.Paint(list, r, scale)
				if err != nil {
					t.Fatal(err)
				}
				pixel := func(v int) int { return int(math.Round(float64(v) * zoom * float64(scale))) }
				for y := range tile.Image.Bounds().Dy() {
					i := full.Image.PixOffset(pixel(r.Min.X), pixel(r.Min.Y)+y)
					row := tile.Image.Pix[y*tile.Image.Stride : (y+1)*tile.Image.Stride]
					if !bytes.Equal(row, full.Image.Pix[i:i+len(row)]) {
						t.Fatalf("zoom %g scale %d region %v row %d differs", zoom, scale, r, y)
					}
				}
			}
		}
	}
}

func TestFrameReuse(t *testing.T) {
	var painter raster.Painter
	defer painter.Close()
	for _, zoom := range []float64{1.25, 0.75} {
		list := articleList(t, 16, zoom)
		// Replay all transitions, but paint each reference once. Only the
		// 1x images are needed again after a scale change.
		single := make(map[image.Rectangle][]byte)
		for _, scale := range []int{1, 2, 1} {
			var previous image.Rectangle
			var want []byte
			for _, r := range []image.Rectangle{
				image.Rect(0, 0, 1024, 541), image.Rect(0, 375, 1024, 917),
				image.Rect(0, 375, 1024, 917), image.Rect(0, 193, 1024, 722),
				image.Rect(0, 91, 1024, 961), image.Rect(0, 800, 745, 971),
			} {
				got, err := painter.Frame(list, r, scale)
				if err != nil {
					t.Fatal(err)
				}
				if r != previous {
					if scale == 1 {
						want = single[r]
					} else {
						want = nil
					}
					if want == nil {
						ref, err := raster.Paint(list, r, scale)
						if err != nil {
							t.Fatal(err)
						}
						want = ref.Image.Pix
						if scale == 1 {
							single[r] = want
						}
					}
					previous = r
				}
				if !bytes.Equal(got.Image.Pix, want) {
					t.Fatalf("different frame at zoom %g scale %d %v", zoom, scale, r)
				}
			}
		}
	}
}

func TestBorrowedScrollFrame(t *testing.T) {
	list := &paint.List{Zoom: 1.25, Bounds: image.Rect(0, 0, 200, 900)}
	for y := 0; y < 850; y += 31 {
		list.Commands = append(list.Commands, paint.Command{Bounds: image.Rect(5, y, 180, y+19), Colour: color.RGBA{R: uint8(y % 120), A: 130}})
	}
	var painter raster.Painter
	defer painter.Close()
	var first *byte
	for _, y := range []int{0, 41, 20, 498, 407, 432, 0} {
		r := image.Rect(0, y, 200, y+160)
		got, err := painter.Frame(list, r, 2)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = &got.Image.Pix[0]
		}
		if first != &got.Image.Pix[0] {
			t.Fatal("same-size frame allocated again")
		}
		want, err := raster.Paint(list, r, 2)
		if err != nil || !bytes.Equal(got.Image.Pix, want.Image.Pix) {
			t.Fatalf("stale pixels at %d: %v", y, err)
		}
	}
	owned, err := painter.Paint(list, image.Rect(0, 0, 200, 160), 2)
	if err != nil || &owned.Image.Pix[0] == first {
		t.Fatal("owned tile shares scrolling buffer", err)
	}
}
