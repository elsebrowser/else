package box

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

func layered(t *testing.T, markup string) *Result {
	t.Helper()
	root, err := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0">` + markup))
	if err != nil {
		t.Fatal(err)
	}
	r := Layout(Page{Root: root, Styles: style.Compute(root), Width: 400, Height: 300, Layers: true, Sticky: true})
	t.Cleanup(r.Close)
	return r
}

func TestPins(t *testing.T) {
	bar := `<div id=a style="position:sticky;top:5px;height:20px"></div>`
	tall := `<div style="height:500px"></div>`
	for name, c := range map[string]struct {
		markup     string
		start, end int
	}{
		"block": {`<main style="padding:10px 0">` + bar + tall + `</main>` + tall, 10, 510},
		// As Chrome does on Der Spiegel, whose header is held from the start.
		"above page": {`<div style="position:sticky;top:0;margin-top:-8px;height:20px"></div>` + tall, 0, 492},
		"no room":    {`<div>` + bar + `</div>` + tall, -1, 0},
		"flex item":  {`<div style="display:flex;align-items:start">` + bar + tall + `</div>`, 0, 480},
		"grid item":  {`<div style="display:grid;align-items:start;grid-template-columns:50px 50px">` + bar + tall + `<p style="height:90px;margin:0"></p></div>` + tall, 0, 570},
		// As Chrome does on MDN, whose header is a row of its own.
		"grid row":      {`<div style="display:grid;grid-template-rows:min-content 1fr">` + bar + tall + `</div>` + tall, 0, 500},
		"stretched":     {`<div style="display:grid;grid-template-columns:50px 50px"><div style="position:sticky;top:0"></div>` + tall + `</div>`, -1, 0},
		"table header":  {`<table style="border-spacing:0"><tr><th style="position:sticky;top:0;height:20px;padding:0"></th></tr><tr><td style="height:480px;padding:0"></td></tr></table>` + tall, 0, 480},
		"scroller":      {`<div style="overflow:auto;height:100px">` + bar + tall + `</div>` + tall, -1, 0},
		"page overflow": {`<style>body{overflow-x:hidden;overflow-y:auto}</style>` + bar + tall, 0, 500},
		"transform":     {`<div style="transform:translateX(5px)">` + bar + tall + `</div>`, -1, 0},
		"contained":     {`<div style="contain:paint">` + bar + tall + `</div>` + tall, 0, 500},
		"cut short":     {`<div style="overflow:clip;height:300px"><div>` + bar + tall + `</div></div>` + tall, 0, 280},
		"in fixed":      {`<div style="position:fixed;height:200px">` + bar + `</div>` + tall, -1, 0},
		"in absolute":   {`<div style="position:absolute;top:10px;height:200px">` + bar + `</div>` + tall, 10, 190},
		"too tall":      {`<div style="position:sticky;top:0;height:400px"></div>` + tall, 0, 500},
		"bottom":        {tall + `<main>` + tall + `<div style="position:sticky;bottom:5px;height:20px"></div></main>`, 500, 1000},
		"covered":       {bar + `<div style="position:relative;background:red">` + tall + `</div>`, -1, 0},
		"see-through":   {bar + `<div style="position:relative">` + tall + `</div>`, 0, 500},
		"half covered":  {bar + `<div style="position:relative;background:red;height:200px"></div>` + tall, 0, 700},
		"above cover":   {`<div style="position:sticky;top:0;height:20px;z-index:1"></div><div style="position:relative;background:red">` + tall + `</div>`, 0, 500},
		"inside cover":  {`<div style="position:relative;background:red">` + bar + tall + `</div>`, 0, 500},
		"no top":        {`<div style="position:sticky;height:40px"></div>` + tall, -1, 0},
	} {
		pins := layered(t, c.markup).Pins()
		if c.start < 0 {
			if len(pins) != 0 {
				t.Errorf("%s: pinned %+v", name, pins)
			}
			continue
		}
		if len(pins) != 1 || pins[0].Start != c.start || pins[0].End != c.end {
			t.Errorf("%s: got %+v, want %d to %d", name, pins, c.start, c.end)
		}
	}
}

// What is in a sticky box is rounded where the box is held, not where it starts,
// so it doesn't change as the page scrolls. Here the box starts at 10.3px, is
// painted at 9.6px, and its line is half a pixel lower.
func TestStickyKeepsHeldFraction(t *testing.T) {
	r := layered(t, `<div style="padding-top:10.3px"><div style="position:sticky;top:5.6px;height:20px;padding-top:0.5px"><div style="height:5px;background:#123456"></div></div><div style="height:500px"></div></div>`)
	for _, c := range r.Paint(nil).Fixed.Commands {
		if c.Colour == (color.RGBA{0x12, 0x34, 0x56, 255}) {
			if c.Bounds.Min.Y != 10 {
				t.Errorf("painted at %v, want 10", c.Bounds.Min.Y)
			}
			return
		}
	}
	t.Error("not painted")
}

// A box moved to whole pixels holds a sticky box as far from the top as if it
// had not been moved.
func TestStickyInSnappedBox(t *testing.T) {
	r := layered(t, `<div style="padding-top:10.4px"><div style="contain:paint"><div style="position:sticky;top:5px;height:20px;padding-top:0.7px"><div style="height:5px;background:#123456"></div></div><div style="height:500px"></div></div></div>`)
	for _, c := range r.Paint(nil).Fixed.Commands {
		if c.Colour == (color.RGBA{0x12, 0x34, 0x56, 255}) {
			// 10 + (5 - 10.4) moves it 0.4px down of where whole pixels would.
			if c.Bounds.Min.Y != 10 {
				t.Errorf("painted at %v, want 10", c.Bounds.Min.Y)
			}
			return
		}
	}
	t.Error("not painted")
}

// A box that scrolls holds the sticky boxes inside it in view.
func TestSticksInScroller(t *testing.T) {
	for name, c := range map[string]struct {
		style  string
		scroll image.Point
		want   image.Point
	}{
		"at rest":     {"top:10px", image.Pt(0, 50), image.Pt(100, 150)},
		"top":         {"top:10px", image.Pt(0, 200), image.Pt(100, 10)},
		"held inside": {"top:10px", image.Pt(0, 420), image.Pt(100, -20)},
		"bottom":      {"bottom:10px", image.Pt(0, 0), image.Pt(100, 70)},
		"left":        {"left:5px", image.Pt(200, 200), image.Pt(5, 0)},
		"right":       {"right:5px", image.Pt(0, 200), image.Pt(75, 0)},
		"first edge":  {"top:0;bottom:90px", image.Pt(0, 250), image.Pt(100, 0)},
		"percentage":  {"top:50%", image.Pt(0, 170), image.Pt(100, 50)},
	} {
		root, err := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0"><div style="overflow:auto;width:100px;height:100px"><div style="display:flex;width:400px;height:420px;margin-bottom:300px"><div style="flex:0 0 100px"></div><p style="position:sticky;margin:0;align-self:center;width:20px;height:20px;background:#010000;` + c.style + `"></p></div></div>`))
		if err != nil {
			t.Fatal(err)
		}
		scroller := root.LastChild.LastChild.FirstChild
		r := Layout(Page{Root: root, Styles: style.Compute(root), Width: 400, Height: 300, Scroll: map[*html.Node]paint.Scroller{scroller: {Offset: c.scroll}}})
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Colour.R == 1 && cmd.Bounds.Min != c.want {
				t.Errorf("%s: at %v, want %v", name, cmd.Bounds.Min, c.want)
			}
		}
		r.Close()
	}
}

// One that scrolls up from its end holds them as far up as it goes.
func TestSticksInReversedScroller(t *testing.T) {
	for _, scroll := range []int{0, -100, -350} {
		root, err := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0"><div style="display:flex;flex-direction:column-reverse;overflow:auto;width:100px;height:100px"><p style="position:sticky;bottom:0;margin:0;flex:0 0 50px;background:#010000"></p><div style="flex:0 0 400px"></div></div>`))
		if err != nil {
			t.Fatal(err)
		}
		scroller := root.LastChild.LastChild.FirstChild
		r := Layout(Page{Root: root, Styles: style.Compute(root), Width: 400, Height: 300, Scroll: map[*html.Node]paint.Scroller{scroller: {Offset: image.Pt(0, scroll)}}})
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Colour.R == 1 && cmd.Bounds.Min != image.Pt(0, 50) {
				t.Errorf("scrolled %d: at %v", scroll, cmd.Bounds.Min)
			}
		}
		r.Close()
	}
}

// Fixed and sticky boxes share a layer, in stacking order. A fixed box behind
// the page stays in it.
func TestFrontLayer(t *testing.T) {
	list := layered(t, `<div style="position:fixed;z-index:3;inset:0 0 auto;height:10px;background:#010000"></div>
<div style="position:sticky;top:0;z-index:5;height:20px;background:#020000"></div>
<div style="position:fixed;z-index:4;bottom:0;height:10px;width:9px;background:#030000"></div>
<div style="position:fixed;z-index:-1;inset:0;background:#040000"></div>
<div style="height:900px;background:#050000"></div>`).Paint(nil)
	var front, page []uint8
	for _, c := range list.Fixed.Commands {
		front = append(front, c.Colour.R)
	}
	for _, c := range list.Commands[1:] {
		page = append(page, c.Colour.R)
	}
	if string(front) != "\x01\x03\x02" || string(page) != "\x04\x05" {
		t.Fatal(front, page)
	}
	if b := list.Fixed.Commands[1].Bounds; b != image.Rect(0, 290, 9, 300) {
		t.Fatal(b)
	}
}

// A page whose body is fixed still has a canvas to colour.
func TestFixedBody(t *testing.T) {
	list := layered(t, `<style>body{position:fixed;background:#123456}</style>Menu`).Paint(nil)
	if c := list.Commands[0].Colour; c.R != 0x12 || list.Fixed == nil {
		t.Fatal(c, list.Fixed)
	}
}

func TestStickyIndependentScrollports(t *testing.T) {
	r := layered(t, `<div style="overflow:clip scroll;width:100px;height:100px"><div style="overflow:scroll clip;width:100px;height:200px"><div style="position:sticky;top:10px;left:20px;width:10px;height:10px;background:#010000"></div><div style="width:400px;height:400px"></div></div></div>`)
	outer := r.page.Root.LastChild.LastChild.FirstChild
	r.page.Scroll = map[*html.Node]paint.Scroller{
		outer:            {Offset: image.Pt(0, 60)},
		outer.FirstChild: {Offset: image.Pt(50, 0)},
	}
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Colour.R == 1 {
			if cmd.Bounds.Min != image.Pt(20, 10) {
				t.Errorf("sticky box at %v", cmd.Bounds.Min)
			}
			return
		}
	}
	t.Fatal("missing sticky box")
}

func TestStickyInlineScrollGeometry(t *testing.T) {
	r := layered(t, `<div style="overflow:auto;height:100px"><div style="height:400px"><span style="position:sticky;top:10px">label</span></div></div>`)
	scroller := r.page.Root.LastChild.LastChild.FirstChild
	span := scroller.FirstChild.FirstChild
	r.page.Record = true
	r.page.Scroll = map[*html.Node]paint.Scroller{scroller: {Offset: image.Pt(0, 100)}}
	for range 2 {
		found := false
		for _, b := range r.Paint(nil).Boxes {
			if b.Node == span && b.Inline {
				found = true
				if b.Bounds.Min.Y != 10 {
					t.Errorf("sticky inline at %v", b.Bounds)
				}
			}
		}
		if !found {
			t.Fatal("missing inline box")
		}
	}
}

func TestStickyScrollportRespectsPadding(t *testing.T) {
	r := layered(t, `<div style="overflow:auto;padding:20px;height:100px"><div style="height:400px"><div style="position:sticky;top:0;height:30px;background:#010000"></div></div></div>`)
	scroller := r.page.Root.LastChild.LastChild.FirstChild
	r.page.Scroll = map[*html.Node]paint.Scroller{scroller: {Offset: image.Pt(0, 100)}}
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Colour.R == 1 {
			if cmd.Bounds.Min.Y != 20 {
				t.Errorf("sticky box at %v", cmd.Bounds)
			}
			return
		}
	}
	t.Fatal("missing sticky box")
}
