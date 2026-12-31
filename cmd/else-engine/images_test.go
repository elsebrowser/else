package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestPageImagesPage(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<div style="position:absolute;inset:0;z-index:5"></div><img alt="red" src="/fallback" srcset="/selected 1x"><img src="/selected">`)
			fmt.Fprint(w, `<img src="/img4" style="position:absolute;left:0;top:0;width:200px;height:100px;z-index:4">`)
			for i := range 4 {
				fmt.Fprintf(w, "<img src='/img%d'>", i)
			}
			return
		}
		w.Header().Set("Content-Type", "image/png")
		img := image.NewRGBA(image.Rect(0, 0, 8, 4))
		if r.URL.Path == "/img4" {
			png.Encode(w, img)
			return
		}
		for y := range 4 {
			for x := range 8 {
				img.Set(x, y, color.RGBA{255, 0, 0, 255})
			}
		}
		png.Encode(w, img)
	}))
	defer server.Close()
	tab := newTab(t)
	r := request{Generation: 1, Type: "load", URL: server.URL, Width: 800, Scale: 1}
	if _, _, err := tab.render(r); err != nil {
		t.Fatal(err)
	}
	before := hits.Load()
	r.Type = "images"
	for _, start := range []int{0, 5} {
		r.Node = start
		data, err := tab.inspect(r)
		if err != nil {
			t.Fatal(err)
		}
		var page imagePage
		if err := json.Unmarshal(data, &page); err != nil {
			t.Fatal(err)
		}
		if page.Total != 6 || len(page.Rows) != min(5, 6-start) {
			t.Fatalf("got %d of %d", len(page.Rows), page.Total)
		}
		row := page.Rows[0]
		if row.Width != 8 || row.Height != 4 || len(row.Pixels) != 160*96*4 || row.Pixels[160*48*4] != 255 {
			t.Fatal("invalid thumbnail")
		}
		if start == 0 && (row.Address != server.URL+"/selected" || row.Alt != "red") {
			t.Fatalf("first image %q %q", row.Address, row.Alt)
		}
	}
	r.RequestID = 1
	r.Native = true
	r.FixedLayers = true
	r.Viewport = 300
	h, err := tab.layoutReply(r)
	if err != nil || len(h.ImageRegions) == 0 {
		t.Fatalf("image regions: %v %v", h.ImageRegions, err)
	}
	if !h.ImageRegions[0].Min.In(h.ImageRegions[len(h.ImageRegions)-1]) {
		t.Fatalf("overlay missed first image: %v", h.ImageRegions)
	}
	r.Type = "imagePixels"
	r.LayoutID = h.LayoutID
	r.Pointer = &ipc.Pointer{Page: h.ImageRegions[0].Min, Fixed: image.Pt(0, -1)}
	pixels, data, err := tab.render(r)
	if err != nil || pixels.Width != 8 || pixels.Height != 4 || len(data) != 128 || data[0] != 255 || data[3] != 255 {
		t.Fatalf("covered image: %dx%d %d bytes %v", pixels.Width, pixels.Height, len(data), err)
	}
	r.LayoutID++
	if _, _, err := tab.render(r); err == nil {
		t.Fatal("accepted stale layout")
	}
	if hits.Load() != before {
		t.Fatal("inspection fetched resources")
	}
}
