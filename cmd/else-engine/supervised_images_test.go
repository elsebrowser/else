package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func TestImageAndFontPrefetchLimit(t *testing.T) {
	var wire bytes.Buffer
	l := remoteLoader{serial: 1, pipe: rendererpipe.Pipe{In: &wire, Out: &wire}}
	var queue []resource.Transfer
	for i := range resource.MaxResourceRequests - 1 {
		u, _ := url.Parse(fmt.Sprintf("https://example.org/%d.jpg", i))
		queue = append(queue, resource.Transfer{Kind: resource.Image, URL: u})
	}
	font, _ := url.Parse("https://example.org/page.woff2")
	extra, _ := url.Parse("https://example.org/extra.jpg")
	queue = append(queue, resource.Transfer{Kind: resource.Font, URL: font}, resource.Transfer{Kind: resource.Image, URL: extra})
	l.Prefetch(t.Context(), queue)
	m, _, err := l.pipe.Receive(rendererpipe.MaxHeader, 0)
	if err != nil || m.Type != "prefetch" || len(m.Checks) != resource.MaxResourceRequests || m.Checks[len(m.Checks)-1] != rendererpipe.AssetKey(font, resource.Font) {
		t.Fatalf("prefetch batch %q with %d entries, want %d ending with font: %v", m.Type, len(m.Checks), resource.MaxResourceRequests, err)
	}
}

func TestSupervisedImageOverlap(t *testing.T) {
	var requests atomic.Int32
	const want = 4
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<link rel="stylesheet" href="/css/page.css">
				<img src="/a.svg"><img src="/b.svg"><img src="/a.svg#again">
				<div>Menu</div><div>Search</div><aside>Hidden</aside>`)
			return
		case "/css/page.css":
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, `div {background-image:url(bg.svg)}
				div::before {content:"";mask-image:url(icon.svg)}
				aside {display:none;background-image:url(hidden.svg)}`)
			return
		case "/a.svg", "/b.svg", "/css/bg.svg", "/css/icon.svg":
		default:
			t.Errorf("unexpected image %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if requests.Add(1) == want {
			close(ready)
		}
		select {
		case <-ready:
		case <-time.After(3 * time.Second):
			t.Error("HTML and CSS images did not download together")
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg width="10" height="10" xmlns="http://www.w3.org/2000/svg"/>`)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Width: 480, Viewport: 300, Scale: 1}
	if err := json.NewEncoder(&in).Encode(r); err != nil {
		t.Fatal(err)
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	h, _ := readFrame(t, bufio.NewReader(&out))
	if h.Type != "layout" || requests.Load() != want {
		t.Fatalf("got %s %s, %d image requests", h.Type, h.Text, requests.Load())
	}
}

func TestSupervisedScrollImages(t *testing.T) {
	var requests atomic.Int32
	both := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<img width=40 height=30 src="/lead.svg">
				<div style="height:2500px"></div>
				<img loading=eager width=40 height=30 src="/far.svg">
				<img style="width:40px;height:30px;opacity:0" src="/transparent.svg">
				<div style="position:relative;width:200px;height:100px">
					<img loading=lazy style="position:absolute;width:100%;height:100%" src="/cover.svg">
					<img loading=lazy style="position:absolute;width:100%;height:auto" src="/auto.svg">
				</div>
				<img loading=lazy style="width:100%;height:100%" src="/flow.svg">
				<img src="/intrinsic.svg"><div style="height:900px"></div>`)
			return
		}
		if r.URL.Path == "/far.svg" || r.URL.Path == "/transparent.svg" {
			if requests.Add(1) == 2 {
				close(both)
			}
			select {
			case <-both:
			case <-time.After(3 * time.Second):
				t.Error("distant images did not download together")
			}
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg width="60" height="60" xmlns="http://www.w3.org/2000/svg"/>`)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	for i, top := range []int{0, 0, 2200, 0} {
		r := request{Type: "layout", RequestID: int64(2*i + 1), Generation: 1, Initial: i == 0, PreviewVideos: i == 1,
			Native: true, FixedLayers: true, Staged: true, Width: 480, Viewport: 400, Scale: 1, URL: srv.URL, Top: top}
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		r.Type, r.RequestID = "network", r.RequestID+1
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	var height int
	for i, want := range []int{1, 5, 8, 8} {
		h, _ := readFrame(t, rd)
		if i == 1 {
			height = h.DocumentHeight
			if !h.ScrollDependent || h.StableScroll == nil || h.StableScroll[1] >= 2200 {
				t.Fatalf("missing scroll trigger: %v", h.StableScroll)
			}
		}
		if h.Type != "layout" || i > 0 && h.DocumentHeight != height || h.ResourcesPending != (i == 0) {
			t.Fatalf("step %d: %s height %d pending %v %s", i, h.Type, h.DocumentHeight, h.ResourcesPending, h.Text)
		}
		_, data := readFrame(t, rd)
		var network []ipc.RequestInfo
		if err := json.Unmarshal(data, &network); err != nil || len(network) != want {
			t.Fatalf("step %d: %s, want %d requests", i, data, want)
		}
		for _, req := range network {
			if i < 2 && req.URL == srv.URL+"/cover.svg" {
				t.Fatal("fetched distant cover before scrolling")
			}
		}
	}
	if requests.Load() != 2 {
		t.Fatal("unexpected distant image requests", requests.Load())
	}
}

func TestSupervisedImageBudget(t *testing.T) {
	u, err := url.Parse("https://example.invalid/image.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, remaining := range []int{123, 2 * content.MaxImagePixels} {
		var requests, replies bytes.Buffer
		peer := rendererpipe.Pipe{In: &requests, Out: &replies}
		l := remoteLoader{serial: 1, pipe: rendererpipe.Pipe{In: &replies, Out: &requests}}
		if err := peer.Send(rendererpipe.Message{Type: "resource", Serial: 1, URL: u.String()}, nil); err != nil {
			t.Fatal(err)
		}
		doc := l.LoadImage(t.Context(), u, remaining)
		req, _, err := peer.Receive(1024, 0)
		if err != nil || doc == nil || req.Pixels != min(remaining, content.MaxImagePixels) {
			t.Fatalf("remaining %d, sent %d: %v", remaining, req.Pixels, err)
		}
		if l.LoadImage(t.Context(), u, 0) != doc || requests.Len() != 0 {
			t.Fatal("cached image consumed another request")
		}
	}
}

func TestSupervisedFormats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/article.md" {
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprint(w, "# Reader\n\nVisible")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<link rel="alternate" type="text/markdown" href="/article.md"><p id="top">Original</p>`)
	}))
	defer srv.Close()
	var input, output bytes.Buffer
	enc := json.NewEncoder(&input)
	r := request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL + "/", Width: 480, Scale: 1, Native: true, Geometry: binaryGeometry}
	r.ReaderCSS = new("h1, #top { display: none }")
	for i, format := range []string{"", "MD", "MD", "TXT", "HTML", "MD", ""} {
		if i == 5 {
			r.ReaderCSS = nil
		}
		if i != 2 {
			r.Generation++
		}
		if i == 6 {
			r.URL += "#top"
		}
		r.Width++
		r.RequestID++
		r.Format = format
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &input, &output, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&output)
	for i, want := range []string{"Original", "Visible", "Visible", "Original", "Original", "Reader", "Original"} {
		h, data := readFrame(t, rd)
		if want == "Visible" && bytes.Contains(data, []byte("Reader")) {
			t.Error("custom Markdown style not applied")
		}
		if h.Type != "layout" || !bytes.Contains(data, []byte(want)) || strings.Join(h.Formats, ",") != "HTML,MD,TXT" || h.Back != (i == 6) {
			t.Fatalf("view %d: %+v", i, h)
		}
	}
}

// The fixture renderer runs in a different process. It must receive both
// format negotiation and the decoded pixels from the supervisor.
type fixtureImages struct{ calls, width int }

func (*fixtureImages) Formats() []string { return []string{"image/avif"} }

// A shrunk picture reaches the renderer with its own size.
func TestSupervisedShrunkImage(t *testing.T) {
	prev := content.NativeImages
	decoder := new(fixtureImages)
	content.NativeImages = decoder
	defer func() { content.NativeImages = prev }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			w.Header().Set("Content-Type", "image/avif")
			io.WriteString(w, "large")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>body{margin:0}img{display:block}</style><img src="/large">`)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	json.NewEncoder(&in).Encode(request{Type: "layout", Generation: 1, RequestID: 1, URL: srv.URL + "/", Width: 400, Scale: 2, Viewport: 240})
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	h, _ := readFrame(t, bufio.NewReader(&out))
	if h.Type != "layout" || h.DocumentHeight != 3000 || decoder.calls != 1 || decoder.width != 800 {
		t.Fatalf("%s %s, height %d, calls %d, width %d", h.Type, h.Text, h.DocumentHeight, decoder.calls, decoder.width)
	}
}

// JPEG remains a built-in format. A helper can return scaled pixels for one
// picture and leave the next one's original bytes to the renderer.
func TestSupervisedJPEG(t *testing.T) {
	prev := content.NativeImages
	decoder := new(fixtureImages)
	content.NativeImages = decoder
	defer func() { content.NativeImages = prev }()
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, image.NewGray(image.Rect(0, 0, 4000, 3000)), nil); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<style>body{margin:0}img{display:block}</style><img src="/large.jpg"><img src="/fallback.jpg">`)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(picture.Bytes())
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	json.NewEncoder(&in).Encode(request{Type: "layout", Generation: 1, RequestID: 1, URL: srv.URL + "/", Width: 400, Scale: 2, Viewport: 240})
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	h, _ := readFrame(t, bufio.NewReader(&out))
	if h.Type != "layout" || h.DocumentHeight != 6000 || decoder.calls != 2 || decoder.width != 800 {
		t.Fatalf("%s %s, height %d, calls %d, width %d", h.Type, h.Text, h.DocumentHeight, decoder.calls, decoder.width)
	}
}

type countingFormats struct {
	fixtureImages
	checks atomic.Int32
}

func (f *countingFormats) Formats() []string {
	f.checks.Add(1)
	return f.fixtureImages.Formats()
}

func TestSupervisedImageAccept(t *testing.T) {
	prev := content.NativeImages
	decoder := new(countingFormats)
	content.NativeImages = decoder
	defer func() { content.NativeImages = prev }()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<picture><source media="(min-width:900px)" type="image/avif" srcset="/unused"><img src="/logo"></picture><img src="/missing">`)
			return
		}
		if got := r.Header.Get("Accept"); got != "image/png, image/jpeg, image/webp, image/svg+xml, image/avif, image/jxl, image/heic, image/gif, image/bmp, image/vnd.microsoft.icon, image/x-icon, image/tiff" {
			t.Errorf("image Accept = %q", got)
		}
		hits.Add(1)
		switch r.URL.Path {
		case "/logo":
			w.Header().Set("Content-Type", "image/svg+xml")
			io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18"><rect width="18" height="18" fill="red"/></svg>`)
		case "/missing":
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	if err := json.NewEncoder(&in).Encode(request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL + "/", Width: 320, Scale: 1, Viewport: 240}); err != nil {
		t.Fatal(err)
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	h, _ := readFrame(t, bufio.NewReader(&out))
	if h.Type != "layout" || hits.Load() != 2 || decoder.checks.Load() != 0 || decoder.calls != 0 {
		t.Fatalf("%s %s, requests %d, checks %d, native decodes %d", h.Type, h.Text, hits.Load(), decoder.checks.Load(), decoder.calls)
	}
}

func TestSupervisedMediaAndFilters(t *testing.T) {
	prev := content.NativeImages
	decoder := new(fixtureImages)
	content.NativeImages = decoder
	defer func() { content.NativeImages = prev }()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<style>body{margin:0}img{display:block}</style><div class="a-ad" style="height:140px">visible on loopback</div>`)
			// Exercise two policy batches and a non-blocked image in the final batch.
			fmt.Fprint(w, strings.Repeat(`<img width="10" height="10" src="/ads/banners/x.png">`, 70))
			fmt.Fprint(w, `<picture><source type="image/avif" srcset="/red"><img src="/fallback"></picture>`)
		case "/red":
			hits.Add(1)
			if !strings.Contains(r.Header.Get("Accept"), "image/avif") {
				t.Error("missing AVIF negotiation")
			}
			w.Header().Set("Content-Type", "image/avif")
			io.WriteString(w, "fixture")
		default:
			t.Errorf("unexpected request %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	enc.Encode(request{Type: "load", Generation: 1, RequestID: 1, URL: srv.URL + "/", Width: 320, Scale: 1, Viewport: 240})
	enc.Encode(request{Type: "digest", Generation: 1, RequestID: 2})
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(&out)
	h, data := readFrame(t, reader)
	// EasyList exempts loopback from generic hiding. The 140px box stays
	// visible, but the 70 network-blocked image slots must collapse.
	row := bytes.Index(data, []byte{255, 0, 0, 255, 255, 0, 0, 255}) / (320 * 4)
	if h.Type != "rgba" || row < 140 || row > 200 || hits.Load() != 1 || decoder.calls != 1 {
		t.Fatalf("unexpected image row %d: %s %s, hits %d, calls %d", row, h.Type, h.Text, hits.Load(), decoder.calls)
	}
	h, data = readFrame(t, reader)
	var view sourceView
	if h.Type != "digest" || json.Unmarshal(data, &view) != nil || len(view.Text) != 64 {
		t.Fatal("missing source digest")
	}
}

func TestSupervisedResponsiveImages(t *testing.T) {
	address, hits := responsivePicture(t)
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	r := request{Type: "layout", Generation: 1, URL: address, Native: true, Staged: true, FixedLayers: true, Viewport: 400}
	for i, view := range [][2]int{{390, 1}, {390, 2}, {390, 3}, {800, 1}, {390, 1}} {
		r.RequestID, r.Width, r.Scale = int64(i+1), view[0], view[1]
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for _, id := range []int64{1, 2, 2, 3, 4} {
		h, _ := readFrame(t, rd)
		if h.Type != "layout" || h.LayoutID != id {
			t.Fatalf("expected layout %d, got %s %d %s", id, h.Type, h.LayoutID, h.Text)
		}
	}
	if hits.small.Load() != 1 || hits.large.Load() != 1 || hits.wide.Load() != 1 {
		t.Fatal("unexpected candidate requests", hits.small.Load(), hits.large.Load(), hits.wide.Load())
	}
}

func TestSupervisedPreloadWhileResolvingCSS(t *testing.T) {
	var lead, fonts atomic.Int32
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<link rel=stylesheet href=/style><link rel=preload as=font href=/local><link rel=preload as=font href=/face><img src=/small srcset="/large 2x" fetchpriority=high>`)
		case "/style":
			select {
			case <-ready:
			case <-time.After(3 * time.Second):
				t.Error("lead image waited for CSS")
				return
			}
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, `@font-face{font-family:Probe;src:url(/face)}@font-face{font-family:Inter;src:url(/local)}html{font-family:Inter}body{font-family:Probe}`)
		case "/large":
			if lead.Add(1) == 1 {
				close(ready)
			}
			w.Header().Set("Content-Type", "image/svg+xml")
			io.WriteString(w, `<svg width="16" height="16"/>`)
		case "/face":
			fonts.Add(1)
			http.NotFound(w, r)
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	h, err := newTab(t).layoutReply(request{RequestID: 1, Generation: 1, URL: server.URL, Width: 390, Scale: 2})
	if err != nil || h.Type != "layout" || lead.Load() != 1 || fonts.Load() != 1 {
		t.Fatal(err, h.Type, lead.Load(), fonts.Load())
	}
}

func TestSupervisedGIFAndPictureFallback(t *testing.T) {
	prev := content.NativeImages
	defer func() { content.NativeImages = prev }()
	var red bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.RGBA{255, 0, 0, 255}})
	if err := gif.Encode(&red, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, sources string
		native        int
		wantGIF       bool
	}{
		{"GIF", `<source type="image/gif" srcset="/red">`, 0, true},
		{"rejected AVIF", `<source type="image/avif" srcset="/bad"><source type="image/gif" srcset="/red">`, 1, true},
		{"rejected sources", `<source type="image/avif" srcset="/bad"><source type="image/heic" srcset="/bad2">`, 2, true},
		{"missing resource", `<source type="image/avif" srcset="/missing">`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decoder := new(countingFormats)
			content.NativeImages = decoder
			var gifs atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `<picture>%s<img src="/fallback"></picture>`, tc.sources)
				case "/bad", "/bad2":
					typ := "image/avif"
					if r.URL.Path == "/bad2" {
						typ = "image/heic"
					}
					w.Header().Set("Content-Type", typ)
					io.WriteString(w, "reject")
				case "/red", "/fallback":
					if r.URL.Path == "/fallback" && strings.Contains(tc.sources, "/red") {
						t.Error("skipped GIF source")
					}
					gifs.Add(1)
					w.Header().Set("Content-Type", "image/gif")
					w.Write(red.Bytes())
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			var in, out bytes.Buffer
			json.NewEncoder(&in).Encode(request{Type: "load", Generation: 1, RequestID: 1, URL: srv.URL + "/", Width: 320, Scale: 1, Viewport: 240})
			if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
				t.Fatal(err)
			}
			h, data := readFrame(t, bufio.NewReader(&out))
			painted := bytes.Contains(data, bytes.Repeat([]byte{255, 0, 0, 255}, 4))
			if h.Type != "rgba" || painted != tc.wantGIF || (gifs.Load() == 1) != tc.wantGIF || decoder.checks.Load() != 0 || decoder.calls != tc.native {
				t.Fatalf("%s %s, red=%v GIF requests=%d checks=%d native=%d", h.Type, h.Text, painted, gifs.Load(), decoder.checks.Load(), decoder.calls)
			}
		})
	}
}
