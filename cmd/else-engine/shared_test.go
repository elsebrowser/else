package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func TestApplicationTabs(t *testing.T) {
	blocked := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/blocked" {
			close(blocked)
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>%s</title><p style="height:2000px">shared supervisor</p>`, r.URL.Path)
	}))
	defer server.Close()
	var app service.Application
	defer app.Close()
	type page struct {
		*service.Tab
		launches *atomic.Int32
		send     func(request)
		read     func() event
	}
	openTab := func() page {
		in, send := io.Pipe()
		recv, out := io.Pipe()
		var launches atomic.Int32
		launch := fixtureLauncher(&launches, nil)
		tab := app.Open(t.Context(), in, out, launch, io.NopCloser(nil))
		rd := bufio.NewReader(recv)
		return page{tab, &launches, func(r request) {
			r.Scale = 1
			r.OperationID = r.RequestID
			if err := json.NewEncoder(send).Encode(r); err != nil {
				t.Fatal(err)
			}
		}, func() event { h, _ := readFrame(t, rd); return h }}
	}
	layout := func(path string, id int64) request {
		return request{Type: "layout", RequestID: id, URL: server.URL + path, Width: 400, Viewport: 300, Native: true, DisableJavaScript: true}
	}
	a, b := openTab(), openTab()
	a.send(layout("/blocked", 1))
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("no blocked request")
	}
	b.send(layout("/second", 1))
	h := b.read()
	if h.Type != "layout" || h.Title != "/second" {
		t.Fatalf("second tab: %s %s", h.Type, h.Text)
	}
	a.Interrupt(1)
	if f := a.read(); f.Type != "error" || f.RequestID != 1 {
		t.Fatalf("cancel: %s", f.Type)
	}
	a.send(layout("/first", 2))
	a.Interrupt(1)
	if f := a.read(); f.Title != "/first" || f.LayoutID != h.LayoutID {
		t.Fatalf("late cancellation or bad layout: %q %d %d %s", f.Title, f.LayoutID, h.LayoutID, f.Text)
	}
	for i, tab := range []page{a, b} {
		r := layout("/same", int64(3+i))
		r.Initial, r.Generation, r.ShareSource, r.Action = true, 2, true, "load"
		tab.send(r)
		f := tab.read()
		if f.Title != "/same" || (f.ReloadLayout == "hit · shared") != (i == 1) {
			t.Fatalf("tab %d: %s %s %s", i, f.Title, f.ReloadLayout, f.Text)
		}
		if i == 1 {
			h = f
		}
	}
	a.Close()
	<-a.Done()
	c := openTab()
	a.Interrupt(3)
	r := layout("/third", 1)
	r.Action, r.Initial, r.Generation, r.Scheduling = "reload", true, 1, "concurrent-v1"
	c.send(r)
	if f := c.read(); f.Title != "/third" || f.Back || f.ReloadLayout != "" || f.Prefetch == nil {
		t.Fatal("new tab inherited state")
	}
	b.send(request{Type: "tile", RequestID: 5, Generation: 2, LayoutID: h.LayoutID, TileSize: 512})
	if f := b.read(); f.Type != "tile" || f.Bytes == 0 {
		t.Fatalf("lost sibling tile: %s", f.Text)
	}
	r.RequestID, r.Generation, r.PreviousTop = 2, 2, 10
	c.send(r)
	if f := c.read(); f.ReloadLayout != "hit" || c.launches.Load() != 1 {
		t.Fatalf("reload %q after %d launches", f.ReloadLayout, c.launches.Load())
	}
	// Closing the app must interrupt a writer even if the host stops reading.
	c.send(request{Type: "sessionCookies", RequestID: 3})
	app.Close()
}

func fixtureLauncher(launches *atomic.Int32, other worker.Launcher) worker.Launcher {
	return func(k worker.Kind) (*worker.Pipes, error) {
		if k != worker.Renderer {
			if other != nil {
				return other(k)
			}
			return nil, io.ErrClosedPipe
		}
		launches.Add(1)
		cmd, err := fixturePeer()
		if err != nil {
			return nil, err
		}

		input, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err = cmd.Start(); err != nil {
			return nil, err
		}
		go cmd.Wait()
		return worker.NewPipes(input, output, input), nil
	}
}

// Each attempt has a separate renderer, history and HTTP cache. Only the
// application can supply the second tab with a display list.
func TestSharedDisplayInputs(t *testing.T) {
	var version, sheet atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/style.css" {
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprintf(w, "p{margin-top:%dpx}", 30+sheet.Load())
			return
		}
		if r.URL.Path == "/sensitive" {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>cache</title><link rel="stylesheet" href="/style.css"><p>Page %d <a href="/next">link</a></p>`, version.Load())
	}))
	defer server.Close()
	var app service.Application
	defer app.Close()
	load := func(path string, width int, share, hit bool) {
		t.Helper()
		h, tab := applicationTab(t, &app, nil)
		r := request{Type: "layout", Action: "load", Native: true, Initial: true, ShareSource: share, DisableJavaScript: true, Width: width, Viewport: 300, Scale: 1, Generation: 1, RequestID: 1, URL: server.URL + path}
		f := tab.exchange(r).header
		h.Close()
		<-h.Done()
		if f.Type != "layout" || f.Title != "cache" || (f.ReloadLayout == "hit · shared") != hit || len(f.Links) != 1 {
			t.Fatalf("%s: %s %s %q links=%d, want hit=%v", path, f.Type, f.Text, f.ReloadLayout, len(f.Links), hit)
		}
	}
	load("/?a", 400, true, false)
	load("/?a", 400, true, true)
	load("/?a", 400, false, false)
	load("/?b", 400, true, false)
	load("/?a", 410, true, false)
	version.Add(1)
	load("/?a", 400, true, false)
	load("/?a", 400, true, true)
	sheet.Add(1)
	load("/?a", 400, true, false)
	load("/?a", 400, true, true)
	app.Trim()
	load("/?a", 400, true, false)
	load("/sensitive", 400, true, false)
	load("/sensitive", 400, true, false)
}

func applicationTab(t *testing.T, app *service.Application, other worker.Launcher) (*service.Tab, *testTab) {
	in, send := io.Pipe()
	recv, out := io.Pipe()
	h := app.Open(t.Context(), in, out, fixtureLauncher(new(atomic.Int32), other), io.NopCloser(nil))
	return h, &testTab{t: t, send: send, rd: bufio.NewReader(recv)}
}

func TestSharedDisplayJavaScript(t *testing.T) {
	launches := scriptWorkers(t)
	var edited atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/script.js" {
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, `document.addEventListener("click", e=>e.preventDefault());`)
			if edited.Load() {
				io.WriteString(w, `document.title="updated";`)
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>original</title><body><a href="#x">link</a><script src="/script.js"></script>`)
	}))
	defer srv.Close()
	var app service.Application
	defer app.Close()
	for i, want := range []string{"original", "original", "updated", "updated"} {
		edited.Store(i >= 2)
		h, tab := applicationTab(t, &app, worker.Open)
		r := request{Type: "layout", URL: srv.URL, Native: true, ShareSource: true, Motion: true, Width: 400, Viewport: 300, Scale: 1, Initial: true, Action: "load", Generation: 1, RequestID: 1}
		f := tab.exchange(r).header
		h.Close()
		<-h.Done()
		if f.Title != want || (f.ReloadLayout == "hit · shared") != (i == 1) || len(*launches) != i+1 {
			t.Fatalf("tab %d: title %q cache %q workers %d", i, f.Title, f.ReloadLayout, len(*launches))
		}
	}
}

// Two tabs use the same stylesheet URL. Interrupt the first while its
// redirect is pending, then replace it with a page that disallows styles.
func TestTabStylesheetLifetime(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	var redirects, sheets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/style":
			redirects.Add(1)
			http.Redirect(w, r, "/final.css", http.StatusFound)
		case "/final.css":
			if sheets.Add(1) == 1 {
				close(started)
				select {
				case <-r.Context().Done():
					close(cancelled)
				case <-time.After(15 * time.Second):
					t.Error("stylesheet request never cancelled")
				}
				return
			}
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "p { color: blue }")
		default:
			w.Header().Set("Content-Type", "text/html")
			if r.URL.Path == "/replacement" {
				w.Header().Set("Content-Security-Policy", "style-src 'none'")
			}
			fmt.Fprintf(w, `<title>%s</title><link rel="stylesheet" href="/style"><p>Text</p>`, r.URL.Path)
		}
	}))
	defer srv.Close()
	var app service.Application
	defer app.Close()
	handle, a := applicationTab(t, &app, nil)
	_, b := applicationTab(t, &app, nil)
	layout := func(path string, id int64) request {
		return request{Type: "layout", URL: srv.URL + path, Native: true, DisableJavaScript: true, Width: 400, Viewport: 300, Scale: 1, OperationID: id, RequestID: id}
	}
	if err := json.NewEncoder(a.send).Encode(layout("/pending", 1)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("first tab did not reach redirected stylesheet")
	}
	peer := b.exchange(layout("/peer", 1)).header
	if peer.Type != "layout" || peer.Title != "/peer" || sheets.Load() != 2 {
		t.Fatalf("peer: %s %q, %d stylesheets", peer.Type, peer.Title, sheets.Load())
	}
	handle.Interrupt(1)
	if reply, _ := readFrame(t, a.rd); reply.Type != "error" || reply.RequestID != 1 {
		t.Fatalf("interrupt: %s %d", reply.Type, reply.RequestID)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("old document retained its request")
	}
	next := a.exchange(layout("/replacement", 2)).header
	if next.Type != "layout" || next.Title != "/replacement" || redirects.Load() != 2 || sheets.Load() != 2 {
		t.Fatalf("replacement: %s %q, %d redirects and %d sheets", next.Type, next.Title, redirects.Load(), sheets.Load())
	}
	if tile := b.exchange(request{Type: "tile", RequestID: 2, OperationID: 2, LayoutID: peer.LayoutID, Scale: 1, TileSize: 512}).header; tile.Type != "tile" || tile.Bytes == 0 {
		t.Fatalf("peer lost layout: %s %s", tile.Type, tile.Text)
	}
}

// Discarding a hidden document releases the renderer without closing the
// tab connection. Reload must replace the visit, preserving both neighbours.
func TestDiscardLayoutHistory(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "private, max-age=0")
		fmt.Fprintf(w, "<title>%s</title><p>Content</p>", r.URL.Path)
	}))
	defer srv.Close()
	var app service.Application
	defer app.Close()
	_, tab := applicationTab(t, &app, nil)
	id := 0
	visit := func(action, path string, back, forward bool) int64 {
		t.Helper()
		id++
		f := tab.exchange(request{Type: "layout", Action: action, URL: srv.URL + path, Initial: true, Native: true, Generation: id, RequestID: int64(id), Width: 400, Viewport: 300, Scale: 1, DisableJavaScript: true}).header
		if f.Type != "layout" || f.Title != path || f.Back != back || f.Forward != forward || f.LayoutBytes <= 0 || f.LayoutBudget != 512<<20 {
			t.Fatalf("%s %s: %s %q back=%v forward=%v charge=%d budget=%d %s", action, path, f.Type, f.Title, f.Back, f.Forward, f.LayoutBytes, f.LayoutBudget, f.Text)
		}
		return f.LayoutID
	}
	visit("load", "/one", false, false)
	visit("follow", "/two", true, false)
	visit("follow", "/three", true, false)
	layout := visit("back", "/two", true, true)
	discard := func(generation int, want string) {
		t.Helper()
		if err := json.NewEncoder(tab.send).Encode(request{Type: "discard", Generation: generation}); err != nil {
			t.Fatal(err)
		}
		f := tab.exchange(request{Type: "tile", RequestID: int64(10 + generation), LayoutID: layout, TileSize: 512, Scale: 1}).header
		if f.Type != want {
			t.Fatalf("discard generation %d: got %s %s, want %s", generation, f.Type, f.Text, want)
		}
	}
	discard(id-1, "tile")
	discard(id, "error")
	before := hits.Load()
	visit("reload", "/two", true, true)
	visit("back", "/one", false, true)
	visit("forward", "/two", true, true)
	visit("forward", "/three", true, false)
	if hits.Load() < before+3 {
		t.Fatal("discard retained cached documents")
	}
}
