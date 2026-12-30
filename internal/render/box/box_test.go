package box_test

import (
	"image"
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/testutil"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"

	xhtml "golang.org/x/net/html"
)

// styled lays out a parsed page whose styles are known, with the pictures of
// its images.
func styled(page *document.Page, computed style.Map, images map[*xhtml.Node]image.Image, width, height int) *box.Result {
	return box.Layout(box.Page{Root: page.DOM, Styles: computed, Images: images, Width: width, Height: height})
}

// lay returns the layout of some markup and where each element with an ID is.
func lay(t *testing.T, markup string, width int) (*box.Result, map[string]box.Geometry) {
	t.Helper()
	r, page := layoutMarkup(t, markup, width)
	t.Cleanup(r.Close)
	return r, named(page, r)
}

func layoutMarkup(t testing.TB, markup string, width int) (*box.Result, *document.Page) {
	t.Helper()
	page, err := html.Parse([]byte(markup))
	if err != nil {
		t.Fatal(err)
	}
	testutil.SetLineHeight(page.DOM)
	p := layout.Prepared{Page: &page}
	p.EnsureStyles(width)
	r := styled(&page, p.Styles.Zoomed(), nil, width, 0)
	return r, &page
}

func named(page *document.Page, r *box.Result) map[string]box.Geometry {
	boxes, byID := r.Geometry(), map[string]box.Geometry{}
	for n := range page.DOM.Descendants() {
		if id, ok := state.Attr(n, "id"); ok {
			byID[id] = boxes[n]
		}
	}
	return byID
}

// level reduces an inline box to its vertical centre.
func level(r image.Rectangle) image.Rectangle {
	y := (r.Min.Y + r.Max.Y) / 2
	return image.Rect(r.Min.X, y, r.Max.X, y)
}

// Margins collapse, padding and borders add up, and text wraps.
func TestPlainFlow(t *testing.T) {
	_, g := lay(t, `<body><h1 id=h>Title</h1><p id=a>Some <b id=b>bold</b> text that is long enough to wrap onto a second line at this width, and then a little more.</p><div id=box style="padding:10px;border:2px solid;margin:20px 0"><p id=c>Inside</p></div><p id=d style="width:50%;margin:0 auto">Centred</p>`, 390)
	expect(t, g, map[string]image.Rectangle{
		"h": image.Rect(8, 21, 382, 69), "a": image.Rect(8, 91, 382, 139), "b": image.Rect(54, 94, 88, 112),
		"box": image.Rect(8, 159, 382, 239), "c": image.Rect(20, 187, 370, 211), "d": image.Rect(102, 259, 289, 283),
	})
}

// Two line breaks in a row leave a blank line between them.
func TestRepeatedLineBreaks(t *testing.T) {
	for markup, want := range map[string]int{
		`a<br>b`: 48, `a<br><br>b`: 72, `a<br> <br>b`: 72, `a<br>`: 24, `a<br><br>`: 48, `<br>`: 24,
	} {
		_, g := lay(t, `<body style="margin:0;font:16px/24px Helvetica"><div id=a>`+markup+`</div>`, 600)
		if got := g["a"].Bounds.Dy(); got != want {
			t.Errorf("%s is %dpx tall, want %d", markup, got, want)
		}
	}
}

// Height limits apply to set and automatic heights, and include the padding
// of a border box.
func TestHeightLimits(t *testing.T) {
	for css, want := range map[string]int{
		`min-height:60px`: 80, `min-height:60px;box-sizing:border-box`: 60,
		`height:10px;min-height:60px`: 80, `height:90px;max-height:50px`: 70,
		`max-height:10px`: 30, `max-height:30px;box-sizing:border-box`: 30,
		`max-height:10px;min-height:50px`: 70, `min-height:50%`: 120, `max-height:5%`: 30,
	} {
		for _, display := range []string{"block", "flex", "grid", "flex;flex-direction:column"} {
			_, g := lay(t, `<body style="margin:0;font:16px/24px Helvetica"><div style="height:200px"><div id=a style="padding:10px;`+css+`;display:`+display+`"><p style="margin:0">a</p></div></div>`, 600)
			if got := g["a"].Bounds.Dy(); got != want {
				t.Errorf("%s, %s: %dpx tall, want %d", display, css, got, want)
			}
		}
	}
}

func TestTallBlockWithIndefinitePercentageLimit(t *testing.T) {
	_, g := lay(t, standards+`<div><div id=tall style="height:30000px;max-height:100%"></div></div>`, 400)
	if got := g["tall"].Bounds.Dy(); got != 30000 {
		t.Errorf("height = %d, want 30000", got)
	}
}

func TestGeometryOnlyMatchesPaint(t *testing.T) {
	page, err := html.Parse([]byte(`<style>p{width:60px;overflow:hidden}span{background:red;border:1px solid}input{position:fixed;top:20px}</style><p><span>several words on lines</span><input></p>`))
	if err != nil {
		t.Fatal(err)
	}
	input := box.Page{Root: page.DOM, Styles: style.Compute(page.DOM), Width: 390, Height: 844, Layers: true, Record: true}
	normal := box.Layout(input)
	defer normal.Close()
	input.GeometryOnly = true
	measured := box.Layout(input)
	defer measured.Close()
	a, b := normal.Paint(nil), measured.Paint(nil)
	if len(a.Boxes) == 0 || a.Fixed == nil || b.Fixed == nil || !reflect.DeepEqual(a.Boxes, b.Boxes) || !reflect.DeepEqual(a.Fixed.Boxes, b.Fixed.Boxes) {
		t.Fatal("measurement changed box geometry")
	}
	if len(b.Commands)+len(b.Fixed.Commands)+len(b.Links)+len(b.Fixed.Links) > 0 {
		t.Fatal("measurement retained paint data")
	}
}

func TestRecordOnlySizeContainers(t *testing.T) {
	page, err := html.Parse([]byte(`<main style="container-type:inline-size"><p>words <span>inside</span></p></main>`))
	if err != nil {
		t.Fatal(err)
	}
	result := box.Layout(box.Page{Root: page.DOM, Styles: style.Compute(page.DOM), Width: 400, Record: true, GeometryOnly: true, ContainersOnly: true})
	defer result.Close()
	boxes := result.Paint(nil).Boxes
	if len(boxes) != 1 || boxes[0].Node.Data != "main" || boxes[0].Bounds.Empty() {
		t.Fatalf("container boxes: %v", boxes)
	}
	if got := result.ContainerGeometry(nil).Boxes; len(got) != 1 || got[0].Node != boxes[0].Node || got[0].Holds != boxes[0].Holds {
		t.Fatal("size probe disagrees with recorded geometry")
	}
}

// drawn returns the commands that paint a page, without its background.
func drawn(t *testing.T, markup string, width int) []paint.Command {
	t.Helper()
	page, err := html.Parse([]byte(plain + markup))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureViewport(width, 300)
	r := styled(&page, p.Styles, nil, width, 300)
	defer r.Close()
	return r.Paint(nil).Commands[1:]
}

// said returns the text that is painted, a word to an entry.
func said(cmds []paint.Command) []string {
	var out []string
	for _, c := range cmds {
		if c.Text != "" {
			out = append(out, strings.TrimSpace(c.Text))
		}
	}
	return out
}

// A percentage has nothing to be of while the box around it takes its width
// from what is inside.
func TestPercentageOnLineInHuggingBox(t *testing.T) {
	const word = `<b style="display:inline-block;width:60px;height:9px"></b>`
	for _, size := range []string{"width:100%", "width:100%;max-width:100%", "max-width:100%", "width:50%;min-width:100%"} {
		_, g := lay(t, `<style>body{margin:0}</style><div id=out style="width:fit-content"><div style="display:flex;gap:4px"><div id=a><span id=one style="display:inline-flex;`+size+`">`+word+`</span></div><div>`+word+`</div></div></div>`, 800)
		if out, one := g["out"].Bounds, g["one"].Bounds; out.Dx() != 124 || one.Dx() != 60 {
			t.Errorf("%s: %v in %v", size, one, out)
		}
	}
}

func TestReuseMeasurementBoxes(t *testing.T) {
	var buffer box.StyleBuffer
	for _, markup := range []string{
		`<div style="float:left"><img alt="first"><b>bold</b></div><p>extra</p>`,
		`<div>second <i style="display:inline-block">italic</i></div>`,
		`<p>third</p><div>fourth</div>`,
	} {
		page, err := html.Parse([]byte(markup))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.EnsureStyles(320)
		reused := box.Layout(box.Page{Root: page.DOM, Styles: p.Styles, Width: 320, ProbeStyles: &buffer})
		fresh := styled(&page, p.Styles, nil, 320, 0)
		same := reflect.DeepEqual(reused.Paint(nil), fresh.Paint(nil))
		reused.Close()
		fresh.Close()
		if !same {
			t.Fatalf("reused layout differs for %s", markup)
		}
	}
}

func TestVerticalGridRecordedTracks(t *testing.T) {
	page, err := html.Parse([]byte(`<div style="display:grid;writing-mode:vertical-lr;grid-template:40px 30px / 20px 30px"><div></div></div>`))
	if err != nil {
		t.Fatal(err)
	}
	r := box.Layout(box.Page{Root: page.DOM, Styles: style.Compute(page.DOM), Width: 400, Height: 300, Record: true})
	defer r.Close()
	for _, item := range r.Paint(nil).Boxes {
		if item.Tracks != nil {
			if want := [2]string{"20px 30px", "40px 30px"}; *item.Tracks != want {
				t.Errorf("recorded tracks %v, want %v", *item.Tracks, want)
			}
			return
		}
	}
	t.Fatal("missing grid tracks")
}

func TestGradientBorderImage(t *testing.T) {
	var sides int
	for _, cmd := range drawn(t, `<div style="width:80px;height:20px;border:1px solid transparent;border-image:linear-gradient(90deg,red,blue) 1">`, 200) {
		if cmd.Image == nil || cmd.Source == nil {
			continue
		}
		sides++
		if r, _, b, _ := cmd.Image.At(cmd.Source.Min.X, cmd.Source.Min.Y).RGBA(); cmd.Bounds.Min.X == 0 && r <= b || cmd.Bounds.Dx() == 1 && cmd.Bounds.Min.X > 0 && b <= r {
			t.Errorf("the wrong colour at %v", cmd.Bounds)
		}
	}
	if sides != 8 {
		t.Errorf("the border is in %d pieces, want 8", sides)
	}
}

func TestInitialLineClamp(t *testing.T) {
	const clamped = `<style>div{display:-webkit-box;-webkit-box-orient:vertical;overflow:hidden;width:20px;font:10px/10px sans-serif;-webkit-line-clamp:2}p{margin:0}</style>`
	cut := func(style string) bool {
		text := said(drawn(t, clamped+`<div style="`+style+`">aaaa bbbb cccc dddd</div>`, 200))
		return strings.Contains(strings.Join(text, " "), "…")
	}
	if !cut("") {
		t.Error("the text is not cut off after two lines")
	}
	if cut("-webkit-line-clamp:initial") {
		t.Error("the text is cut off with no clamp")
	}
}

func TestSVGBaselineShift(t *testing.T) {
	doc, err := html.Parse([]byte(`<svg><text y="60" style="font:20px/2 serif"><tspan>A</tspan><tspan baseline-shift="25%"><tspan style="baseline-shift:3px">B</tspan></tspan><tspan>C</tspan></text></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	page := box.Page{Root: doc.DOM, Styles: style.Compute(doc.DOM)}
	for n := range doc.DOM.Descendants() {
		if n.Data != "text" {
			continue
		}
		chars := box.Characters(page, n)
		if len(chars) != 3 || chars[0].Y != 60 || chars[1].Y != 47 || chars[2].Y != 60 {
			t.Fatalf("shifted SVG positions: %+v", chars)
		}
		for _, ch := range chars {
			bounds, ok := box.Extent(page, ch.Node)
			if !ok || bounds[1] != ch.Y-float64(ch.Up) {
				t.Errorf("span bounds %v, expected top %v", bounds, ch.Y-float64(ch.Up))
			}
		}
		return
	}
	t.Fatal("missing SVG text")
}
