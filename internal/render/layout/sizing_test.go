package layout_test

import (
	"image"
	"testing"
)

func TestIntrinsicBlockSizes(t *testing.T) {
	l := place(t, `<!doctype html><style>body{margin:0}div{background:green}</style>
 <div style="width:min-content">word word</div>
 <div style="width:max-content">word word</div>
 <div style="width:fit-content">word word</div>
 <div style="width:clamp(40px,50%,80px);aspect-ratio:2/1"></div>`, 240)
	boxes := l.all("div")
	if len(boxes) != 4 {
		t.Fatal(l)
	}
	narrow, wide, fit, ratio := boxes[0].Bounds, boxes[1].Bounds, boxes[2].Bounds, boxes[3].Bounds
	if narrow.Dx() >= wide.Dx() || wide.Dx() != fit.Dx() || narrow.Dy() <= wide.Dy() || ratio.Dx() != 80 || ratio.Dy() != 40 {
		t.Fatal(l)
	}
}

func TestInheritedBoxSizing(t *testing.T) {
	l := place(t, `<!doctype html><style>html{box-sizing:border-box} *{box-sizing:inherit}
	body{margin:0} div{width:100%;padding:0 24px;background:green;display:flex;flex-direction:column}
	</style><main><div>Mobile hero</div></main>`, 390)
	if got := l.box("div").Bounds.Dx(); got != 390 {
		t.Fatalf("padded hero is %dpx wide", got)
	}
}

func TestFitContentMinimum(t *testing.T) {
	l := place(t, `<style>
	body { margin:0 }
	div { width:100%; max-width:32px; min-width:fit-content; background:green }
	span { display:block; width:80px; height:10px }
	</style><div><span></span></div><div style="min-width:0"><span></span></div>`, 390)
	boxes := l.all("div")
	if len(boxes) != 2 || boxes[0].Bounds.Dx() != 80 || boxes[1].Bounds.Dx() != 32 {
		t.Fatalf("expected content minimum then explicit override, got %v", l)
	}
}

func TestResponsiveSizes(t *testing.T) {
	const markup = `<style>:root{--pad:1rem}body{margin:0}main{width:80%}div{width:min(500px, calc(100% - var(--pad) * 2));margin:auto;padding:max(4px, 1vw) 0;font-size:clamp(14px, 3vw, 24px);background:red}</style><main><div>Text</div></main>`
	for _, tc := range []struct{ width, x, w, y, size int }{{320, 16, 224, 4, 14}, {600, 16, 448, 6, 18}, {1000, 150, 500, 10, 24}} {
		l := placeWithPaint(t, markup, tc.width)
		if l.line("Text").Min != image.Pt(tc.x, tc.y) || runs(l.List)[0].Style.Size != float64(tc.size) || l.box("div").Bounds.Dx() != tc.w {
			t.Fatal(tc, l)
		}
	}
}
