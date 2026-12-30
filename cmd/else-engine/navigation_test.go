package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestResizeAndFollowWrappedLink(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Test article</title>", strings.Repeat("<p>Paragraph</p>", 25),
			`<a href="#end">A long link crossing several lines in a narrow window with a target near the end of this page</a>`,
			strings.Repeat("<p>Next paragraph</p>", 25), `<h2 id="end">Destination</h2>`)
	}))
	defer srv.Close()
	e := newTab(t)
	r := request{URL: srv.URL + "/", Type: "load", Scale: 2, Width: 900, Viewport: 160}
	first, _, err := e.render(r)
	if err != nil || len(first.Links) == 0 {
		t.Fatalf("initial render: %v", err)
	}
	r.Width = 320
	r.Top = first.Links[0].Bounds.Min.Y
	narrow, _, err := e.render(r)
	if err != nil || len(narrow.Links) < 2 || narrow.Top == 0 {
		t.Fatalf("resized render: %v", err)
	}
	for _, part := range narrow.Links {
		if part.Bounds.Empty() || part.Text != r.URL+"#end" || part.Group != narrow.Links[0].Group {
			t.Fatalf("lost fragment %+v", part)
		}
	}
	r.Initial = true
	r.Generation++
	r.URL = narrow.Links[1].Text
	r.Top = 0
	destination, _, err := e.render(r)
	if err != nil || destination.Target <= narrow.Top || !destination.Back || hits.Load() != 1 {
		t.Fatalf("jump: target=%d back=%v requests=%d err=%v", destination.Target, destination.Back, hits.Load(), err)
	}
}
