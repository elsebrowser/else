package box_test

import (
	"image"
	"testing"
)

// Rules that web platform tests check, with the boxes the specifications ask for.
func TestSpecifiedBoxes(t *testing.T) {
	r := image.Rect
	for name, tc := range map[string]struct {
		markup string
		want   map[string]image.Rectangle
	}{
		"a height can be the width's content": {
			`<div style="width:300px"><div id=a style="width:min-content"><i style="display:block;width:70px;height:10px"></i></div><div id=b style="width:fit-content(50px)"><i style="display:block;width:20px;height:10px"></i></div><div id=c style="width:stretch;margin:0 10px;height:5px"></div></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 70, 10), "b": r(0, 10, 20, 20), "c": r(10, 20, 290, 25)}},
		"a limit can be the content": {
			`<div id=a style="width:200px;max-width:max-content;height:10px"><i style="display:block;width:60px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 60, 10)}},
		"a box with its own floats sits beside a float": {
			`<div style="width:200px"><i style="float:left;width:50px;height:40px"></i><div id=a style="overflow:hidden;height:10px"></div><div id=b style="overflow:hidden;width:160px;height:10px"></div></div>`,
			map[string]image.Rectangle{"a": r(50, 0, 200, 10), "b": r(0, 40, 160, 50)}},
		"align-content moves a block's content": {
			`<div style="height:100px;align-content:end"><i id=a style="display:block;height:20px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 80, 390, 100)}},
		"align-content leaves a ruby annotation alone": {
			`<div style="display:ruby-text;height:100px;align-content:end"><i id=a style="display:block;width:30px;height:20px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 30, 20)}},
		"justify-self places a block": {
			`<div style="width:200px"><div id=a style="justify-self:end;width:50px;height:10px"></div></div>`,
			map[string]image.Rectangle{"a": r(150, 0, 200, 10)}},
		"a positioned item starts at the end of a reversed line": {
			`<div style="display:flex;flex-direction:row-reverse;position:relative;width:100px;height:50px"><i id=a style="position:absolute;width:20px;height:10px"></i></div>`,
			map[string]image.Rectangle{"a": r(80, 0, 100, 10)}},
		"a picture's attributes are style": {
			`<div style="width:200px"><img id=a width="50%" height=30></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 100, 30)}},
		"a picture takes the size of the source chosen for it": {
			`<picture><source media="(min-width:5000px)" srcset="data:," width=9 height=9><source srcset="data:," width=50 height=20><img id=a style="display:block;width:100px;height:auto" width=25 height=25></picture>`,
			map[string]image.Rectangle{"a": r(0, 0, 100, 40)}},
		"wrap-reverse stacks lines upwards": {
			`<div style="display:flex;flex-wrap:wrap-reverse;width:100px;height:60px;align-content:flex-start"><i id=a style="width:80px;height:20px"></i><i id=b style="width:80px;height:20px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 40, 80, 60), "b": r(0, 20, 80, 40)}},
		"a column wraps at its height": {
			`<div style="display:flex;flex-flow:column wrap;width:100px;height:50px"><i id=a style="height:30px"></i><i id=b style="height:30px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 50, 30), "b": r(50, 0, 100, 30)}},
		"a basis of content ignores the width": {
			`<div style="display:flex;width:200px"><div id=a style="flex:0 0 content;width:100px"><div style="width:40px;height:10px"></div></div></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 40, 10)}},
		"an item keeps its content's height": {
			`<div style="display:flex;flex-direction:column;height:20px"><div id=a style="height:50px"><div style="height:30px"></div></div></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 390, 30)}},
		"a picture's limit scales both sides": {
			`<canvas id=a width=100 height=50 style="display:block;max-height:20px"></canvas>`,
			map[string]image.Rectangle{"a": r(0, 0, 40, 20)}},
		"a ratio carries a height limit across": {
			`<div style="width:200px"><div id=a style="aspect-ratio:1;max-height:50px"></div></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 50, 50)}},
		"fixed columns come from the first row": {
			`<table style="table-layout:fixed;width:200px;border-spacing:0"><tr><td id=a style="width:50px;padding:0">x<td id=b style="padding:0">x<tr><td><div style="width:120px">x</div><td>x</table>`,
			map[string]image.Rectangle{"a": r(0, 0, 50, 20), "b": r(50, 0, 200, 20)}},
		"an inline grid fits its tracks": {
			`<div id=a style="display:inline-grid;vertical-align:top;grid-template-columns:30px 40px"><i style="height:10px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 70, 10)}},
		"rows repeat to fill a height": {
			`<div style="display:grid;height:100px;grid-template-rows:repeat(auto-fill,20px)"><i id=a style="grid-row:-2"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 80, 390, 100)}},
		"empty auto-fit columns take no space": {
			`<div style="display:grid;width:300px;grid-template-columns:repeat(auto-fit,minmax(50px,1fr))"><i id=a style="height:10px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 300, 10)}},
		"a positioned box is held by its grid area": {
			`<div style="display:grid;position:relative;width:100px;height:60px;grid:20px 40px / 30px 70px"><i id=a style="position:absolute;inset:5px;grid-area:2/2"></i></div>`,
			map[string]image.Rectangle{"a": r(35, 25, 95, 55)}},
		"a positioned box aligns between offsets": {
			`<div style="position:relative;width:100px;height:60px"><div id=a style="position:absolute;inset:0;justify-self:center;align-self:end"><div style="width:20px;height:10px"></div></div></div>`,
			map[string]image.Rectangle{"a": r(40, 50, 60, 60)}},
		"tracks are added before the first line": {
			`<div style="display:grid;width:100px;grid:20px / 40px;grid-auto-columns:10px"><i id=a style="grid-area:1/-4"></i><i id=b style="grid-area:1/1"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 10, 20), "b": r(20, 0, 60, 20)}},
		"a span ends at a named line": {
			`<div style="display:grid;width:100px;grid:20px / 10px [x] 20px [x] 30px"><i id=a style="grid-column:1/span 2 x"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 30, 20)}},
		"an automatic minimum passes the grid's size": {
			`<div style="display:grid;width:10px;height:10px;grid:minmax(auto,500px)/minmax(auto,500px)"><div id=a><div style="width:100px;height:60px"></div></div></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 100, 60)}},
		"percentage rows are of the content's height": {
			`<div style="display:grid;grid-template-rows:50% 50%"><i id=a style="height:20px"></i><i id=b style="height:60px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 390, 20), "b": r(0, 40, 390, 100)}},
		"areas and gaps can be inherited": {
			`<div style="grid-template-areas:'x y';gap:10px"><div style="display:grid;width:110px;grid-template-areas:inherit;gap:inherit"><i id=a style="grid-area:y;height:5px"></i></div></div>`,
			map[string]image.Rectangle{"a": r(60, 0, 110, 5)}},
		"stretching stops at a maximum": {
			`<div style="display:grid;grid-template-rows:80px"><i id=a style="max-height:50px"></i></div>`,
			map[string]image.Rectangle{"a": r(0, 0, 390, 50)}},
	} {
		t.Run(name, func(t *testing.T) {
			_, g := lay(t, `<body style="margin:0;font:16px/20px monospace">`+tc.markup, 390)
			expect(t, g, tc.want)
		})
	}
}
