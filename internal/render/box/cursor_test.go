package box_test

import (
	"image"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
)

// cursorAt returns the cursor on top at the middle of a box.
func cursorAt(list *paint.List, r image.Rectangle) string {
	p := r.Min.Add(r.Size().Div(2))
	for i := len(list.Cursors) - 1; i >= 0; i-- {
		if p.In(list.Cursors[i].Bounds) {
			return list.Cursors[i].Kind
		}
	}
	return ""
}

func TestCursors(t *testing.T) {
	const box = `;width:50px;height:20px`
	for name, tc := range map[string]struct {
		page string
		want string // at id=a
	}{
		"none":               {`<div id=a style="width:9px;height:9px"></div>`, ""},
		"own":                {`<div id=a style="cursor:grab` + box + `"></div>`, "grab"},
		"inherited":          {`<div style="cursor:help"><p id=a>text</p></div>`, "help"},
		"last known keyword": {`<div id=a style="cursor:url(a.png) 2 2, url(b.png), -webkit-grabbing` + box + `"></div>`, "grabbing"},
		"back to auto":       {`<div style="cursor:help"><p id=a style="cursor:auto">text</p></div>`, ""},
		"initial":            {`<div style="cursor:help"><p id=a style="cursor:initial">text</p></div>`, ""},
		"link":               {`<a id=a href=/>text</a>`, "pointer"},
		"link with its own":  {`<a id=a href=/ style="cursor:default">text</a>`, "default"},
		"anchor":             {`<a id=a>text</a>`, ""},
		"picture in a link":  {`<a href=/><b id=a style="display:inline-block` + box + `"></b></a>`, "pointer"},
		"button":             {`<div style="cursor:help"><button id=a>go</button></div>`, "default"},
		"field":              {`<input id=a>`, "text"},
		"covered":            {`<div id=a style="cursor:help` + box + `"></div><div style="position:absolute;inset:0"></div>`, ""},
		"covered in part":    {`<div style="cursor:help;width:90px;height:20px"></div><div id=a style="position:relative;top:-20px` + box + `"></div>`, ""},
		"cover lets it by":   {`<div id=a style="cursor:help` + box + `"></div><div style="position:absolute;inset:0;cursor:wait;pointer-events:none"></div>`, "help"},
		"child of the cover": {`<div style="position:absolute;inset:0;pointer-events:none"><p id=a style="pointer-events:auto;cursor:move">text</p></div>`, "move"},
		"hidden":             {`<div id=a style="cursor:help;visibility:hidden` + box + `"></div>`, ""},
		"clipped":            {`<div style="overflow:hidden;height:0"><div id=a style="cursor:help` + box + `"></div></div>`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r, boxes := lay(t, `<body style="margin:0;font:16px Helvetica">`+tc.page, 390)
			list := r.Paint(nil)
			if got := cursorAt(list, boxes["a"].Bounds); got != tc.want {
				t.Errorf("got %q, want %q, from %v", got, tc.want, list.Cursors)
			}
		})
	}
}

// What is in a box with a cursor adds no areas of its own.
func TestFewCursors(t *testing.T) {
	r, _ := lay(t, `<div style="cursor:help">`+strings.Repeat(`<p>some <b>text</b> <i style="display:inline-block">more</i>`, 20)+`</div><p>text`, 390)
	list := r.Paint(nil)
	if len(list.Cursors) != 1 {
		t.Errorf("%d areas", len(list.Cursors))
	}
	r, _ = lay(t, `<a href=/>a link of several words</a>`, 390)
	list = r.Paint(nil)
	if len(list.Cursors) != 1 {
		t.Errorf("%v for one line", list.Cursors)
	}
}

// A link ignores the mouse only where nothing that takes clicks is in the way
// up to it, and stays in the list for the keyboard.
func TestInertLinks(t *testing.T) {
	for page, want := range map[string]bool{
		`<a href=/>text</a>`:                                                                   false,
		`<a href=/ style="pointer-events:none">text</a>`:                                       true,
		`<div style="pointer-events:none"><a href=/><b>text</b></a></div>`:                     true,
		`<a href=/><b style="pointer-events:none">text</b></a>`:                                false,
		`<a href=/ style="pointer-events:none"><b style="pointer-events:auto">text</b></a>`:    false,
		`<div style="pointer-events:none"><a href=/ style="pointer-events:all">text</a></div>`: false,
	} {
		doc, err := html.ParseAt([]byte(page), &url.URL{Scheme: "https", Host: "example.com"})
		if err != nil {
			t.Fatal(err)
		}
		p := layout.Prepared{Page: &doc}
		list, err := p.Layout(390)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Links) != 1 || list.Links[0].Inert != want {
			t.Errorf("%s: %v", page, list.Links)
			continue
		}
		if hit := list.HitTest(list.Links[0].Bounds.Min); (hit == nil) != want {
			t.Errorf("%s: hit %v", page, hit)
		}
	}
}

// Text is joined to what is before it only when no space is between them.
func TestJoinedText(t *testing.T) {
	r, _ := lay(t, `<p>some plain <b>bold</b>ly<wbr>! (<code style="padding:4px">x</code>) <i style="display:inline-block">a</i>b<p>next`, 600)
	got := ""
	for _, c := range r.Paint(nil).Commands {
		if c.Text == "" {
			continue
		}
		if !c.Joined {
			got += " "
		}
		got += c.Text
	}
	if want := " some plain boldly! (x) a b next"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
