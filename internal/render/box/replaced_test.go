package box_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/testutil"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/svg"

	xhtml "golang.org/x/net/html"
)

// layPictures is lay with a 400 by 200 picture in every img.
func layPictures(t *testing.T, markup string, width int) map[string]box.Geometry {
	t.Helper()
	page, err := html.Parse([]byte(markup))
	if err != nil {
		t.Fatal(err)
	}
	testutil.SetLineHeight(page.DOM)
	p := layout.Prepared{Page: &page, Images: map[*xhtml.Node]image.Image{}}
	for n := range page.DOM.Descendants() {
		if n.Data == "img" {
			p.Images[n] = image.NewRGBA(image.Rect(0, 0, 400, 200))
		}
	}
	p.EnsureStyles(width)
	r := styled(&page, p.Styles, p.Images, width, 800)
	defer r.Close()
	return named(&page, r)
}

// An image takes its natural size, a CSS size, or one scaled by its ratio.
func TestImageSizes(t *testing.T) {
	g := layPictures(t, `<body style="margin:0"><div style="width:150px"><img id=fit style="display:block;max-width:100%"><img id=half style="display:block;width:50%"><img id=tall style="display:block;height:50px"><img id=both style="display:block;width:30px;height:40px;padding:5px"></div><img id=natural style="display:block">`, 600)
	want := map[string]image.Point{"fit": {150, 75}, "half": {75, 38}, "tall": {100, 50}, "both": {40, 50}, "natural": {400, 200}}
	for id, size := range want {
		if g[id].Bounds.Size() != size {
			t.Errorf("%s: %v, want %v", id, g[id].Bounds.Size(), size)
		}
	}
	if g["half"].Bounds.Min.Y != 75 || g["tall"].Bounds.Min.Y != 113 {
		t.Errorf("images stack at %v and %v", g["half"].Bounds.Min, g["tall"].Bounds.Min)
	}
}

// A picture's ratio is that of its pixels, whatever its density. One that a
// maximum makes narrower has the width that goes with its rounded height, which
// here ends its right edge a pixel before that of its container, as in Chrome.
func TestImageRounding(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div style="width:504px"><img style="display:block;width:100%"><img style="display:block;width:100%"><img style="display:block;width:100%"></div><p id=after style="margin:.0625px 0 0">after</p><div id=box style="width:351px;margin-left:19.5px"><img id=limited style="display:block;max-width:100%"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	testutil.SetLineHeight(page.DOM)
	p := layout.Prepared{Page: &page, Images: map[*xhtml.Node]image.Image{}, ImageDensity: map[*xhtml.Node]float64{}}
	for n := range page.DOM.Descendants() {
		if n.Data == "img" {
			p.Images[n], p.ImageDensity[n] = image.NewRGBA(image.Rect(0, 0, 920, 613)), 1.4375
		}
	}
	boxes, err := p.Measure(600, 800)
	if err != nil {
		t.Fatal(err)
	}
	g := map[string]image.Rectangle{}
	for n := range page.DOM.Descendants() {
		if id, ok := state.Attr(n, "id"); ok {
			g[id] = boxes[n].Bounds
		}
	}
	// Three of 335.8125 and the margin make 1007.5, where the ratio of the size
	// at that density gives 335.796875 for each.
	if got := g["after"].Min.Y; got != 1008 {
		t.Errorf("text after the pictures at %d, want 1008", got)
	}
	if a, b := g["box"], g["limited"]; a.Min.X != 20 || a.Max.X != 371 || b.Min.X != 20 || b.Max.X != 370 {
		t.Errorf("box %v and picture %v", a, b)
	}
}

// An image in a line sits on the baseline, and a flex row keeps one at its own
// size as far as a percentage maximum allows, as Chrome does.
func TestImageInALineAndARow(t *testing.T) {
	g := layPictures(t, `<body style="margin:0;font:16px/1.5 Helvetica"><p id=p style="margin:0">text <img id=inline style="width:40px"> more</p><div style="display:flex;width:300px"><img id=item style="max-width:100%"><div id=side style="flex:none;width:100px">side</div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{"p": image.Rect(0, 0, 600, 26), "inline": image.Rect(30, 0, 70, 20)})
	if got := g["item"].Bounds.Size(); got != image.Pt(300, 150) {
		t.Errorf("flex item image %v, want 300 by 150", got)
	}
}

// Text inside an inline-block shares the baseline of the text around it.
func TestInlineBlockSitsOnItsLastLine(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/1.5 Helvetica"><p id=p style="margin:0"><span id=out>text</span> <span id=tag style="display:inline-block;padding:10px 4px 2px;border:1px solid"><span id=in>tag</span></span> <span id=two style="display:inline-block;width:50px">two<br><span id=last>lines</span></span></p>`, 390)
	if g["out"].Bounds.Min.Y != g["in"].Bounds.Min.Y {
		t.Errorf("text %v is not level with the tag's %v", g["out"].Bounds, g["in"].Bounds)
	}
	// The tag's one line and the last of the two lines are level, which
	// puts the two-line box's first line above the others.
	if g["in"].Bounds.Min.Y != g["last"].Bounds.Min.Y || g["two"].Bounds.Min.Y != 0 || g["tag"].Bounds.Min.Y != 13 {
		t.Errorf("tag %v with text at y=%d, two lines %v with the last at y=%d", g["tag"].Bounds, g["in"].Bounds.Min.Y, g["two"].Bounds, g["last"].Bounds.Min.Y)
	}
	expect(t, g, map[string]image.Rectangle{
		"p": image.Rect(0, 0, 390, 51), "tag": image.Rect(30, 13, 63, 51), "two": image.Rect(67, 0, 117, 48),
		"in": image.Rect(35, 27, 58, 45), "last": image.Rect(67, 27, 101, 45),
	})
}

// A drawing keeps its shape when its own size is not whole pixels, though its
// raster is.
func TestDrawingWithAFractionalSize(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div style="width:800px"><img id=wide style="display:block;width:100%">`))
	if err != nil {
		t.Fatal(err)
	}
	budget := 1 << 20
	drawing := svg.DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="98.36" height="40" viewBox="0 0 98.36 40"><path d="M0 0h90v40H0z"/></svg>`), &budget, budget)
	p := layout.Prepared{Page: &page, Images: map[*xhtml.Node]image.Image{}}
	for n := range page.DOM.Descendants() {
		if n.Data == "img" {
			p.Images[n] = drawing
		}
	}
	p.EnsureStyles(800)
	r := styled(&page, p.Styles, p.Images, 800, 600)
	defer r.Close()
	if got, want := named(&page, r)["wide"].Bounds.Size(), image.Pt(800, 325); got != want {
		t.Errorf("drawing is %v, want %v", got, want)
	}
}

// A drawing with a ratio but no size fills the width there is for it.
func TestDrawingWithOnlyARatio(t *testing.T) {
	page, err := html.Parse([]byte(`<body style="margin:0"><div style="width:120px"><img id=fill style="display:block"><img id=attr width=40 style="display:block"><img id=tall style="display:block;height:30px">`))
	if err != nil {
		t.Fatal(err)
	}
	budget := 1 << 20
	drawing := svg.DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10"><rect width="20" height="10"/></svg>`), &budget, budget)
	p := layout.Prepared{Page: &page, Images: map[*xhtml.Node]image.Image{}}
	for n := range page.DOM.Descendants() {
		if n.Data == "img" {
			p.Images[n] = drawing
		}
	}
	p.EnsureStyles(400)
	boxes := styled(&page, p.Styles, p.Images, 400, 300).Geometry()
	want := map[string]image.Point{"fill": {120, 60}, "attr": {40, 20}, "tall": {60, 30}}
	for n := range page.DOM.Descendants() {
		if id, ok := state.Attr(n, "id"); ok && boxes[n].Bounds.Size() != want[id] {
			t.Errorf("%s: %v, want %v", id, boxes[n].Bounds.Size(), want[id])
		}
	}
}

// A picture that is missing shows its alternative text, in its space if known.
func TestAlternativeText(t *testing.T) {
	for _, tc := range []struct {
		markup string
		want   image.Point
		text   bool
	}{
		{`<img id=a alt=Photo width=50 height=40>`, image.Pt(50, 40), true},
		{`<img id=a alt=Photo width=800 height=400 style="display:block;max-width:100%;height:auto">`, image.Pt(400, 200), true},
		{`<img id=a alt=Photo width=50 height=40 style="padding:10px">`, image.Pt(70, 60), true},
		{`<img id=a alt=Photo width=20 height=10>`, image.Pt(20, 10), false},
		{`<img id=a alt="" width=50 height=40>`, image.Pt(50, 40), false},
		{`<img id=a alt=Photo>`, image.Point{}, true},
		{`<img id=a>`, image.Point{}, false},
	} {
		r, got := lay(t, `<style>body{margin:0}</style>`+tc.markup, 400)
		text := false
		for _, cmd := range r.Paint(nil).Commands {
			text = text || cmd.Text == "Photo"
			if inside := got["a"].Bounds; cmd.Text == "Photo" && tc.want.X == 70 && !cmd.Bounds.In(inside.Inset(10)) {
				t.Errorf("text at %v in %v", cmd.Bounds, inside)
			}
		}
		if size := got["a"].Bounds.Size(); text != tc.text || tc.want != (image.Point{}) && size != tc.want {
			t.Errorf("%s: size %v, text %v", tc.markup, size, text)
		}
	}
}

// A placed picture's least and greatest widths are parts of the box it is
// placed in, whatever its offsets leave of that, so one centred with a
// transform still covers the box.
func TestPlacedPictureCoversBox(t *testing.T) {
	g := layPictures(t, `<body style="margin:0"><section style="position:relative;height:600px;overflow:hidden"><img id=i style="position:absolute;top:50%;left:50%;min-width:100%;min-height:100%;max-width:110%;transform:translate(-50%,-50%)"></section>`, 1280)
	if got, want := g["i"].Bounds, image.Rect(0, -20, 1280, 620); got != want {
		t.Errorf("picture is at %v, want %v", got, want)
	}
}

// A gradient as the content of an element takes the place of what is in it.
// One in a pseudo-element, or in an element with no box, doesn't.
func TestGradientContent(t *testing.T) {
	g := layPictures(t, `<style>body{margin:0}span,div{content:linear-gradient(red,blue)}#hidden{content-visibility:hidden;contain-intrinsic-size:80px 60px}#before{content:normal}#before::before{content:linear-gradient(red,blue)}</style>
<span id=plain>text</span><br><span id=hidden></span><br><div id=sized style="width:40px;height:30px"><p style="height:200px"></div><b id=before style="display:block;height:20px">x</b>`, 600)
	want := map[string]image.Point{"plain": {300, 150}, "hidden": {80, 60}, "sized": {40, 30}, "before": {600, 20}}
	for id, size := range want {
		if g[id].Bounds.Size() != size {
			t.Errorf("%s: %v, want %v", id, g[id].Bounds.Size(), size)
		}
	}
}
