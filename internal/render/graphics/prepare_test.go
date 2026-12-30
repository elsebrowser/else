package graphics

import (
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"

	"golang.org/x/image/font/gofont/gomono"
	xhtml "golang.org/x/net/html"
)

func TestLinkedSheets(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Accept") != "text/css" {
			t.Error("Accept")
		}
		switch r.URL.Path {
		case "/assets/start":
			http.Redirect(w, r, "/final", 302)
		case "/final":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			io.WriteString(w, "p{color:red;font-weight:bold}")
		case "/bad":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "p{font-size:50px}")
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<base href="/assets/"><style>p{color:black}</style><link rel="stylesheet" href="start"><link href="start" rel="stylesheet"><link href="/bad" rel="stylesheet"><link rel="alternate stylesheet" href="/skip"><link media="print" rel="stylesheet" href="/skip"><style>p{color:blue}</style><p>Hello`), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := Prepare(context.Background(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 3 || len(ready.Sheets) != 2 {
		t.Fatal(hits.Load(), ready.Sheets)
	}
	for _, doc := range ready.Sheets {
		if doc.URL.Path != "/final" {
			t.Fatal(doc.URL)
		}
	}
	l, err := ready.Layout(480)
	if err != nil {
		t.Fatal(err)
	}
	c := l.Commands[1]
	if c.Colour.B != 255 || !c.Style.Bold || c.Style.Size != 16 {
		t.Fatal(c)
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() }))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<link rel="stylesheet" href="/slow">`), u)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, client.New(), &p); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMediaResize(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/css")
		io.WriteString(w, "p{font-size:22px}@media screen and (min-width: 40em) {p{font-size:30px}}")
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<link rel="stylesheet" media="(min-width:400px)" href="/sheet"><style>@media print{p{font-size:50px}} @media(max-width:399px){p{font-size:12px}}</style><p>word`), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := PrepareWidth(context.Background(), client.New(), &p, 390)
	if err != nil {
		t.Fatal(err)
	}
	for w, want := range map[int]int{390: 12, 400: 22, 639: 22, 640: 30, 1000: 30} {
		l, err := ready.Layout(w)
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Commands[1].Style.Size; got != float64(want) {
			t.Errorf("%d: got %g want %d", w, got, want)
		}
	}
	if hits.Load() != 1 {
		t.Fatal(hits.Load())
	}
}

func TestPrepareStaticFrames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/child":
			http.Redirect(w, r, "/dir/doc", 302)
		case "/dir/doc":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<link rel=stylesheet href=child.css><iframe src="/nested"></iframe>`)
		case "/dir/child.css":
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "body{color:red}")
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL + "/parent")
	page, err := html.ParseAt([]byte(`<base href="/sub/"><iframe src="/child"></iframe><iframe srcdoc="<p>inline" src="/wrong"></iframe><iframe srcdoc="" src="/wrong"></iframe><iframe src="about:blank"></iframe><iframe sandbox srcdoc="<link rel=stylesheet href=/wrong>"></iframe>`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Frames) != 3 {
		t.Fatalf("got %d frames", len(p.Frames))
	}
	for _, frame := range p.Frames {
		if len(frame.Frames) != 0 {
			t.Error("nested frame")
		}
		switch frame.Page.BaseURL.Path {
		case "/dir/doc":
			if len(frame.Sheets) != 1 {
				t.Error("child stylesheet")
			}
		case "/sub/":
			if len(frame.Sheets) != 0 {
				t.Error("unexpected stylesheet")
			}
		default:
			t.Error(frame.Page.BaseURL)
		}
	}
}

func TestReuseScriptStyles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("refetched", r.URL) }))
	defer server.Close()
	base, _ := url.Parse(server.URL + "/book/")
	page, err := html.ParseAt([]byte(`<link rel="stylesheet" href="theme.css"><p>Sample</p>`), base)
	if err != nil {
		t.Fatal(err)
	}
	page.ScriptSheets = map[string]*content.Document{
		base.JoinPath("theme.css").String():    {URL: base.JoinPath("css/final.css"), Body: []byte(`@import "font.css";`)},
		base.JoinPath("css/font.css").String(): {URL: base.JoinPath("css/font.css"), Body: []byte("p{font-size:27px}")},
	}
	prepared, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range prepared.Styles {
		if n.Data == "p" && c.Size == 27 {
			return
		}
	}
	t.Fatal("missing imported stylesheet")
}

func TestDeferredStyles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 12, 8))); err != nil {
				t.Error(err)
			}
		case "/face":
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(gomono.TTF)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	for _, font := range []bool{false, true} {
		css := ""
		if font {
			css = `@font-face{font-family:Late;src:url(/face);font-display:swap}p{font-family:Late,go}`
		}
		page, err := html.ParseAt([]byte(`<style>html{font-family:go}`+css+`p::before{content:"test"}@media(min-width:600px){p{font-size:30px}}</style><p>Hello</p><img src="/image" loading=lazy>`), base)
		if err != nil {
			t.Fatal(err)
		}
		prepared, finish, _, err := PrepareStaged(t.Context(), client.New(), &page, Display{Width: 390, Density: 1}, true)
		if err != nil || finish == nil {
			t.Fatal(err)
		}
		var n *xhtml.Node
		for node := range page.DOM.Descendants() {
			if node.Data == "p" {
				n = node
				break
			}
		}
		before := prepared.Styles[n]
		if before.Before == nil || before.Web != nil {
			t.Fatal("initial styles")
		}
		if !finish(t.Context()) {
			t.Fatal("expected deferred change")
		}
		after := prepared.Styles[n]
		if after.Before != before.Before {
			t.Error("deferred resource rebuilt pseudo-element")
		}
		if (after.Web != nil) != font {
			t.Error("late face not bound correctly")
		}
		prepared.EnsureStyles(700)
		wide := prepared.Styles[n]
		if wide.Size != 30 || wide.Web != after.Web || wide.Before == before.Before {
			t.Fatal("resize missed media query or lost web font", wide.Size)
		}
		prepared.EnsureStyles(700)
		if prepared.Styles[n].Before != wide.Before {
			t.Fatal("unchanged width rebuilt styles")
		}
	}
}

func TestRenderStylesSkipHiddenDescendants(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
		@media (max-width: 500px) { section { display: none } }
		section:has(.child) + p { font-size: 27px }
		.child { font-size: 33px }
	</style><section><span class="child">hidden</span></section><p>visible</p>
	<div style="visibility:hidden"><b style="visibility:visible">still visible</b></div>
	<svg><g style="display:none"><rect width="5" height="5"/></g></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareWidth(t.Context(), client.New(), &page, 400)
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]*xhtml.Node{}
	for n := range page.DOM.Descendants() {
		nodes[n.Data] = n
	}
	if _, ok := p.Styles[nodes["span"]]; ok {
		t.Fatal("styled child under display:none")
	}
	for _, name := range []string{"section", "b", "rect"} {
		if _, ok := p.Styles[nodes[name]]; !ok {
			t.Fatalf("missing style for %s", name)
		}
	}
	if p.Styles[nodes["p"]].Size != 27 {
		t.Fatal("hidden child no longer participates in :has()")
	}
	p.EnsureViewport(800, 600)
	if p.Styles[nodes["span"]].Size != 33 {
		t.Fatal("missing child after resize")
	}
	p.EnsureViewport(400, 600)
	if _, ok := p.Styles[nodes["span"]]; ok {
		t.Fatal("unexpected child on narrow viewport")
	}
	p.EnsureStyles(400)
	if p.Styles[nodes["span"]].Size != 33 {
		t.Fatal("missing computed style for inspector")
	}
}

func TestSharedFrameDecodeBudget(t *testing.T) {
	const css = "body{color:green}"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/style" {
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, css)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	const src = `<link rel=stylesheet href=/style><img src=/first><iframe srcdoc='<link rel=stylesheet href=/style><img src=/second>'></iframe>`
	for _, fit := range []bool{true, false} {
		p, err := html.ParseAt([]byte(src), origin)
		if err != nil {
			t.Fatal(err)
		}
		r := client.New().Resources(origin)
		b := decodeBudget{display: Display{Width: 400, Density: 1}, css: 2 * len(css), pixels: 200}
		if !fit {
			b.css--
			b.pixels--
		}
		page, _, err := b.prepare(t.Context(), r, &p, 400, false, true, nil)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Frames) != 1 || len(page.Sheets) != 1 || len(page.Images) != 1 {
			t.Fatal("incomplete parent page")
		}
		for _, frame := range page.Frames {
			if (len(frame.Sheets) == 1) != fit || len(frame.Images) != 1 {
				t.Fatalf("fit=%v sheets=%d images=%d", fit, len(frame.Sheets), len(frame.Images))
			}
			_, blank := frame.Images[frame.Page.Images[0].Node].(content.Blank)
			if blank == fit {
				t.Errorf("fit=%v blank=%v", fit, blank)
			}
		}
		leftCSS, leftPixels := 0, 0
		if !fit {
			leftCSS, leftPixels = len(css)-1, 99
		}
		if b.css != leftCSS || b.pixels != leftPixels {
			t.Errorf("fit=%v remaining css=%d pixels=%d", fit, b.css, b.pixels)
		}
	}
}
