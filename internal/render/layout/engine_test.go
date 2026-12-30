package layout

import (
	"image"
	"net/url"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// boxPage lays markup out as the app does.
func boxPage(t *testing.T, markup string, change func(*Prepared)) *paint.List {
	t.Helper()
	root, err := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0;font:16px/20px Helvetica">` + markup))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://example.com/a/")
	p := &Prepared{Page: &document.Page{DOM: root, URL: base, BaseURL: base}}
	if p.Controls, err = forms.Parse(p.Page); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(p)
	}
	list, err := p.LayoutViewport(400, 300, 1)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func byID(p *Prepared, id string) *html.Node {
	for n := range p.Page.DOM.Descendants() {
		for _, a := range n.Attr {
			if a.Key == "id" && a.Val == id {
				return n
			}
		}
	}
	return nil
}

func TestPageLinks(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		want         []image.Rectangle // a zero width is not checked
	}{
		{"words join on a line", `<a href=b>one two three</a>`, []image.Rectangle{image.Rect(0, 0, 0, 20)}},
		{"one area to a line", `<a href=b>one<br>two</a>`, []image.Rectangle{image.Rect(0, 0, 0, 20), image.Rect(0, 20, 0, 40)}},
		{"block", `<a href=b style="display:block;padding:10px">one</a>`, []image.Rectangle{image.Rect(0, 0, 400, 40)}},
		{"block inside", `<a href=b><div style="height:30px"></div></a>`, []image.Rectangle{image.Rect(0, 0, 400, 30)}},
		{"clipped", `<div style="overflow:hidden;height:15px"><a href=b>one</a></div>`, []image.Rectangle{image.Rect(0, 0, 0, 15)}},
		{"scaled", `<a href=b style="display:block;width:100px;height:100px;transform:scale(.5)"></a>`, []image.Rectangle{image.Rect(25, 25, 75, 75)}},
		{"no address", `<a>one</a>`, nil},
		{"invisible", `<a href=b style="visibility:hidden">one</a>`, nil},
	} {
		links := boxPage(t, tc.markup, nil).Links
		if len(links) != len(tc.want) {
			t.Errorf("%s: %d links, want %d", tc.name, len(links), len(tc.want))
			continue
		}
		for i, want := range tc.want {
			got := links[i].Bounds
			if want.Dx() == 0 {
				got.Max.X = 0
			}
			if got != want || links[i].URL.String() != "https://example.com/a/b" {
				t.Errorf("%s: %v to %v, want %v", tc.name, got, links[i].URL, want)
			}
		}
	}
}

func TestPageControls(t *testing.T) {
	for _, tc := range []struct {
		markup string
		size   image.Point
		native bool
	}{
		{`<input>`, image.Pt(180, 28), true},
		{`<input style="padding:9px;border:3px solid">`, image.Pt(180, 28), true},
		{`<input style="width:250px">`, image.Pt(250, 28), true},
		{`<input type=checkbox>`, image.Pt(20, 22), true},
		{`<button>Go</button>`, image.Pt(82, 30), true},
		{`<input style="appearance:none;width:90px;height:40px;padding:0;border:0">`, image.Pt(90, 40), false},
		{`<button style="padding:0;border:0;background:red;width:70px;height:25px">Go</button>`, image.Pt(70, 25), false},
		{`<textarea style="width:90px;height:40px;padding:0;border:0">words</textarea>`, image.Pt(90, 40), false},
	} {
		list := boxPage(t, tc.markup, nil)
		if len(list.Boxes) != 1 {
			t.Errorf("%s: %d boxes", tc.markup, len(list.Boxes))
			continue
		}
		if b := list.Boxes[0]; b.Bounds.Size() != tc.size || b.Native != tc.native {
			t.Errorf("%s: %v native=%v, want %v native=%v", tc.markup, b.Bounds.Size(), b.Native, tc.size, tc.native)
		}
		if tc.native && len(list.Commands) > 1 {
			t.Errorf("%s: painted under the native control", tc.markup)
		}
	}
}

func TestPageScrollsSideways(t *testing.T) {
	markup := `<div id=a style="overflow-x:auto;width:100px;height:20px"><div id=b style="width:250px;height:20px;background:red"></div></div>`
	find := func(list *paint.List) (h *paint.Scroller, left int) {
		for _, c := range list.Commands[1:] {
			if c.Scroller != nil {
				h = c.Scroller
			} else {
				left = c.Bounds.Min.X
			}
		}
		return h, left
	}
	h, left := find(boxPage(t, markup, nil))
	if h == nil || h.Max != image.Pt(150, 0) || h.Offset != (image.Point{}) || left != 0 {
		t.Fatalf("%+v, content at %d", h, left)
	}
	id := h.ID
	h, left = find(boxPage(t, markup, func(p *Prepared) { p.Scrolled = map[int]image.Point{id: {X: 500}} }))
	if h == nil || h.Offset.X != 150 || left != -150 {
		t.Fatalf("scrolled: %+v, content at %d", h, left)
	}
	if h, _ = find(boxPage(t, strings.Replace(markup, "250px", "80px", 1), nil)); h != nil {
		t.Fatalf("nothing to scroll: %+v", h)
	}
}

// Boxes scroll down too, as far as the space under what is in them, and from
// the right if they are right to left.
func TestBoxesScroll(t *testing.T) {
	for _, c := range []struct {
		style, inside string
		least, most   image.Point
	}{
		{"overflow-y:auto", "<div style='height:200px'></div>", image.Point{}, image.Pt(0, 160)},
		{"overflow:auto;padding:5px;border:2px solid", "<div style='height:200px;margin-bottom:7px'></div>", image.Point{}, image.Pt(0, 167)},
		{"overflow-x:hidden", "<div style='height:200px'></div>", image.Point{}, image.Pt(0, 160)},
		{"overflow:hidden", "<div style='height:200px'></div>", image.Point{}, image.Point{}},
		{"overflow:auto;direction:rtl", "<div style='width:250px'></div>", image.Pt(-150, 0), image.Point{}},
		{"overflow:scroll", "<div style='height:30px;overflow:hidden'><div style='height:90px'></div></div>", image.Point{}, image.Point{}},
	} {
		markup := `<div id=a style="width:100px;height:40px;` + c.style + `">` + c.inside + `</div>`
		var found paint.Scroller
		for _, cmd := range boxPage(t, markup, nil).Commands {
			if cmd.Scroller != nil {
				found = *cmd.Scroller
			}
		}
		if found.Min != c.least || found.Max != c.most {
			t.Errorf("%s scrolls %v to %v, want %v to %v", c.style, found.Min, found.Max, c.least, c.most)
		}
	}
}

// What scripts scrolled starts there, until the reader scrolls it.
func TestScriptsScroll(t *testing.T) {
	for _, c := range []struct {
		style string
		moved map[int]image.Point
		top   int
		wheel bool
	}{
		{"overflow:auto", nil, -30, true},
		{"overflow:hidden", nil, -30, false},
		{"overflow:clip", nil, 0, false},
		{"overflow:auto", map[int]image.Point{4: {}}, 0, true},
	} {
		markup := `<div id=a style="width:100px;height:40px;` + c.style + `"><div style="height:200px;background:red"></div></div>`
		list := boxPage(t, markup, func(p *Prepared) {
			p.Scrolled = c.moved
			n := byID(p, "a")
			n.Attr = append(n.Attr, html.Attribute{Key: state.ScrollMark, Val: "0 30"})
		})
		top, wheel := 0, false
		for _, cmd := range list.Commands[1:] {
			if cmd.Scroller != nil {
				wheel = true
			} else {
				top = cmd.Bounds.Min.Y
			}
		}
		if top != c.top || wheel != c.wheel {
			t.Errorf("%s %v: contents at %d, scrolls %v", c.style, c.moved, top, wheel)
		}
	}
}

func TestPageHidesAdsAndSizesDenseImages(t *testing.T) {
	list := boxPage(t, `<div id=ad style="height:50px;background:red"></div><img id=i>`, func(p *Prepared) {
		p.HiddenAds = map[*html.Node]bool{byID(p, "ad"): true}
		img := byID(p, "i")
		p.Images = map[*html.Node]image.Image{img: image.NewRGBA(image.Rect(0, 0, 80, 60))}
		p.ImageDensity = map[*html.Node]float64{img: 2}
	})
	if len(list.Commands) != 2 || list.Commands[1].Bounds != image.Rect(0, 0, 40, 30) {
		t.Fatalf("%+v", list.Commands[1:])
	}
}

func TestPageFrames(t *testing.T) {
	for _, sandbox := range []string{"", " sandbox"} {
		list := boxPage(t, `<iframe id=f style="display:block;border:0;width:200px;height:100px"`+sandbox+`></iframe>`, func(p *Prepared) {
			root, _ := html.Parse(strings.NewReader(`<body style="margin:0;background:blue"><a href=b style="display:block;height:150px">in</a>`))
			p.Frames = map[*html.Node]*Prepared{byID(p, "f"): {Page: &document.Page{DOM: root, URL: p.Page.URL, BaseURL: p.Page.URL}}}
		})
		if c := list.Commands[1]; c.Colour.B != 255 || c.Bounds != image.Rect(0, 0, 200, 100) {
			t.Fatalf("background %+v", c)
		}
		if sandbox != "" {
			if len(list.Links) != 0 {
				t.Fatal("links work in a sandboxed frame")
			}
		} else if len(list.Links) != 1 || list.Links[0].Bounds != image.Rect(0, 0, 200, 100) {
			t.Fatalf("links %+v", list.Links)
		}
	}
}

// Text snaps to the zoomed pixel grid, but the page keeps its CSS size.
func TestPageZoom(t *testing.T) {
	p := &Prepared{Page: &document.Page{DOM: &html.Node{Type: html.DocumentNode}}}
	list, err := p.LayoutViewport(400, 300, 1.5)
	if err != nil || list.Zoom != 1.5 || list.Bounds.Dx() != 400 {
		t.Fatalf("%+v, %v", list, err)
	}
	if _, err := p.LayoutViewport(400, 300, 9); err == nil {
		t.Fatal("no error for an invalid zoom")
	}
}

// Both engines size and place a video by its preview frame, and stand a plain
// box in for one with no artwork so that the previews to load can be found.
func TestVideoPictures(t *testing.T) {
	frame := &decoration.VideoFrame{Image: image.NewRGBA(image.Rect(0, 0, 640, 360))}
	poster := image.NewRGBA(image.Rect(0, 0, 100, 50))
	for _, tc := range []struct {
		name, css string
		img       image.Image
		want      image.Rectangle
		waiting   bool
	}{
		{"empty", "", nil, image.Rect(0, 0, 300, 150), true},
		{"empty with a background", "background:#abc", nil, image.Rect(0, 0, 300, 150), true},
		{"frame", "", frame, image.Rect(0, 0, 300, 169), false},
		{"frame in a square", "width:160px;height:160px", frame, image.Rect(0, 35, 160, 125), false},
		{"poster", "width:200px", poster, image.Rect(0, 0, 200, 100), false},
	} {
		root, err := html.Parse(strings.NewReader(`<body style="margin:0"><video id=v style="display:block;` + tc.css + `"></video>`))
		if err != nil {
			t.Fatal(err)
		}
		p := &Prepared{Page: &document.Page{DOM: root, Scripted: true}, Images: map[*html.Node]image.Image{}}
		if tc.img != nil {
			p.Images[byID(p, "v")] = tc.img
		}
		list, err := p.LayoutViewport(400, 300, 1)
		if err != nil {
			t.Fatal(err)
		}
		cmd := list.Commands[len(list.Commands)-1]
		if cmd.Bounds != tc.want || decoration.IsVideoPlaceholder(cmd.Image) != tc.waiting {
			t.Errorf("%s: %v waiting %v, want %v", tc.name, cmd.Bounds, decoration.IsVideoPlaceholder(cmd.Image), tc.want)
		}
	}
}

// The page draws the text of a control only where no view does.
func TestPageControlText(t *testing.T) {
	const page = `<input value=typed><input type=search style="appearance:none" value=found><input placeholder=hint><input type=password value=abc><textarea placeholder=write></textarea><select style="width:60px"><option>A long choice</select>`
	words := func(list *paint.List) (all []string) {
		for _, cmd := range list.Commands {
			if cmd.Text != "" {
				all = append(all, cmd.Text)
			}
		}
		return all
	}
	still := strings.Join(words(boxPage(t, page, func(p *Prepared) { p.Controls = nil })), "|")
	for _, want := range []string{"typed", "found", "hint", "•••", "write", "…"} {
		if !strings.Contains(still, want) {
			t.Errorf("%q is missing from %q", want, still)
		}
	}
	if strings.Contains(still, "choice") {
		t.Errorf("the menu's label is not shortened: %q", still)
	}
	if live := words(boxPage(t, page, nil)); len(live) != 0 {
		t.Errorf("drew %q under the views", live)
	}
}

func TestPageMarks(t *testing.T) {
	list := boxPage(t, `<input type=checkbox><input type=radio checked><input type=checkbox style="appearance:none"><select><option>One</select>`, func(p *Prepared) { p.Controls = nil })
	marks, arrow := 0, 0
	for _, cmd := range list.Commands {
		if cmd.Node != nil && cmd.Node.Data == "select" && cmd.Image != nil {
			arrow++
			if cmd.Bounds.Size() != image.Pt(10, 6) {
				t.Errorf("arrow at %v", cmd.Bounds)
			}
		} else if cmd.Image != nil {
			marks++
			if cmd.Bounds.Size() != image.Pt(13, 13) {
				t.Errorf("mark at %v", cmd.Bounds)
			}
		}
	}
	if marks != 2 || arrow != 1 {
		t.Errorf("%d marks and %d arrows, want 2 and 1", marks, arrow)
	}
}

// A background larger than its box stays inside it, and inside any clip
// around it.
func TestPageBackgroundClip(t *testing.T) {
	src := styles.ImageSource{Src: "b.png"}
	list := boxPage(t, `<div style="overflow:hidden;height:30px"><p style="margin:0;width:50px;height:40px;background:url(b.png) 0 0/cover"></p></div>`, func(p *Prepared) {
		p.Backgrounds = decoration.Images{src: image.NewRGBA(image.Rect(0, 0, 200, 100))}
	})
	for _, cmd := range list.Commands {
		if cmd.Image != nil {
			if cmd.Bounds.Dx() != 80 || cmd.Clip == nil || *cmd.Clip != image.Rect(0, 0, 50, 30) {
				t.Fatalf("background at %v clipped to %v", cmd.Bounds, cmd.Clip)
			}
			return
		}
	}
	t.Fatal("no background")
}

// Scripts see each line of an inline element with its padding, and text as
// tall as its font. A picture and a table row have boxes of their own.
func TestPageMeasure(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0;font:16px/30px Helvetica"><a id=link style="padding:3px 5px;border:2px solid">one<br>two</a>
<div id=scroll style="overflow:auto;width:100px;height:40px;border:1px solid"><div style="width:150px;height:90px"></div></div>
<img id=img width=30 height=20 style="display:block;padding:4px;border:1px solid"><div id=ad style="height:10px"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p := &Prepared{Page: &document.Page{DOM: root}}
	p.HiddenAds = map[*html.Node]bool{byID(p, "ad"): true}
	boxes, err := p.Measure(400, 300)
	if err != nil {
		t.Fatal(err)
	}
	link := boxes[byID(p, "link")]
	word := boxes[byID(p, "link").FirstChild]
	if len(link.Rects) != 2 || len(word.Rects) != 1 || !link.Client.Empty() {
		t.Fatalf("link %+v, word %+v", link, word)
	}
	if line := link.Rects[0]; word.Bounds.Dy() >= 30 || word.Bounds.Min != line.Min.Add(image.Pt(7, 5)) || word.Bounds.Max.Y != line.Max.Y-5 {
		t.Errorf("word at %v in a link at %v", word.Bounds, line)
	}
	if g := boxes[byID(p, "scroll")]; g.Client.Size() != image.Pt(100, 40) || g.Scroll != image.Pt(150, 90) {
		t.Errorf("scroller shows %v of %v", g.Client.Size(), g.Scroll)
	}
	if g := boxes[byID(p, "img")]; g.Bounds.Size() != image.Pt(40, 30) || g.Client.Size() != image.Pt(38, 28) {
		t.Errorf("picture %+v", g)
	}
	if g := boxes[byID(p, "ad")]; g.Bounds.Dy() != 10 {
		t.Errorf("scripts do not see an ad slot: %+v", g)
	}
	list, err := p.InspectLayout(400, 300, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range list.Boxes {
		if b.Node == byID(p, "ad") {
			t.Error("the inspector sees an ad that the page hides")
		}
	}
}
