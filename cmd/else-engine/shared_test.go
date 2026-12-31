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
		launch := func(k worker.Kind) (*worker.Pipes, error) {
			if k != worker.Renderer {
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
	b.send(request{Type: "tile", RequestID: 2, LayoutID: h.LayoutID, TileSize: 512})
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
