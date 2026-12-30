package box_test

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"

	xhtml "golang.org/x/net/html"
)

// Each letter is an element with a background, or a word of text, in the
// order CSS paints them (CSS 2.2 appendix E).
func TestStackingOrder(t *testing.T) {
	const css = `<!doctype html><style>body{margin:0}[id]{background:red;width:9px;height:9px}
.r{position:relative}.a{position:absolute}.z1{z-index:1}.z2{z-index:2}.z0{z-index:0}.n{z-index:-1}
.f{float:left}.i{display:inline-block}.flex{display:flex}</style>`
	for name, test := range map[string][2]string{
		"document order":            {`<div id=a><div id=b></div></div><div id=c></div>`, "a b c"},
		"positioned over flow":      {`<div id=a class=r></div><div id=b></div>`, "b a"},
		"z-index":                   {`<div id=a class="r z2"></div><div id=b class="r z1"></div><div id=c class=r></div>`, "c b a"},
		"z-index needs a position":  {`<div id=a class=z2></div><div id=b></div>`, "a b"},
		"z-index on a flex item":    {`<div class=flex><div id=a class=z1></div><div id=b></div></div>`, "b a"},
		"negative under flow":       {`<div id=a><div id=b class="r n"></div></div>`, "b a"},
		"negative stays in context": {`<div id=a class="r z0"><div id=b class="r n"></div><div id=c></div></div>`, "a b c"},
		"context keeps its own":     {`<div id=a class="r z1"><div id=b class="r z2"></div></div><div id=c class="r z1"></div>`, "a b c"},
		"auto is not a context":     {`<div id=a class=r><div id=b class="r z2"></div></div><div id=c class="r z1"></div>`, "a c b"},
		"transform is a context":    {`<div id=a style="transform:scale(2)"><div id=b class="r z2"></div></div><div id=c class="r z1"></div>`, "a b c"},
		"opacity is a context":      {`<div id=a style="opacity:.5"><div id=b class="r z2"></div></div><div id=c class="r z1"></div>`, "a b c"},
		"absolute in tree order":    {`<div class=r><div id=a class=a></div><div id=b class=r></div></div>`, "a b"},
		"fixed in a context":        {`<div id=a class="r z1"><div id=b style="position:fixed"></div></div>`, "a b"},
		"fixed under its context":   {`<div id=a class="r z1"><div id=b style="position:fixed;z-index:9"></div></div><div id=c class="r z2"></div>`, "a b c"},
		"fixed in fixed":            {`<div id=a class="r z1"><div id=b style="position:fixed"><div id=c style="position:fixed"></div></div></div>`, "a b c"},
		"fixed in late absolute":    {`<div class="r z1"><div id=a style="position:fixed"><div style="opacity:.5"><div id=b class="a z1"><div id=c style="position:fixed;z-index:-1"></div><div id=d></div></div></div></div></div>`, "a b c d"},
		"absolute past a context":   {`<div class=r><div id=a style="opacity:.5"><div id=b class=a></div></div><div id=c class=r></div></div>`, "a b c"},
		"blocks, floats, text":      {`<div id=a>x<div id=b class=f>y</div></div><div id=c></div>`, "a c b y x"},
		"inline-block is a unit":    {`<div id=a>x<div id=b class=i>y<div id=c></div></div>z</div><div id=d></div>`, "a d x b c y z"},
		"ordered flex contexts":     {`<div class=flex><div id=a class=z1 style="order:2"></div><div id=b class=z1></div><div id=c class=z2 style="order:-1"></div></div>`, "b a c"},
		"ordered descendants":       {`<div class="flex r"><div style="order:2"><div><div class=a id=a></div></div></div><div style="order:1"><div class=a id=b></div></div></div>`, "b a"},
		"order stays local":         {`<div class=flex><div style="order:2"><div id=a class=r></div></div></div><div class=flex><div style="order:-1"><div id=b class=r></div></div></div>`, "a b"},
		"flex items are units":      {`<div class=flex><div id=a>x</div><div id=b>y</div></div>`, "a x b y"},
	} {
		page, err := html.Parse([]byte(css + test[0]))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.EnsureViewport(400, 300)
		r := styled(&page, p.Styles, nil, 400, 300)
		var got []string
		for _, cmd := range r.Paint(nil).Commands[1:] {
			if cmd.Text != "" {
				got = append(got, cmd.Text)
			} else if id, ok := state.Attr(cmd.Node, "id"); ok {
				got = append(got, id)
			}
		}
		r.Close()
		if order := strings.Join(got, " "); order != test[1] {
			t.Errorf("%s: painted %q, want %q", name, order, test[1])
		}
	}
}

// The canvas takes the background of the root element, or else of the body,
// which then doesn't paint it over what lies beneath.
func TestCanvasBackground(t *testing.T) {
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	for css, want := range map[string][]color.RGBA{
		"body{background:red}":                      {red},
		"html{background:blue}":                     {blue},
		"html{background:blue}body{background:red}": {blue, red},
	} {
		page, err := html.Parse([]byte("<!doctype html><style>" + css + "</style>x"))
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &page}
		p.EnsureViewport(400, 300)
		r := styled(&page, p.Styles, nil, 400, 300)
		var got []color.RGBA
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Text == "" {
				got = append(got, cmd.Colour)
			}
		}
		r.Close()
		if len(got) != len(want) || got[0] != want[0] || got[len(got)-1] != want[len(want)-1] {
			t.Errorf("%s: painted %v, want %v", css, got, want)
		}
	}
}

func TestHiddenContentIsNotPainted(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>body{margin:0}</style>
<img style="visibility:hidden"><details><p>closed</p><summary>one</summary></details><details open><p>two</p></details>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureViewport(400, 300)
	images := map[*xhtml.Node]image.Image{}
	for n := range page.DOM.Descendants() {
		if n.Data == "img" {
			images[n] = image.NewRGBA(image.Rect(0, 0, 9, 9))
		}
	}
	r := styled(&page, p.Styles, images, 400, 300)
	defer r.Close()
	var got []string
	for _, cmd := range r.Paint(nil).Commands[1:] {
		if cmd.Image != nil {
			t.Error("painted the hidden image")
		}
		if cmd.Text != "" { // not an arrow
			got = append(got, cmd.Text)
		}
	}
	if text := strings.Join(got, " "); text != "one Details two" {
		t.Errorf("painted %q", text)
	}
}

// An inline box that is a stacking context keeps what is placed outside it in
// its own place in the order, as does what will-change says could become one.
func TestPromisedStacking(t *testing.T) {
	for style, under := range map[string]bool{
		"":                                                     false,
		"opacity:0.5":                                          true,
		"will-change:opacity":                                  true,
		"will-change:position":                                 true,
		"will-change:color, Clip-Path":                         true,
		"will-change:z-index":                                  false, // which doesn't apply to it
		"will-change:transform":                                false, // nor can a box on a line have one
		"display:block;will-change:transform":                  true,
		"display:block;will-change:height":                     false,
		"position:relative;will-change:z-index":                true,
		"display:block;will-change:view-transition-name":       true,
		"display:inline-block;will-change:-webkit-perspective": true,
	} {
		r, _ := lay(t, `<body style="margin:0"><div id=over style="position:absolute;z-index:1;width:9px;height:9px;background:green"></div><span style="`+style+
			`">a<b id=in style="position:absolute;z-index:3;width:9px;height:9px;background:red"></b></span>`, 200)
		var last string
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Node == nil {
				continue
			}
			if id, _ := state.Attr(cmd.Node, "id"); id != "" {
				last = id
			}
		}
		if (last == "over") != under {
			t.Errorf("%q paints %q last", style, last)
		}
	}
}

// will-change makes an element hold boxes as the properties it names would.
func TestPromisedPlaces(t *testing.T) {
	for style, held := range map[string][2]bool{ // absolute, fixed
		"":                                     {},
		"will-change:position":                 {true, false},
		"will-change:transform":                {true, true},
		"will-change:offset-path":              {true, true},
		"will-change:opacity":                  {},
		"will-change:FILTER, color":            {true, true},
		"display:inline;will-change:transform": {},
		"display:inline;will-change:filter":    {true, true},
	} {
		for i, position := range []string{"absolute", "fixed"} {
			_, boxes := lay(t, `<body style="margin:50px"><div style="`+style+`">a<i id=in style="position:`+position+`;top:0;left:0;width:9px;height:9px"></i></div>`, 200)
			if got := boxes["in"].Bounds.Min.X >= 50; got != held[i] {
				t.Errorf("%q holds an %s box: %v, want %v", style, position, got, held[i])
			}
		}
	}
	for style, want := range map[string]int{"will-change:filter": 0, "filter:invert(1)": 0, "transform:scale(1)": 50} {
		r, boxes := lay(t, `<html style="margin-left:50px;`+style+`"><i id=in style="position:fixed;left:0;width:9px;height:9px;background:red"></i>`, 200)
		if got := boxes["in"].Bounds.Min.X; got != want {
			t.Errorf("%q on the root element puts a fixed box at %d, want %d", style, got, want)
		}
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Node == nil {
				continue
			}
			if id, _ := state.Attr(cmd.Node, "id"); id == "in" && strings.HasPrefix(style, "filter") && (cmd.Group == nil || len(cmd.Group.Filters) == 0) {
				t.Error("a fixed box is painted without the filter of the root element")
			}
		}
	}
}

// The filters of the root element apply to the background it gives the canvas,
// or that the body does.
func TestRootFilterOnCanvas(t *testing.T) {
	for _, page := range []string{
		`<html style="filter:invert(1);background:#000">a`,
		`<html style="filter:invert(1)"><body style="background:#000">a`,
	} {
		r, _ := lay(t, page, 200)
		if got := r.Paint(nil).Commands[0].Colour; got != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%s has a canvas of %v, want white", page, got)
		}
	}
}
