package box_test

import (
	"fmt"
	"image"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/layout"
)

// Colours, gradients, pictures, shadows and borders are painted in the right
// place and order.
func TestDecoration(t *testing.T) {
	const size = `position:absolute;width:100px;height:50px;padding:5px;border:2px solid red;`
	page, err := html.Parse([]byte(`<!doctype html><body style="margin:0">
<div style="` + size + `left:0;top:0;background:linear-gradient(red,blue 20px)"></div>
<div style="` + size + `left:200px;top:0;background:url(https://example.com/a.png) 5px 5px no-repeat #eee"></div>
<div style="` + size + `left:0;top:100px;background:url(https://example.com/a.png) content-box"></div>
<div style="` + size + `left:200px;top:100px;box-shadow:0 2px 4px black, inset 0 0 3px red;border-radius:8px"></div>
<div style="` + size + `left:0;top:200px;background:url(https://example.com/a.png) fixed #eee"></div>
<div style="` + size + `left:200px;top:200px;background:url(https://example.com/a.png),linear-gradient(red,blue);background-blend-mode:multiply"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page, Backgrounds: map[styles.ImageSource]image.Image{}}
	p.EnsureViewport(400, 300)
	for _, c := range p.Styles {
		for _, im := range c.Backgrounds.Images {
			if im.Gradient == nil {
				p.Backgrounds[im.ImageSource] = image.NewRGBA(image.Rect(0, 0, 10, 8))
			}
		}
	}
	if len(p.Backgrounds) != 1 {
		t.Fatalf("%d background images, want 1", len(p.Backgrounds))
	}
	r := styled(&page, p.Styles, nil, 400, 300)
	defer r.Close()
	type drawn struct {
		bounds image.Rectangle
		what   string
	}
	var got []drawn
	for _, cmd := range r.Paint(p.Backgrounds).Commands {
		d := drawn{bounds: cmd.Bounds}
		switch {
		case cmd.Node == nil || cmd.Text != "":
			continue
		case cmd.Layers != nil:
			d.what = fmt.Sprint(len(cmd.Layers), " layers")
		case cmd.Gradient != nil:
			d.what = "gradient"
		case cmd.Image != nil:
			d.what = "picture"
		case cmd.Box != nil && cmd.Box.Border != [4]int{}:
			d.what = fmt.Sprint("border, ", len(cmd.Box.Shadows), " shadows")
		case cmd.Colour.A == 0:
			continue
		default:
			d.what = "colour"
		}
		got = append(got, d)
	}
	at := func(x, y int) image.Rectangle { return image.Rect(x, y, x+114, y+64) }
	want := []drawn{
		{at(0, 0), "gradient"}, {at(0, 0), "border, 0 shadows"},
		{at(200, 0), "colour"}, {image.Rect(207, 7, 217, 15), "picture"}, {at(200, 0), "border, 0 shadows"},
		{at(0, 100).Inset(7), "picture"}, {at(0, 100), "border, 0 shadows"},
		{at(200, 100), "border, 2 shadows"},
		{at(0, 200), "1 layers"}, {at(0, 200), "border, 0 shadows"},
		{at(200, 200), "2 layers"}, {at(200, 200), "border, 0 shadows"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

// A command carries the clip and transform of everything its box is in. A move
// by whole pixels goes into its bounds.
func TestClipsAndTransforms(t *testing.T) {
	type drawn struct {
		Bounds    image.Rectangle
		Clip      *image.Rectangle
		Transform *affine.Matrix
	}
	clip := func(x0, y0, x1, y1 int) *image.Rectangle {
		return &image.Rectangle{Min: image.Pt(x0, y0), Max: image.Pt(x1, y1)}
	}
	for name, test := range map[string]struct {
		body string
		want []drawn
	}{
		"overflow":          {`<div style="overflow:hidden;width:50px;height:40px;border:3px solid red"><div style="width:90px;height:90px;background:blue"></div></div>`, []drawn{{image.Rect(0, 0, 56, 46), nil, nil}, {image.Rect(3, 3, 93, 93), clip(3, 3, 53, 43), nil}}},
		"one axis":          {`<div style="overflow-y:clip;width:50px;height:40px"><div style="width:90px;height:90px;background:blue"></div></div>`, []drawn{{image.Rect(0, 0, 90, 90), clip(-1<<28, 0, 1<<28, 40), nil}}},
		"inline clip":       {`<div style="overflow-inline:clip;width:50px;height:40px"><div style="width:90px;height:90px;background:blue"></div></div>`, []drawn{{image.Rect(0, 0, 90, 90), clip(0, -1<<28, 50, 1<<28), nil}}},
		"block clip":        {`<div style="overflow-block:clip;width:50px;height:40px"><div style="width:90px;height:90px;background:blue"></div></div>`, []drawn{{image.Rect(0, 0, 90, 90), clip(-1<<28, 0, 1<<28, 40), nil}}},
		"nested":            {`<div style="overflow:hidden;width:50px;height:40px"><div style="overflow:hidden;margin-left:20px;width:90px;height:20px"><div style="width:90px;height:90px;background:blue"></div></div></div>`, []drawn{{image.Rect(20, 0, 110, 90), clip(20, 0, 50, 20), nil}}},
		"body":              {`<style>body{overflow:hidden;height:10px}</style><div style="width:90px;height:90px;background:blue"></div>`, []drawn{{image.Rect(0, 0, 90, 90), nil, nil}}},
		"translate":         {`<div style="transform:translateX(100%);width:50px;height:40px;background:red"><div style="width:20px;height:20px;background:blue"></div></div>`, []drawn{{image.Rect(50, 0, 100, 40), nil, nil}, {image.Rect(50, 0, 70, 20), nil, nil}}},
		"scale":             {`<div style="transform:scale(.5);width:60px;height:40px;background:red"><div style="width:20px;height:20px;background:blue"></div></div>`, []drawn{{image.Rect(0, 0, 60, 40), nil, &affine.Matrix{.5, 0, 15, 0, .5, 10}}, {image.Rect(0, 0, 20, 20), nil, &affine.Matrix{.5, 0, 15, 0, .5, 10}}}},
		"nested transforms": {`<div style="transform:rotate(90deg);width:60px;height:40px;background:red"><div style="transform:translateX(10px) scale(2);width:20px;height:20px;background:blue"></div></div>`, []drawn{{image.Rect(0, 0, 60, 40), nil, &affine.Matrix{0, -1, 50, 1, 0, -10}}, {image.Rect(10, 0, 30, 20), nil, &affine.Matrix{0, -2, 50, 2, 0, -10}}}},
		"clip in transform": {`<div style="transform:scale(.5);width:60px;height:40px"><div style="overflow:hidden;width:20px;height:20px"><div style="width:90px;height:90px;background:blue"></div></div></div>`, []drawn{{image.Rect(0, 0, 90, 90), clip(15, 10, 25, 20), &affine.Matrix{.5, 0, 15, 0, .5, 10}}}},
		"transform in clip": {`<div style="overflow:hidden;width:60px;height:40px"><div style="transform:translateX(100%);width:60px;height:20px;background:blue"></div></div>`, []drawn{{image.Rect(60, 0, 120, 20), clip(0, 0, 60, 40), nil}}},
	} {
		t.Run(name, func(t *testing.T) {
			page, err := html.Parse([]byte(`<!doctype html><body style="margin:0">` + test.body))
			if err != nil {
				t.Fatal(err)
			}
			p := layout.Prepared{Page: &page}
			p.EnsureViewport(400, 300)
			r := styled(&page, p.Styles, nil, 400, 300)
			defer r.Close()
			var got []drawn
			for _, cmd := range r.Paint(nil).Commands {
				if cmd.Node == nil {
					continue
				}
				if m := cmd.Transform; m != nil {
					for i, v := range m {
						m[i] = math.Round(v*1000)/1000 + 0
					}
				}
				got = append(got, drawn{cmd.Bounds, cmd.Clip, cmd.Transform})
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %+v\nwant %+v", got, test.want)
			}
		})
	}
}

// A positioned box is clipped only by what is between it and the box it is
// placed in, and by its own clip.
func TestPositionedClipsAndTransforms(t *testing.T) {
	for name, test := range map[string]struct {
		body   string
		bounds image.Rectangle
		clip   *image.Rectangle
	}{
		"escapes":            {`<div style="position:relative;width:200px;height:90px"><div style="overflow:hidden;width:50px;height:40px"><div style="position:absolute;left:60px;top:0;width:90px;height:90px;background:blue"></div></div></div>`, image.Rect(60, 0, 150, 90), nil},
		"fixed in transform": {`<div style="transform:translateX(100%);width:60px;height:40px"><div style="position:fixed;left:5px;top:5px;width:20px;height:20px;background:blue"></div></div>`, image.Rect(65, 5, 85, 25), nil},
		"clip":               {`<div style="position:absolute;clip:rect(5px,30px,auto,-10px);width:50px;height:40px;background:blue"></div>`, image.Rect(0, 0, 50, 40), &image.Rectangle{Min: image.Pt(-10, 5), Max: image.Pt(30, 40)}},
		"empty clip":         {`<div style="position:absolute;clip:rect(9px,9px,2px,2px);width:50px;height:40px;background:blue"></div>`, image.Rect(0, 0, 50, 40), &image.Rectangle{Min: image.Pt(2, 9), Max: image.Pt(2, 9)}},
		"clip in the flow":   {`<div style="position:relative;clip:rect(0,0,0,0);width:50px;height:40px;background:blue"></div>`, image.Rect(0, 0, 50, 40), nil},
		"nothing left":       {`<div style="position:absolute;clip-path:inset(50%);width:50px;height:40px;background:blue"></div>`, image.Rect(0, 0, 50, 40), &image.Rectangle{Min: image.Pt(25, 20), Max: image.Pt(25, 20)}},
	} {
		page, err := html.Parse([]byte(`<!doctype html><body style="margin:0">` + test.body))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.EnsureViewport(400, 300)
		r := styled(&page, p.Styles, nil, 400, 300)
		list := r.Paint(nil)
		r.Close()
		if test.clip != nil && test.clip.Empty() {
			if len(list.Commands) != 1 {
				t.Errorf("%s: %d commands", name, len(list.Commands))
			}
			continue
		}
		if len(list.Commands) != 2 {
			t.Fatalf("%s: %d commands", name, len(list.Commands))
		}
		if cmd := list.Commands[1]; cmd.Bounds != test.bounds || !reflect.DeepEqual(cmd.Clip, test.clip) {
			t.Errorf("%s: %v clipped to %v", name, cmd.Bounds, cmd.Clip)
		}
	}
}

func TestGeometryIncludesTransforms(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><body style="margin:0"><div style="transform:translateX(100%);width:60px;height:40px"><p style="margin:0;transform:scale(.5);width:20px;height:20px"></p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureViewport(400, 300)
	r := styled(&page, p.Styles, nil, 400, 300)
	defer r.Close()
	for n, g := range r.Geometry() {
		if n.Data == "p" && g.Bounds != image.Rect(65, 5, 75, 15) {
			t.Errorf("scaled box at %v", g.Bounds)
		}
	}
}

// Words straight inside a box that scrolls sideways move with it.
func TestSidewaysText(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><pre style="width:50px;overflow-x:auto;margin:0">one two three four</pre>`))
	if err != nil {
		t.Fatal(err)
	}
	at := func(scroll map[int]image.Point) (int, int) {
		p := layout.Prepared{Page: &page, Scrolled: scroll}
		list, err := p.Layout(300)
		if err != nil {
			t.Fatal(err)
		}
		x, id := 0, 0
		for _, c := range list.Commands {
			if strings.HasPrefix(c.Text, "one") {
				x = c.Bounds.Min.X
			}
			if c.Scroller != nil {
				id = c.Scroller.ID
			}
		}
		return x, id
	}
	x, id := at(nil)
	if moved, _ := at(map[int]image.Point{id: {X: 30}}); moved != x-30 {
		t.Errorf("text at %d, then %d", x, moved)
	}
}

// Many separate inline boxes, with a few spanning more than one line.
func BenchmarkInlinePaint(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			page, err := html.Parse([]byte(`<body style="width:150px">` + strings.Repeat(`<span style="border:1px solid">some words here</span> `, n)))
			if err != nil {
				b.Fatal(err)
			}
			p := layout.Prepared{Page: &page}
			p.EnsureStyles(400)
			r := styled(&page, p.Styles, nil, 400, 0)
			defer r.Close()
			b.ReportAllocs()
			for b.Loop() {
				r.Paint(nil)
			}
		})
	}
}

func TestOutlines(t *testing.T) {
	for _, tc := range []struct {
		style string
		want  image.Rectangle // or empty for none
		wide  int
	}{
		{"outline:3px solid red", image.Rect(47, 17, 133, 63), 3},
		{"outline-offset:inset;outline:3px solid red", image.Rect(50, 20, 130, 60), 3},
		{"outline:3px solid red;outline-offset:4px", image.Rect(43, 13, 137, 67), 3},
		{"outline:3px solid red;outline-offset:-10px", image.Rect(57, 27, 123, 53), 3},
		{"outline:3px solid red;outline-offset:-60px", image.Rect(87, 37, 93, 43), 3},
		{"outline:9px auto red", image.Rect(49, 19, 131, 61), 2},
		{"outline-offset:4px;outline:3px solid red", image.Rect(43, 13, 137, 67), 3},
		{"outline:3px none red", image.Rectangle{}, 0},
		{"outline:3px solid transparent", image.Rectangle{}, 0},
		{"outline:3px solid red;visibility:hidden", image.Rectangle{}, 0},
	} {
		var got image.Rectangle
		wide, last := 0, false
		for _, c := range drawn(t, `<body style="margin:0"><div style="margin:20px 50px;width:80px;height:40px;`+tc.style+`"><p style="background:gold;margin:0">text</p></div>`, 300) {
			if last = c.Box != nil && c.Box.Border != [4]int{}; last {
				got, wide = c.Bounds, c.Box.Border[0]
			}
		}
		if got != tc.want || wide != tc.wide {
			t.Errorf("%s: %v, %d wide", tc.style, got, wide)
		}
		if wide > 0 && !last {
			t.Errorf("%s: under the contents", tc.style)
		}
	}
}

func TestTransformOrigin(t *testing.T) {
	for origin, want := range map[string]image.Rectangle{
		"": image.Rect(20, 10, 60, 30), "center": image.Rect(20, 10, 60, 30), "0 0": image.Rect(0, 0, 40, 20), "right": image.Rect(40, 10, 80, 30),
		"top": image.Rect(20, 0, 60, 20), "bottom right 9px": image.Rect(40, 20, 80, 40), "25% 10px": image.Rect(10, 5, 50, 25), "nonsense": image.Rect(20, 10, 60, 30),
	} {
		found := false
		for _, c := range drawn(t, `<body style="margin:0"><div style="width:80px;height:40px;background:red;transform:scale(.5);transform-origin:`+origin+`"></div>`, 300) {
			if c.Transform != nil {
				if found = true; c.Transform.Bounds(c.Bounds) != want {
					t.Errorf("%q: %v", origin, c.Transform.Bounds(c.Bounds))
				}
			}
		}
		if !found {
			t.Errorf("%q: not transformed", origin)
		}
	}
}

// A block inside a masked inline box shows through the mask as well, placed
// against the whole block even when that is split over columns.
func TestMaskedInlineBlocks(t *testing.T) {
	for name, test := range map[string]struct {
		body string
		want []image.Rectangle // where the image of each mask is
	}{
		"whole":   {`<b style="mask-image:linear-gradient(red,blue)"><div style="height:50px"></div></b>`, []image.Rectangle{image.Rect(0, 0, 400, 50)}},
		"columns": {`<div style="columns:2;column-gap:0;column-fill:auto;height:30px"><b style="mask-image:linear-gradient(red,blue)"><div style="height:50px"></div></b></div>`, []image.Rectangle{image.Rect(0, 0, 200, 50), image.Rect(200, -30, 400, 20)}},
		"none":    {`<b><div style="height:50px"></div></b>`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			page, err := html.Parse([]byte(`<!doctype html><body style="margin:0">` + test.body))
			if err != nil {
				t.Fatal(err)
			}
			p := layout.Prepared{Page: &page}
			p.EnsureViewport(400, 300)
			r := styled(&page, p.Styles, nil, 400, 300)
			defer r.Close()
			var got []image.Rectangle
			for _, cmd := range r.Paint(nil).Commands {
				if len(cmd.Mask) > 0 && !cmd.Bounds.Empty() {
					got = append(got, cmd.Mask[0].Content.Bounds.Add(cmd.Bounds.Min))
				}
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
