package main

import (
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

// The view is told which text it can select, what goes together, the cursor
// areas and which controls ignore the mouse.
func TestInteractionGeometry(t *testing.T) {
	page, err := html.ParseAt([]byte(`<!doctype html><body style="margin:0"><p>plain</p>
<p style="user-select:none">no <b>never</b> <i style="user-select:text">yes</i></p>
<p style="-webkit-user-select:all">one <b>two</b></p>
<p style="user-select:all">three</p>
<div style="user-select:none"><p style="user-select:all">four</p></div>
<input style="pointer-events:none"><input><button style="appearance:none;background:red;user-select:none"><span>action</span></button>
<div style="position:sticky;top:0;height:20px;cursor:grab;background:red">bar</div><div style="height:2000px"></div>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{}
	defer e.painter.Close()
	e.generation = 1
	controls, err := forms.Parse(&page)
	if err != nil {
		t.Fatal(err)
	}
	e.prepared = &layout.Prepared{Page: &page, Controls: controls}
	r := request{Type: "layout", Native: true, FixedLayers: true, StickyLayers: true, RequestID: 1, Generation: 1, Width: 320, Viewport: 300, Scale: 1, Zoom: 1}
	h, _, err := e.layoutMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]run{}
	for _, part := range h.Runs {
		got[part.Text] = part
	}
	for text, inert := range map[string]bool{"plain": false, "no": false, "never": false, "yes": false, "one": false, "three": false, "four": false, "action": true} {
		if part, ok := got[text]; !ok || part.Inert != inert {
			t.Errorf("%q: found %t, inert %t", text, ok, part.Inert)
		}
	}
	if !got["one"].Paragraph || got["two"].Paragraph || !got["three"].Paragraph {
		t.Error("expected a paragraph boundary between blocks but not at inline bold text")
	}
	one, two, three := got["one"].Group, got["two"].Group, got["three"].Group
	if one == 0 || one != two || three == 0 || three == one || got["plain"].Group != 0 {
		t.Errorf("groups %d, %d, %d", one, two, three)
	}
	if len(h.Controls) != 3 || !h.Controls[0].Inert || h.Controls[1].Inert {
		t.Errorf("controls %+v", h.Controls)
	}
	// The cursor of a sticky box moves with it into its own layer.
	if fg := h.FixedLayer; fg == nil || len(fg.Cursors) != 1 || fg.Cursors[0].Text != "grab" || fg.Cursors[0].Bounds.Min.Y != fg.Runs[0].Bounds.Min.Y {
		t.Errorf("fixed layer %+v", fg)
	}
}

func TestCountParagraphsAcrossViewport(t *testing.T) {
	page, err := html.ParseAt([]byte(`<p style="width:55px">first <b>second</b> third</p>
        <p style="margin-top:2000px">last</p>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{generation: 1, prepared: &layout.Prepared{Page: &page}}
	defer e.painter.Close()
	h, _, err := e.layoutMessage(request{Type: "layout", Native: true, FixedLayers: true,
		RequestID: 1, Generation: 1, Width: 320, Viewport: 300, Scale: 1, Zoom: 1})
	if err != nil {
		t.Fatal(err)
	}
	var starts []string
	for _, part := range h.Runs {
		if part.Paragraph {
			starts = append(starts, part.Text)
		}
	}
	if len(starts) != 2 || starts[0] != "first" || starts[1] != "last" {
		t.Fatalf("paragraphs %q, runs %+v", starts, h.Runs)
	}
}
