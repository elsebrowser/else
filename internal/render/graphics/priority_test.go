package graphics

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/layout"

	"golang.org/x/image/font/gofont/gomono"
)

func TestViewportStagesAndHints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg width="30" height="30"><rect width="30" height="30"/></svg>`))
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	src := `<link rel=preload as=image href="/unused">
 <link rel=preload as=image href="/small" imagesrcset="/small 1x, /large 2x">
 <link rel=preload as=image href="/wrong" media="(min-width:900px)">
 <style>body{margin:0}img{display:block;width:30px;height:30px}</style>
 <img loading="lazy" src="/visible"><div style="height:600px"></div>
 <img src="/offscreen" loading=eager><img src="/priority" fetchpriority=high>
 <img src="/small" srcset="/large 2x" loading=lazy><img src="/wrong">
 <img src="/hidden" style="display:none">`
	p, err := html.ParseAt([]byte(src), origin)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New()
	var got []string
	c.OnRequest = func(r client.RequestInfo) { u, _ := url.Parse(r.URL); got = append(got, u.Path) }
	page, finish, _, err := PrepareStaged(t.Context(), c, &p, Display{Width: 390, Height: 200, Density: 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"/large", "/priority", "/visible"}) || len(page.Images) != 3 || finish == nil {
		t.Fatal(got, len(page.Images))
	}
	got = nil
	if !finish(t.Context()) {
		t.Fatal("deferred images missing")
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"/offscreen", "/wrong"}) || len(page.Images) != 5 {
		t.Fatal(got, len(page.Images))
	}
}

func TestMixedResourcesOverlap(t *testing.T) {
	var arrived atomic.Int32
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if arrived.Add(1) == 2 {
			close(ready)
		}
		select {
		case <-ready:
		case <-r.Context().Done():
			return
		}
		switch r.URL.Path {
		case "/font":
			w.Header().Set("Content-Type", "font/woff2")
			w.Write([]byte("invalid"))
		case "/hero":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg width="16" height="16"/>`))
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	p, err := html.ParseAt([]byte(`<style>@font-face{font-family:Probe;src:url(/font)}body{font-family:Probe}</style>Visible<img src=/hero>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, err := Prepare(ctx, client.New(), &p); err != nil || arrived.Load() != 2 {
		t.Fatal(err, arrived.Load())
	}
}

func TestCancelledDeferredResources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected transfer", r.URL) }))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	p, err := html.ParseAt([]byte(`<img loading=lazy src=/a><img loading=lazy src=/b>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	page, finish, _, err := PrepareStaged(t.Context(), client.New(), &p, Display{Width: 390, Density: 1}, true)
	if err != nil || finish == nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if finish(ctx) || len(page.Images) > 0 {
		t.Fatal("cancelled stage changed page")
	}
}

func TestPriorityDispatchDoesNotReorderApplication(t *testing.T) {
	// Three images fit in the default byte reservation. A high-priority
	// fourth image must start before any of the slow paths can complete.
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/high" {
			close(ready)
		}
		select {
		case <-ready:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg width="5" height="5"/>`))
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	r := client.New().Resources(origin)
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var batch resourceBatch
	var applied []string
	paths := []string{"a", "b", "c", "high"}
	for _, path := range paths {
		u := origin.JoinPath(path)
		pr := 0
		if path == "high" {
			pr = 4
		}
		batch = append(batch, task{u: u, kind: client.Image, priority: pr, apply: func(ctx context.Context) bool {
			if r.LoadImage(ctx, u, 100) == nil {
				t.Error("missing", path)
			}
			applied = append(applied, path)
			return true
		}})
	}
	pixels := 100
	batch.run(ctx, r, &imageDecoder{remaining: &pixels}, 0)
	if !slices.Equal(applied, paths) {
		t.Fatal(applied, ctx.Err())
	}
}

func TestEarlyResponsiveImageOverlapsStylesheet(t *testing.T) {
	var hits atomic.Int32
	imageStarted := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/site.css":
			select {
			case <-imageStarted:
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte("img{width:60px}"))
		case "/assets/large":
			if hits.Add(1) == 1 {
				close(imageStarted)
			}
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg width="30" height="30"><rect width="30" height="30"/></svg>`))
		default:
			t.Error("unexpected request", r.URL)
		}
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	p, err := html.ParseAt([]byte(`<link rel=stylesheet href="site.css"><base href="/assets/">
 <template><img fetchpriority=high src=unused></template>
 <img loading=lazy src=low style="display:none">
 <picture><source media="(min-width:800px)" srcset=wide><img loading=eager src=small srcset="large 2x"></picture>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	prep, _, updates, err := PrepareStaged(ctx, client.New(), &p, Display{Width: 390, Density: 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer updates.CloseIdle()
	if hits.Load() != 1 || len(prep.Images) != 1 || len(prep.Sheets) != 1 {
		t.Fatal(hits.Load(), len(prep.Images), len(prep.Sheets))
	}
}

func TestFontPreloadAfterMatching(t *testing.T) {
	var sheet atomic.Bool
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/site.css":
			sheet.Store(true)
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte(`@font-face{font-family:Probe;src:url(face)}html{font-family:go}body{font-family:Probe,go}`))
		case "/assets/face":
			hits.Add(1)
			if !sheet.Load() {
				t.Error("font fetched before stylesheet")
			}
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(gomono.TTF)
		default:
			t.Error("unexpected preload", r.URL)
		}
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	p, err := html.ParseAt([]byte(`<base href="/assets/"><link rel=stylesheet href="site.css">
	<template><link rel=preload as=font href=inert></template>
	<link rel=preload as=font href=unsupported type="font/woff">
	<link rel=preload as=font href=wide media="(min-width:800px)">
	<link rel=preload as=font href=low fetchpriority=low>
	<link rel=preload as=font href=private crossorigin=use-credentials>
	<link rel=preload as=font href=unused>
	<link rel=preload as=font href=face type="font/ttf" crossorigin fetchpriority=high>
	<link rel=preload as=font href=face>
	<link rel=preload as=font href=second fetchpriority=high>
	<p>Hello</p>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	prep, _, updates, err := PrepareStaged(ctx, client.New(), &p, Display{Width: 390, Height: 613, Density: 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer updates.CloseIdle()
	if hits.Load() != 1 || len(prep.Fonts) != 1 || len(prep.Sheets) != 1 {
		t.Fatal(hits.Load(), len(prep.Fonts), len(prep.Sheets))
	}
}

// Stop after font matching, before the preview or the ordinary resource batch.
func TestEarlyBlockingFonts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(gomono.TTF)
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	p, err := html.ParseAt([]byte(`
	<link rel=preload as=font href="/hint">
	<link rel=preload as=font href="/low" fetchpriority=low>
	<style>
	@font-face{font-family:Body;src:url(/ordinary);font-display:block}
	@font-face{font-family:A;src:url(/hint);font-display:block;font-weight:100 400}
	@font-face{font-family:A;src:url(/swap);font-display:swap;font-weight:110 400}
	@font-face{font-family:A;src:url(/optional);font-display:optional;font-weight:120 400}
	@font-face{font-family:A;src:url(/wrong);font-weight:900}
	@font-face{font-family:B;src:url(/unused)}
	@font-face{font-family:A;src:url(/low);font-weight:130 400}
	@font-face{font-family:A;src:url(/one);font-display:block;font-weight:140 400}
	@font-face{font-family:A;src:url(/two);font-display:block;font-weight:150 400}
	@font-face{font-family:A;src:url(/three);font-display:block}
	body{font-family:Body}h1{font-family:A;font-weight:400}</style>Small<h1>Hello</h1>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New()
	var got []string
	c.OnRequest = func(r client.RequestInfo) { u, _ := url.Parse(r.URL); got = append(got, u.Path) }
	r := c.Resources(origin)
	defer r.Close()
	ctx := t.Context()
	plan := resourcePlan{staged: true}
	plan.discover(ctx, r, &p, Display{Width: 390})
	computed, rules := style.ComputePage(p.DOM, nil, 390)
	page := layout.Prepared{Styles: computed, Page: &p}
	b := decodeBudget{fonts: maxPageFontBytes}
	var later []Finish
	b.loadFonts(ctx, r, &page, rules, &plan, &later)
	r.Wait()
	slices.Sort(got)
	if !slices.Equal(got, []string{"/hint", "/one", "/two"}) {
		t.Fatal(got)
	}
}

func TestLinkedSheetsRefillBeyondFirstBatch(t *testing.T) {
	// The penultimate sheet cannot finish until the last one starts.
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		switch r.URL.Path {
		case "/slow":
			select {
			case <-ready:
			case <-r.Context().Done():
				return
			}
			w.Write([]byte("p{color:red}"))
		case "/last":
			close(ready)
			w.Write([]byte("p{color:blue}"))
		default:
			w.Write([]byte("p{}"))
		}
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	var src strings.Builder
	for i := range client.MaxConcurrentResources {
		fmt.Fprintf(&src, "<link rel=stylesheet href=/%d>", i)
	}
	src.WriteString("<link rel=stylesheet href=/slow><link rel=stylesheet href=/last><p>Text")
	page, err := html.ParseAt([]byte(src.String()), origin)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	prepared, err := Prepare(ctx, client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Sheets) != client.MaxConcurrentResources+2 {
		t.Fatal("missing sheets", len(prepared.Sheets))
	}
	for n, c := range prepared.Styles {
		if n.Data == "p" && c.Colour.B != 255 {
			t.Fatal("sheets applied out of order", c.Colour)
		}
	}
}
