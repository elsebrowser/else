package box_test

import (
	"image"
	"testing"
)

func TestZoom(t *testing.T) {
	const css = `<style>*{margin:0;padding:0} html{font:10px/20px serif}</style><body>`
	for name, tc := range map[string]struct {
		page string
		want image.Point
	}{
		"block":                {`<div style="zoom:2"><p id=x style="width:50px;height:10px;padding:5px">`, image.Pt(120, 40)},
		"nested":               {`<div style="zoom:2"><p id=x style="zoom:1.5;width:50px;height:10px">`, image.Pt(150, 30)},
		"share of what is not": {`<div style="width:200px"><p id=x style="zoom:2;width:50%;height:10px">`, image.Pt(100, 20)},
		"line":                 {`<div style="zoom:2;width:50px"><p id=x>a</p>`, image.Pt(100, 30)},
		"checkbox":             {`<input id=x type=checkbox style="zoom:2">`, image.Pt(26, 26)},
		"canvas":               {`<canvas id=x width=20 height=10 style="zoom:2"></canvas>`, image.Pt(40, 20)},
		"picture with no size": {`<canvas id=x style="zoom:0.5;display:block"></canvas>`, image.Pt(150, 75)},
		"drawing":              {`<svg id=x width=20 height=10 style="zoom:3"></svg>`, image.Pt(60, 30)},
		"thin border":          {`<p id=x style="zoom:.5;border:1px solid;width:10px;height:10px">`, image.Pt(7, 7)},
	} {
		t.Run(name, func(t *testing.T) {
			_, g := lay(t, css+tc.page, 800)
			if got := g["x"].Bounds.Size(); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
