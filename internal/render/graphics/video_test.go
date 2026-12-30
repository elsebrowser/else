package graphics

import (
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestVisibleVideoPreviews(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.jpg" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/media/clip.mp4" && r.URL.Path != "/media/later.mov" {
			t.Errorf("unexpected request %s", r.URL)
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "video/mp4")
		w.Write([]byte("movie"))
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL + "/media/index.html")
	page, err := html.ParseAt([]byte(`<style>body{margin:0}video{display:block;width:120px;height:60px;object-fit:cover}</style>
    <video preload="none"><source src="wrong.webm" type="video/webm"><source src="wide.mp4" media="(min-width:800px)">
    <source src="clip.mp4" type='video/mp4; codecs="avc1"'></video>
    <video src="clip.mp4#t=0"></video>
    <video poster="/missing.jpg" src="poster.mp4"></video>
    <video src="fallback.mp4"><img src="/missing.jpg"></video>
    <video style="display:none" src="hidden.mp4"></video>
    <video style="visibility:hidden" src="invisible.mp4"></video>
    <div style="height:900px"></div><video src="later.mov"></video>`), base)
	if err != nil {
		t.Fatal(err)
	}
	page.Scripted = true // so that no controls are painted over the frames
	d := Display{Width: 400, Height: 400, Density: 1, OnDemand: true}
	p, finish, u, err := PrepareStaged(t.Context(), client.New(), &page, d, true)
	if err != nil {
		t.Fatal(err)
	}
	if finish != nil {
		finish(t.Context())
	}
	before, err := p.Layout(400)
	if err != nil || hits.Load() != 0 {
		t.Fatal(err, hits.Load())
	}
	decodes := 0
	red := color.RGBA{255, 0, 0, 255}
	decode := func(_ context.Context, b []byte) image.Image {
		if string(b) != "movie" {
			t.Fatal("wrong body")
		}
		decodes++
		frame := image.NewRGBA(image.Rect(0, 0, 40, 40))
		draw.Draw(frame, frame.Bounds(), image.NewUniform(red), image.Point{}, draw.Src)
		return frame
	}
	// Starting below both clips should trigger a snapshot on the first
	// pixel of the second clip when scrolling back up.
	d.Top = 120
	span, targets := u.VisibleVideos(p, before, d)
	if span == nil || *span != [2]int{120, 800} || len(targets) != 0 {
		t.Fatal(span, len(targets))
	}
	d.Top = 119
	span, targets = u.VisibleVideos(p, before, d)
	if span == nil || *span != [2]int{60, 800} || len(targets) != 1 {
		t.Fatal(span, len(targets))
	}
	d.Top = 0
	span, targets = u.VisibleVideos(p, before, d)
	if span == nil || *span != [2]int{0, 800} || len(targets) != 2 {
		t.Fatal(span, len(targets))
	}
	if got := u.LoadVideoPreviews(t.Context(), p, targets, decode); got != 2 || decodes != 1 || hits.Load() != 1 {
		t.Fatal(got, decodes, hits.Load())
	}
	after, err := p.Layout(400)
	if err != nil || before.Bounds != after.Bounds {
		t.Fatal("video reflow", err)
	}
	canvas, err := raster.Paint(after, image.Rect(0, 0, 120, 120), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, pt := range []image.Point{{2, 2}, {110, 110}} {
		if got := canvas.Image.RGBAAt(pt.X, pt.Y); got != red {
			t.Fatal(pt, got)
		}
	}
	d.Top = 800
	_, targets = u.VisibleVideos(p, after, d)
	if got := len(targets); got != 0 || hits.Load() != 1 {
		t.Fatal("repeat", got, hits.Load())
	}
	d.Top = 801
	_, targets = u.VisibleVideos(p, after, d)
	if len(targets) != 1 {
		t.Fatal("expected one visible movie", len(targets))
	}
	fail := func(context.Context, []byte) image.Image { decodes++; return nil }
	if got := u.LoadVideoPreviews(t.Context(), p, targets, fail); got != 0 || decodes != 2 || hits.Load() != 2 {
		t.Fatal("scroll", got, decodes, hits.Load())
	}
	for _, top := range []int{801, 0, 1100} {
		d.Top = top
		if span, targets := u.VisibleVideos(p, after, d); span != nil || len(targets) != 0 {
			t.Fatal("rescheduled failed decode", span, len(targets))
		}
	}
}

// movieHeader is the start of a movie that is shown at the given size.
func movieHeader(w, h int) []byte {
	box := func(kind string, body []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(body)+8))
		return append(append(b, kind...), body...)
	}
	track := func(w, h int) []byte {
		b := make([]byte, 84)
		binary.BigEndian.PutUint32(b[40:], 1<<16)
		binary.BigEndian.PutUint32(b[76:], uint32(w)<<16)
		binary.BigEndian.PutUint32(b[80:], uint32(h)<<16)
		return box("trak", box("tkhd", b))
	}
	return append(box("ftyp", []byte("isom\x00\x00\x00\x00")), box("moov", append(track(0, 0), track(w, h)...))...)
}

// The size of a video below the screen is known before its frame is loaded.
func TestVideoSizeBeforeFrame(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1); r.URL.Path != "/a.mp4" || r.Header.Get("Range") == "" {
			t.Errorf("unexpected request %s %q", r.URL, r.Header.Get("Range"))
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusPartialContent)
		w.Write(movieHeader(1920, 1080))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	page, err := html.ParseAt([]byte(`<style>body{margin:0}video{display:block;width:100%;height:100%}</style><div style="height:2000px"></div>
	<div id=a><video src="a.mp4"></video></div><video src="b.mp4" preload="none"></video><video src="c.mp4" style="height:90px"></video>`), u)
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 320, Height: 400, Density: 1, OnDemand: true}
	p, finish, updates, err := PrepareStaged(t.Context(), client.New(), &page, d, true)
	if err != nil || finish == nil || !finish(t.Context()) {
		t.Fatal("no size loaded", err)
	}
	l, err := p.Layout(320)
	if err != nil || hits.Load() != 1 || l.Bounds.Dy() != 2000+180+150+90 {
		t.Fatal(err, hits.Load(), l.Bounds)
	}
	// Its frame is still wanted when it is scrolled into view.
	d.Top = 1700
	if _, targets := updates.VisibleVideos(p, l, d); len(targets) != 1 {
		t.Fatal(len(targets))
	}
}
