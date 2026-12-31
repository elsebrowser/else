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
