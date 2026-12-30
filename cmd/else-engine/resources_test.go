package main

import (
	"bytes"

	"io"

	"net/http"
	"net/http/httptest"

	"sync/atomic"
	"testing"
)

type pictureRequests struct{ pages, small, large, wide atomic.Int32 }

func responsivePicture(t *testing.T) (string, *pictureRequests) {
	t.Helper()
	var hits pictureRequests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			hits.pages.Add(1)
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<picture><source media="(min-width:1000px)" srcset="/missing"><source media="(min-width:700px)" srcset="/wide"><img src="/small" srcset="/large 2x"></picture>`)
			return
		case "/missing":
			http.NotFound(w, r)
			return
		case "/small":
			hits.small.Add(1)
		case "/large":
			hits.large.Add(1)
		case "/wide":
			hits.wide.Add(1)
		default:
			t.Error(r.URL)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="80" height="40"><rect width="80" height="40"/></svg>`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

func TestResponsiveImagesAcrossLayouts(t *testing.T) {
	address, hits := responsivePicture(t)
	e := newTab(t)

	r := request{Type: "layout", Generation: 1, URL: address, Width: 390, Scale: 1, Zoom: 1}
	render := func() int64 {
		t.Helper()
		r.RequestID++
		h, err := e.layoutReply(r)
		if err != nil {
			t.Fatal(err)
		}
		return h.LayoutID
	}
	a := render()
	if hits.small.Load() != 1 || hits.large.Load() != 0 {
		t.Fatal("wrong initial candidate")
	}
	r.Scale = 2
	b := render()
	if a == b || hits.large.Load() != 1 {
		t.Fatal("scale change failed to replace image")
	}
	r.Scale = 3
	if render() != b {
		t.Fatal("unchanged candidate invalidated layout")
	}
	r.Width = 800
	render()
	if hits.wide.Load() != 1 {
		t.Fatal("missed picture breakpoint")
	}
	sample := func(id int64) []byte {
		h, data, err := e.render(request{Type: "tile", RequestID: 100, LayoutID: id, Scale: r.Scale, TileSize: 256})
		if err != nil || h.Type != "tile" {
			t.Fatal(err)
		}
		return data
	}
	previous := sample(render())
	r.Width = 1100
	if !bytes.Equal(sample(render()), previous) {
		t.Fatal("failed replacement lost the displayed image")
	}
	r.Width = 390
	r.Scale = 1
	base := render()
	r.Zoom = 1.25
	if render() == base {
		t.Fatal("zoom ignored")
	}
	if hits.pages.Load() != 1 || hits.small.Load() != 1 || hits.large.Load() != 1 || hits.wide.Load() != 1 {
		t.Fatal("unexpected requests", hits.pages.Load(), hits.small.Load(), hits.large.Load(), hits.wide.Load())
	}
}

func TestScrollLoadsDistantImages(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/far" {
			hits.Add(1)
			w.Header().Set("Content-Type", "image/svg+xml")
			io.WriteString(w, `<svg width="30" height="20"><rect width="30" height="20"/></svg>`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<div style="height:2500px">Lead</div><img src=/far loading=lazy width=30 height=20><div style="height:1200px">End</div>`)
	}))
	defer srv.Close()
	e := newTab(t)

	r := request{Type: "layout", RequestID: 1, Generation: 1, Staged: true, FixedLayers: true, Native: true, Width: 390, Viewport: 400, Scale: 1, Zoom: 1, URL: srv.URL}
	layout := func(top int) event {
		t.Helper()
		r.Top = top
		r.RequestID++
		h, err := e.layoutReply(r)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := layout(0)
	if first.ResourcesPending {
		first = layout(0)
	}
	if hits.Load() != 0 || !first.ScrollDependent || first.StableScroll == nil || first.StableScroll[1] >= 2100 {
		t.Fatalf("hits %d, span %v", hits.Load(), first.StableScroll)
	}
	if next := layout(100); next.LayoutID != first.LayoutID || hits.Load() != 0 {
		t.Fatal("reloaded within stable range")
	}
	next := layout(2000)
	if hits.Load() != 1 || next.LayoutID == first.LayoutID || next.DocumentHeight != first.DocumentHeight {
		t.Fatal(hits.Load(), next.LayoutID, next.DocumentHeight, first.DocumentHeight)
	}
	layout(0)
	layout(2200)
	if hits.Load() != 1 {
		t.Fatal(hits.Load())
	}
}
