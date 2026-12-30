package layout_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/elsebrowser/else/internal/render/raster"
)

func TestCarouselClip(t *testing.T) {
	list := build(t, `<style>body{margin:0}section{position:relative;left:20px;width:90px;overflow:hidden}
 main{display:flex;width:160px}a{width:80px;height:40px;background:red}a.next{background:blue}</style>
 <section><main><a href="/first">First</a><a href="/second" class="next">Next</a></main></section>`, 240)
	if list.HitTest(image.Pt(101, 8)) == nil || list.HitTest(image.Pt(111, 8)) != nil {
		t.Fatal(list.Links)
	}
	for _, scale := range []int{1, 2} {
		for _, region := range []image.Rectangle{list.Bounds, image.Rect(95, 0, 145, 40)} {
			c, err := raster.Paint(list, region, scale)
			if err != nil {
				t.Fatal(err)
			}
			for y := range c.Image.Bounds().Dy() {
				for x := (110 - region.Min.X) * scale; x < c.Image.Bounds().Dx(); x++ {
					if c.Image.RGBAAt(x, y) != (color.RGBA{255, 255, 255, 255}) {
						t.Fatalf("overflow at %d,%d", x, y)
					}
				}
			}
			if c.Image.RGBAAt((109-region.Min.X)*scale, 32*scale).B != 255 || c.Image.RGBAAt((109-region.Min.X)*scale, 32*scale).R != 0 {
				t.Fatal("lost visible part of second slide")
			}
		}
	}
}

func TestNestedOverflow(t *testing.T) {
	list := build(t, `<body style="margin:0"><div style="overflow-x:hidden;width:70px"><div style="overflow:hidden;width:100px;height:30px;position:relative"><div style="width:150px;height:50px;background:red"></div><a href="/abs" style="position:absolute;left:65px;top:0">Link</a></div></div><div style="height:50px"></div>`, 180)
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if c.Image.RGBAAt(69, 29).G != 0 || c.Image.RGBAAt(70, 29).G != 255 || c.Image.RGBAAt(69, 30).G != 255 || list.HitTest(image.Pt(68, 5)) == nil || list.HitTest(image.Pt(71, 5)) != nil {
		t.Fatal(list.Links)
	}
}

func TestNoWrapAdjacentInlineBlocks(t *testing.T) {
	list := build(t, `<style>body{margin:0}nav{overflow-x:auto;white-space:nowrap}span{display:inline-block;white-space:normal;width:80px}</style><nav><span>First</span><span>Second</span></nav>`, 100)
	r := runs(list)
	if len(r) != 2 || r[0].Dot.Y != r[1].Dot.Y || r[1].Bounds.Min.X != 80 {
		t.Fatal(r)
	}
	for _, c := range list.Commands {
		if c.Scroller != nil && c.Scroller.Max.X > 0 {
			return
		}
	}
	t.Fatal("missing horizontal scroll range")
}

func TestMaxHeightClipsAndMinWins(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0;line-height:20px}main{max-height:10px;min-height:20px;overflow:hidden}div{margin-left:calc(10% - 25px)}</style><main>A<br><a href="/test">B</a></main><div>C</div>`, 200)
	if l.line("C").Min.Y != 20 || l.line("C").Min.X != -5 || l.HitTest(image.Pt(3, 25)) != nil {
		t.Fatal(l)
	}
}
