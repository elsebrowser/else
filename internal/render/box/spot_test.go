package box_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
)

func TestColumnSnapAreas(t *testing.T) {
	for direction, step := range map[string]int{"ltr": 200, "rtl": -200} {
		r, _ := lay(t, `<style>div {direction:`+direction+`; width:200px;height:100px;columns:200px;column-gap:0;column-fill:auto;overflow:auto;scroll-snap-type:x mandatory}
		div::column {scroll-snap-align:start} p {height:100px;margin:0}</style><div><p>A</p><p>B</p><p>C</p></div>`, 800)
		ports := r.Paint(nil).Snaps
		if len(ports) != 1 || len(ports[0].Areas) != 3 {
			t.Fatalf("%s: expected three snap areas in one port", direction)
		}
		for i, area := range ports[0].Areas {
			if area.Bounds.Min.X != step*i || area.Bounds.Dx() != 200 {
				t.Errorf("%s column %d: %v", direction, i, area.Bounds)
			}
		}
	}
}

func TestBottomToTopColumnSnapAreas(t *testing.T) {
	r, _ := lay(t, `<style>div {writing-mode:vertical-rl; direction:rtl; width:100px; height:200px; columns:200px; column-gap:0; column-fill:auto; overflow:auto; scroll-snap-type:y mandatory}
 div::column {scroll-snap-align:start} p {block-size:100px;margin:0}</style><div><p>A</p><p>B</p><p>C</p></div>`, 800)
	ports := r.Paint(nil).Snaps
	if len(ports) != 1 || len(ports[0].Areas) != 3 {
		t.Fatal("expected three vertical snap areas")
	}
	for i, area := range ports[0].Areas {
		if area.Bounds.Min.Y != -200*i || area.Bounds.Dy() != 200 {
			t.Errorf("column %d: %v", i, area.Bounds)
		}
	}
}

// What some elements hold is placed from a whole pixel, as Chrome does.
func TestSnappedContents(t *testing.T) {
	for style, top := range map[string]int{
		"":                                 1, // 0.6 and 0.6 of a pixel
		"contain:layout":                   1,
		"contain:paint":                    2,
		"contain:content":                  2,
		"content-visibility:auto":          2,
		"overflow:auto":                    1,
		"will-change:transform":            2,
		"will-change:opacity, scale":       2,
		"will-change:opacity":              1,
		"will-change:translate":            1,
		"transform:translateX(0)":          1,
		"transform:rotate(0) scale(1)":     1,
		"position:relative;contain:strict": 2,
	} {
		r, _ := lay(t, `<body style="margin:0"><div style="position:absolute;top:0.6px;width:40px;height:20px;`+style+
			`"><div id=in style="position:absolute;top:0.6px;width:40px;height:4px;background:red"></div></div>`, 600)
		var got []image.Rectangle
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Node == nil {
				continue
			}
			if id, _ := state.Attr(cmd.Node, "id"); id == "in" {
				got = append(got, cmd.Bounds)
			}
		}
		if len(got) != 1 || got[0].Min.Y != top {
			t.Errorf("%q paints %v, want its top at %d", style, got, top)
		}
	}
}
