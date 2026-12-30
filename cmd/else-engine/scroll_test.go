package main

import (
	"image"
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

func TestHorizontalScroll(t *testing.T) {
	page, err := html.ParseAt([]byte(`<style>body{margin:0}pre{width:100px;overflow-x:auto;margin:0}</style>
 <pre><a href="/first">Start</a>                         <a href="/last">End</a></pre><pre>Short</pre><pre style="overflow:hidden">This overflows without scrolling</pre>`), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	e := engine{generation: 1, prepared: &layout.Prepared{Page: &page}}
	defer e.painter.Close()
	r := request{Type: "layout", RequestID: 1, Generation: 1, Width: 390, Viewport: 300, Scale: 1, Zoom: 1}
	first, err := e.layoutReply(r)
	if err != nil || len(first.Scrollers) != 1 || len(first.Links) != 1 || first.Links[0].Text != "https://example.invalid/first" {
		t.Fatalf("initial %v %v %v", first.Scrollers, first.Links, err)
	}
	box := first.Scrollers[0]
	if box.Bounds.Dx() != 100 || box.Max.X <= 0 || box.Max.Y != 0 {
		t.Fatal(box)
	}
	r.Scrolled = map[int]image.Point{box.ID: image.Pt(1<<20, 0)}
	last, err := e.layoutReply(r)
	if err != nil || last.LayoutID == first.LayoutID || len(last.Scrollers) != 1 || last.Scrollers[0].Offset != box.Max || len(last.Links) != 1 || last.Links[0].Text != "https://example.invalid/last" || last.Links[0].Bounds.Max.X != 100 {
		t.Fatalf("scrolled %v %v %v", last.Scrollers, last.Links, err)
	}
	r.Scrolled = nil
	reset, err := e.layoutReply(r)
	if err != nil || len(reset.Links) != 1 || reset.Links[0].Bounds != first.Links[0].Bounds {
		t.Fatal("scroll reset", err)
	}
}
