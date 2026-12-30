package layout_test

import (
	"image"
	"testing"
)

// Each case has one out-of-flow box with some auto insets.
func TestStaticPosition(t *testing.T) {
	const box = `<div class="b"></div>`
	const inline = `<span class="b"></span>`
	for name, c := range map[string]struct {
		html string
		want image.Point
	}{
		"block":            {`<div style="height:30px"></div>` + box, image.Pt(0, 30)},
		"margins":          {`<div style="height:30px;margin-bottom:10px"></div><div class="b" style="margin:5px 0 0 7px"></div>`, image.Pt(7, 45)},
		"padding":          {`<div style="position:relative;padding:20px">` + box + `</div>`, image.Pt(20, 20)},
		"static parent":    {`<div style="position:relative;height:9px"></div><div style="margin-left:40px">` + box + `</div>`, image.Pt(40, 9)},
		"left only":        {`<div style="height:30px"></div><div class="b" style="left:50px"></div>`, image.Pt(50, 30)},
		"top only":         {`<div style="margin-left:40px;height:30px">` + `<div class="b" style="top:3px"></div></div>`, image.Pt(40, 3)},
		"right":            {`<div style="height:30px"></div><div class="b" style="right:0"></div>`, image.Pt(280, 30)},
		"fixed":            {`<div style="height:30px"></div><div class="b" style="position:fixed"></div>`, image.Pt(0, 30)},
		"relative parent":  {`<div style="position:relative;left:11px;top:6px"><div style="padding:5px">` + box + `</div></div>`, image.Pt(16, 11)},
		"after inline box": {`<i style="display:inline-block;width:40px;height:20px"></i>` + inline, image.Pt(40, 0)},
		"under a line":     {`<i style="display:inline-block;width:40px;height:20px"></i>` + box, image.Pt(0, 26)}, // the line has room for a font's descent
		"wrapped line":     {`<i style="display:inline-block;width:200px;height:20px"></i> <i style="display:inline-block;width:200px;height:20px"></i>` + inline, image.Pt(200, 26)},
		"centered empty":   {`<div style="text-align:center">` + inline + `</div>`, image.Pt(150, 0)},
		"centered line":    {`<div style="text-align:center">` + inline + `<i style="display:inline-block;width:40px;height:20px"></i></div>`, image.Pt(130, 0)},
		"inside fragment":  {`<i style="display:inline-block;width:40px;height:20px"></i><i style="display:inline-block;padding:4px">` + box + `</i>`, image.Pt(44, 16)},
		"flex center":      {`<div style="display:flex;justify-content:center;align-items:center;height:100px">` + box + `</div>`, image.Pt(140, 40)},
		"flex end":         {`<div style="display:flex;justify-content:flex-end;height:100px"><div class="b" style="align-self:flex-end"></div></div>`, image.Pt(280, 80)},
		"flex reverse":     {`<div style="display:flex;flex-direction:row-reverse">` + box + `</div>`, image.Pt(280, 0)},
		"flex column":      {`<div style="display:flex;flex-direction:column;justify-content:center;align-items:flex-end;height:100px">` + box + `</div>`, image.Pt(280, 40)},
		"flex siblings":    {`<div style="display:flex"><div style="width:50px;height:60px"></div>` + box + `</div>`, image.Pt(0, 0)},
		"moved in column":  {`<div style="display:flex;flex-direction:column;justify-content:center;height:100px"><div style="height:20px">` + box + `</div></div>`, image.Pt(0, 40)},
		"grid":             {`<div style="display:grid;align-items:center;height:100px">` + box + `</div>`, image.Pt(0, 40)},
		"table cell":       {`<table cellspacing="0" cellpadding="0"><tr><td><div style="height:20px">` + box + `</div></td><td style="height:60px"></td></tr></table>`, image.Pt(0, 20)},
		"root":             {`<style>html{position:absolute}body{margin:8px}</style><div class="b" style="position:static"></div>`, image.Pt(8, 8)},
		"center near edge": {`<div style="position:relative"><div style="display:flex;justify-content:center;width:40px"><div class="b" style="width:auto"><i style="display:inline-block;width:20px"></i> <i style="display:inline-block;width:20px"></i> <i style="display:inline-block;width:20px"></i></div></div></div>`, image.Pt(0, 0)},
	} {
		t.Run(name, func(t *testing.T) {
			l := place(t, `<!doctype html><style>body{margin:0}.b{position:absolute;width:20px;height:20px;background:#f00}</style>`+c.html, 300)
			if got := l.box(".b").Bounds; got.Min != c.want || got.Dy() != 20 {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
