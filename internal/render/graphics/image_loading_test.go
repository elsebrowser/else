package graphics

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestPictures(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 200))); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/photo" {
			t.Error(r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(buf.Bytes())
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<style>body{margin:0}img{max-width:100%}</style><a href="/go"><img src="photo"></a><img src="photo#again" height="10"><div style="display:none"><img src="/hidden"></div><img alt="fallback">`), u)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := Prepare(context.Background(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	l, err := prepared.Layout(200)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 || len(prepared.Images) != 2 || l.Commands[1].Bounds != image.Rect(0, 0, 200, 100) || l.Commands[2].Bounds.Size() != image.Pt(20, 10) || l.HitTest(image.Pt(5, 5)) == nil || l.Commands[3].Text != "fallback" {
		t.Fatal(hits.Load(), l)
	}
	for _, doc := range []content.Document{{MediaType: "image/png", Body: []byte("bad")}, {MediaType: "image/jpeg", Body: buf.Bytes()}, {MediaType: "image/png", Body: buf.Bytes()}} {
		budget := 79999
		// One that is only too large keeps its size.
		img := decode(t.Context(), &doc, &budget, 800)
		_, blank := img.(content.Blank)
		if large := doc.MediaType == "image/png" && string(doc.Body) != "bad"; blank != large || !blank && img != nil || budget != 79999 {
			t.Fatal("invalid or oversized image accepted", img)
		}
	}
}

func TestResponsiveMenuIcon(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/nav.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte(`body{margin:0}nav{display:flex;height:56px;align-items:center;justify-content:flex-end}
 button{background:no-repeat center/2rem url('Menu.svg');border:0;width:40px;height:40px;margin:auto 16px}
 @media only screen and (min-width:57.7rem){button{display:none}}`))
		case "/assets/Menu.svg":
			hits.Add(1)
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg width="24" height="24"><rect width="24" height="24" fill="red"/></svg>`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<link rel="stylesheet" href="/assets/nav.css"><nav><button aria-label="Open navigation"></button></nav>`), u)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{390, 1280} {
		prep, err := PrepareWidth(t.Context(), client.New(), &p, width)
		if err != nil {
			t.Fatal(err)
		}
		list, err := prep.Layout(width)
		if err != nil {
			t.Fatal(err)
		}
		if width == 390 {
			if len(list.Commands) != 2 || list.Commands[1].Image == nil || list.Commands[1].Bounds != image.Rect(338, 12, 370, 44) {
				t.Fatal(list.Commands)
			}
		} else if len(list.Commands) != 1 {
			t.Fatal("desktop menu icon visible")
		}
	}
	if hits.Load() != 1 {
		t.Fatal(hits.Load())
	}
}

func tinyWebP(t testing.TB) []byte {
	t.Helper()
	// A 4 by 2 lossless WebP.
	data, err := base64.StdEncoding.DecodeString("UklGRjoAAABXRUJQVlA4TC4AAAAvA0AAAD9AIEBRPPV/hhEE2bahbSc9QbZtaNtRP/+5fzcPgQAZW9CiRYuI/gc2")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPictureSourcesAndWebP(t *testing.T) {
	data := tinyWebP(t)
	for _, tc := range []struct {
		width int
		want  string
	}{{390, "/small"}, {1280, "/large"}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.want {
				t.Errorf("requested %s, want %s", r.URL.Path, tc.want)
			}
			w.Header().Set("Content-Type", "image/webp")
			w.Write(data)
		}))
		u, _ := url.Parse(srv.URL)
		page, err := html.ParseAt([]byte(`<picture><source type="image/avif" srcset="unsupported"><source media="(max-width:734px)" srcset="small, retina 2x"><source srcset="large 1x, retina 2x"><img alt=""></picture>`), u)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := PrepareWidth(t.Context(), client.New(), &page, tc.width)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if img := prepared.Images[page.Images[0].Node]; img == nil || img.Bounds().Size() != image.Pt(4, 2) {
			t.Fatal(img)
		}
	}
	for _, body := range [][]byte{data[:10], data} {
		budget := 7
		img := decode(t.Context(), &content.Document{MediaType: "image/webp", Body: body}, &budget, 800)
		if _, blank := img.(content.Blank); blank != (len(body) == len(data)) || !blank && img != nil || budget != 7 {
			t.Fatal("invalid or oversized WebP accepted")
		}
	}
}

func TestResponsivePictures(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/assets/photo" {
			t.Error("unexpected request", r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 400, 200))); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	page, err := html.ParseAt([]byte(`<!doctype html><base href="/assets/"><style>body{margin:0}img{display:block}</style>
 <picture><source type="image/avif" srcset="unsupported"><source media="(min-width:800px)" srcset="wide">
 <source sizes="50vw" srcset="tiny 160w, photo 400w"><img src="fallback" sizes="100vw"></picture>
 <img srcset="photo 2x">
 <img loading="lazy" width="180" sizes="auto,100vw" srcset="tiny 120w, photo 400w, large 800w">
 <img src="photo">`), base)
	if err != nil {
		t.Fatal(err)
	}
	prep, err := PrepareWidth(t.Context(), client.New(), &page, 600)
	if err != nil {
		t.Fatal(err)
	}
	list, err := prep.Layout(600)
	if err != nil {
		t.Fatal(err)
	}
	var sizes []image.Point
	for _, c := range list.Commands {
		if c.Image != nil {
			sizes = append(sizes, c.Bounds.Size())
		}
	}
	// A picture with sizes=auto has contain: size, so its height is not from
	// its ratio but the 150px that HTML gives it.
	want := []image.Point{{300, 150}, {200, 100}, {180, 150}, {400, 200}}
	if !slices.Equal(sizes, want) || hits.Load() != 1 {
		t.Fatalf("boxes %v want %v, requests %d", sizes, want, hits.Load())
	}
}

func TestResponsiveDisplayDensity(t *testing.T) {
	for _, tc := range []struct {
		density float64
		want    string
	}{{1, "/small"}, {1.25, "/large"}, {2, "/large"}, {3, "/large"}} {
		var requests atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			if r.URL.Path != tc.want {
				t.Error(r.URL.Path, tc.want)
			}
			size := 120
			if r.URL.Path == "/large" {
				size = 240
			}
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, image.NewRGBA(image.Rect(0, 0, size, size/2)))
		}))
		u, _ := url.Parse(srv.URL)
		p, err := html.ParseAt([]byte(`<img loading="lazy" src="small" srcset="large 2x"><img loading="lazy" srcset="small 120w,large 240w" sizes="120px">`), u)
		if err != nil {
			t.Fatal(err)
		}
		prep, finish, _, err := PrepareStaged(t.Context(), client.New(), &p, Display{Width: 390, Density: tc.density}, true)
		if err != nil || finish == nil || requests.Load() != 0 || !finish(t.Context()) || requests.Load() != 1 {
			t.Fatal(err, requests.Load())
		}
		srv.Close()
		list, err := prep.Layout(390)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, cmd := range list.Commands {
			if cmd.Image != nil {
				count++
				if cmd.Bounds.Size() != image.Pt(120, 60) {
					t.Error(cmd.Bounds)
				}
			}
		}
		if count != 2 {
			t.Fatal(count)
		}
	}
}

func TestConcurrentImageStages(t *testing.T) {
	var count atomic.Int32
	ready := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stage := 0
		if r.URL.Path == "/c" || r.URL.Path == "/d" {
			stage = 1
		}
		if n := count.Add(1); n == int32(2*stage+2) {
			close(ready[stage])
		}
		select {
		case <-ready[stage]:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg width="10" height="10"><rect width="10" height="10"/></svg>`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	p, err := html.ParseAt([]byte(`<img src="/a"><img src="/b"><img loading="lazy" src="/c"><img loading="lazy" src="/d">`), u)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	prep, finish, _, err := PrepareStaged(ctx, client.New(), &p, Display{Width: 390, Density: 2}, true)
	if err != nil || finish == nil || count.Load() != 2 || len(prep.Images) != 2 {
		t.Fatal("eager stage", count.Load(), err)
	}
	if !finish(ctx) || len(prep.Images) != 4 || count.Load() != 4 {
		t.Fatal("lazy stage", count.Load(), ctx.Err())
	}
}

func TestVideoPoster(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/assets/cover.svg" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg viewBox="0 0 50 30"><rect width="50" height="30" fill="blue"/></svg>`))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL + "/assets/page")
	p, err := html.ParseAt([]byte(`<video src="movie.mp4" poster="cover.svg" width="100" autoplay></video>
	<video poster="cover.svg"><source src="other.mp4"></video>
	<video poster="cover.svg" src="movie.mp4"><picture><img src="fallback.jpg"></picture></video><video poster=" " src="blank.mp4" preload="none"></video>
	<video style="display:none" poster="hidden.svg"></video>`), u)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := Prepare(t.Context(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	list, err := prepared.Layout(400)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 || len(prepared.Images) != 3 || len(p.Images) != 5 {
		t.Fatal(hits.Load(), len(prepared.Images), len(p.Images))
	}
	for _, cmd := range list.Commands {
		if cmd.Node == p.Images[0].Node && cmd.Image != nil && cmd.Bounds.Size() == image.Pt(100, 60) {
			return
		}
	}
	t.Fatal("missing sized video poster")
}

func TestVideoFallbackImage(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/wide.png" && r.URL.Path != "/plain.png" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 50, 40))); err != nil {
			t.Error(err)
		}
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<div style="height:3000px"></div><video preload="none" style="display:block;width:250px;aspect-ratio:1.25">
	<track src="captions.vtt"><picture><source media="(min-width: 700px)" srcset="wide.png">
	<img loading="lazy" src="small.png"></picture><img src="ignored.png"></video>
	<video poster=" " src="movie.mp4"><img src="plain.png"></video>
	<video style="display:none"><img src="hidden.png"></video>`), u)
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 800, Height: 500, Density: 1, OnDemand: true}
	prepared, finish, updates, err := PrepareStaged(t.Context(), client.New(), &p, d, true)
	if err != nil {
		t.Fatal(err)
	}
	if finish != nil {
		finish(t.Context())
	}
	if hits.Load() != 0 {
		t.Fatal("offscreen video fetched early")
	}
	d.Top = 3000
	if !updates.Update(t.Context(), d) {
		t.Fatal("no previews on scroll")
	}
	video := p.Images[0].Node.Parent.Parent
	if hits.Load() != 2 || len(prepared.Images) != 2 || prepared.Images[video] == nil || prepared.Images[p.Images[2].Node.Parent] == nil {
		t.Fatal(hits.Load(), len(prepared.Images))
	}
	list, err := prepared.Layout(800)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range list.Commands {
		if cmd.Node == video && cmd.Image == prepared.Images[video] && cmd.Bounds.Size() == image.Pt(250, 200) {
			return
		}
	}
	t.Fatal("missing video fallback image")
}

// A picture that the page has no pixels left for still takes up its space.
func TestPictureOverBudget(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewGray(image.Rect(0, 0, 200, 100))); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(body.Bytes())
	}))
	defer s.Close()
	previous := MaxPagePixels
	MaxPagePixels = 25000
	defer func() { MaxPagePixels = previous }()
	u, _ := url.Parse(s.URL)
	page, err := html.ParseAt([]byte(`<style>body{margin:0}img{display:block;width:100%}</style><img src="1"><img src="2"><img src="3"><p>End`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareWidth(t.Context(), client.New(), &page, 400)
	if err != nil {
		t.Fatal(err)
	}
	blank := 0
	for _, img := range p.Images {
		if _, ok := img.(content.Blank); ok {
			blank++
		}
	}
	l, err := p.Layout(400)
	if err != nil || len(p.Images) != 3 || blank != 2 || l.Bounds.Dy() < 600 {
		t.Fatal(err, len(p.Images), blank, l.Bounds)
	}
}

// A picture over the limit for one keeps its size, but only the pixels that
// the window can show.
func TestLargePictureShrinks(t *testing.T) {
	large := image.NewGray(image.Rect(0, 0, 4000, 3000))
	for y := range 3000 {
		for x := 2000; x < 4000; x++ {
			large.Pix[y*large.Stride+x] = 255
		}
	}
	var body bytes.Buffer
	if err := png.Encode(&body, large); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(body.Bytes())
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	for _, src := range []string{`<img src="1">`, `<img src="1"><img src="2">`} {
		page, err := html.ParseAt([]byte(`<style>body{margin:0}img{display:block;margin-left:-1800px}</style>`+src), u)
		if err != nil {
			t.Fatal(err)
		}
		p, _, _, err := PrepareStaged(t.Context(), client.New(), &page, Display{Width: 400, Density: 2}, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, img := range p.Images {
			if img, ok := img.(content.Shrunk); !ok || img.Pixels.Rect.Size() != image.Pt(800, 600) {
				t.Fatalf("got %T %v", img, img.Bounds())
			}
		}
		l, err := p.Layout(400)
		if err != nil || l.Bounds.Dy() != 3000*len(p.Images) {
			t.Fatal(err, l.Bounds)
		}
		c, err := raster.Paint(l, image.Rect(0, 0, 400, 100), 1)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := c.Image.RGBAAt(150, 50).R, c.Image.RGBAAt(250, 50).R; a != 0 || b != 255 {
			t.Fatal("halves painted as", a, b)
		}
	}
	if size := ImageSize(t.Context(), client.New().Resources(u), u, "1"); size != image.Pt(4000, 3000) {
		t.Fatal(size)
	}
}
