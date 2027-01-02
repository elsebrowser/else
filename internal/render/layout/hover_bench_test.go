package layout

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/raster"
)

// hoverRows is a long list whose rows change colour under the pointer.
func hoverRows(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `<div class=r><i></i>File number %d<span>%d KB</span></div>`, i, i*7%9000)
	}
	return b.String()
}

const hoverRowsCSS = `body{margin:0}.r{display:flex;align-items:center;gap:10px;height:40px;padding:0 14px}.r:hover{background:#f0cfbc}.r i{width:18px;height:18px;border-radius:4px;background:#9a3324}.r span{margin-left:auto;color:#705149}`

// Hovering over a row should cost about the same however many there are.
func BenchmarkHoverRow(b *testing.B) {
	for _, rows := range []int{50, 1000, 10000} {
		b.Run(fmt.Sprint(rows), func(b *testing.B) {
			p := movingPrepared(b, hoverRowsCSS, hoverRows(rows))
			p.Scripted = true
			list, err := p.LayoutViewport(400, 300, 1)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			i := 0
			hover := func(changed int) {
				i++
				at := image.Pt(100, 20+40*(i%7))
				next, err := p.Advance(float64(i), p.Point(list, Pointer{Page: at, Fixed: at}), 400, 300, 1)
				if err != nil || next == nil {
					b.Fatal("no frame", err)
				}
				if got := raster.Changed(list, next); len(got) != changed {
					b.Fatalf("changed %v, want %d areas", got, changed)
				}
				list = next
			}
			hover(1)
			for b.Loop() {
				hover(2)
			}
		})
	}
}
