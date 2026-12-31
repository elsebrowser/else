package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func TestSupervisedNavigation(t *testing.T) {
	var sheets, foreign, posts atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreign.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>other</title><p>second</p>")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/page", 302)
		case "/away.css":
			http.Redirect(w, r, other.URL+"/bad.css", 302)
		case "/style.css":
			sheets.Add(1)
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, "body{background:#eeddcc}")
		case "/submit":
			if r.Method == "POST" && r.FormValue("a") == "ok" {
				posts.Add(1)
			}
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<title>submitted</title>")
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<title>first</title><link rel=stylesheet href="/style.css"><link rel=stylesheet href="/away.css"><img src="%s/other"><p id=x>ok</p><form action="/submit" method=post><input name=a></form>`, other.URL)
		}
	}))
	defer srv.Close()
	var input, output bytes.Buffer
	enc := json.NewEncoder(&input)
	send := func(r request) {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	r := request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL + "/redirect", Width: 400, Scale: 1, Native: true, Geometry: binaryGeometry, Scheduling: concurrentTiles}
	send(r)
	send(request{Type: "tile", RequestID: 2, LayoutID: 1, Scale: 1, TileSize: 512})
	r.Generation++
	r.RequestID = 3
	r.URL = srv.URL + "/page#x"
	send(r)
	r.Generation++
	r.RequestID = 4
	r.URL = other.URL
	send(r)
	send(request{Type: "tile", RequestID: 5, LayoutID: 1, Scale: 1, TileSize: 512})
	r.Generation++
	r.RequestID = 6
	r.Action = "back"
	send(r)
	r.Generation++
	r.RequestID = 7
	r.Action = "load"
	r.URL = srv.URL + "/submit"
	r.Submission = &ipc.Submission{Form: 1, Fields: []ipc.Field{{Name: "a", Value: "ok"}}}
	send(r)
	send(request{Type: "tileStats", RequestID: 8})
	var peers []*exec.Cmd
	if err := service.Serve(t.Context(), &input, &output, func() (*exec.Cmd, error) {
		c, err := fixturePeer()
		peers = append(peers, c)
		return c, err
	}); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&output)
	var tileBytes int
	for i, kind := range []string{"layout", "tile", "layout", "layout", "error", "layout", "layout", "tileStats"} {
		h, data := readFrame(t, rd)
		if h.Type != kind || h.RequestID != int64(i+1) {
			t.Fatalf("%d: %+v", i, h)
		}
		switch i {
		case 0:
			if !h.TileControls || h.Scheduling != concurrentTiles {
				t.Fatal("expected supervisor tile controls with concurrent dispatch")
			}
			if h.URL != srv.URL+"/page" || h.Title != "first" || !bytes.Contains(data, []byte("ok")) {
				t.Fatal(h)
			}
		case 1:
			tileBytes = len(data)
			if len(data) < 4 || !bytes.Equal(data[:4], []byte{238, 221, 204, 255}) {
				t.Fatal("missing brokered style")
			}
		case 2:
			if !strings.HasSuffix(h.URL, "#x") || h.LayoutID != 1 {
				t.Fatal(h)
			}
		case 3:
			if h.Title != "other" || h.LayoutID == 1 {
				t.Fatal(h)
			}
		case 4:
			if h.Code != "staleLayout" {
				t.Fatal(h)
			}
		case 5:
			if !h.Forward || h.Title != "first" {
				t.Fatal(h)
			}
		case 6:
			if !h.FromForm || h.Title != "submitted" {
				t.Fatal(h)
			}
		case 7:
			if h.Stats == nil || h.Stats.Painted != 1 || h.Stats.PeakReservedBytes != tileBytes {
				t.Fatal(h.Stats)
			}
		}
	}
	// Three documents were bound and one unused spare was reaped.
	if len(peers) != 4 || foreign.Load() != 1 || sheets.Load() != 1 || posts.Load() != 1 {
		t.Fatalf("renderers %d, foreign %d, sheets %d, posts %d", len(peers), foreign.Load(), sheets.Load(), posts.Load())
	}
	for _, c := range peers {
		if c.ProcessState == nil {
			t.Fatal("unreaped renderer")
		}
	}
}

func TestSupervisedRecovery(t *testing.T) {
	t.Run("layout", func(t *testing.T) { checkRecovery(t, false) })
	t.Run("tiles", func(t *testing.T) { checkRecovery(t, true) })
}

func checkRecovery(t *testing.T, tiles bool) {
	in, send := io.Pipe()
	out, recv := io.Pipe()
	defer out.Close()
	defer send.Close()
	// Only the first renderer holds the pipe, so reading it ends when that
	// renderer has gone. The supervisor alone may wait for the process.
	alive, held, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer alive.Close()
	defer held.Close()
	first := make(chan *exec.Cmd, 1)
	done := make(chan error, 1)
	go func() {
		defer recv.Close()
		done <- service.Serve(t.Context(), in, recv, func() (*exec.Cmd, error) {
			c, err := fixturePeer()
			if err != nil {
				return nil, err
			}
			c.ExtraFiles = []*os.File{held}
			select {
			case first <- c:
			default:
				c.ExtraFiles = nil
			}
			return c, nil
		})
	}()
	enc := json.NewEncoder(send)
	rd := bufio.NewReader(out)
	r := request{Type: "layout", Generation: 1, Width: 400, Scale: 1, URL: "else:welcome"}
	if tiles {
		r.Scheduling = ipc.ConcurrentTiles
	}
	for i, want := range []string{"layout", "error", "layout"} {
		r.RequestID = int64(i + 1)
		if i == 2 {
			r.Action = "reload"
			r.Generation++
		}
		if tiles && i == 1 {
			for _, id := range []int64{4, 5} {
				if err := enc.Encode(request{Type: "tile", RequestID: id, LayoutID: 1, Scale: 1, TileSize: 512}); err != nil {
					t.Fatal(err)
				}
			}
			missing := map[int64]bool{4: true, 5: true}
			for range 2 {
				h, _ := readFrame(t, rd)
				if h.Type != "error" || !missing[h.RequestID] {
					t.Fatal(h)
				}
				delete(missing, h.RequestID)
			}
			continue
		}
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		h, _ := readFrame(t, rd)
		if h.Type != want || tiles && i == 0 && h.Scheduling != ipc.ConcurrentTiles {
			t.Fatal(h)
		}
		if i == 0 {
			if err := (<-first).Process.Kill(); err != nil {
				t.Fatal(err)
			}
			// Kill does not wait, and a dying renderer can still answer.
			held.Close()
			if _, err := io.Copy(io.Discard, alive); err != nil {
				t.Fatal(err)
			}
		}
	}
	send.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("renderer leaked")
	}
}

func TestSupervisedFailedNavigation(t *testing.T) {
	var input, output bytes.Buffer
	enc := json.NewEncoder(&input)
	r := request{Type: "layout", URL: "else:welcome", RequestID: 1, Generation: 1, Width: 500, Scale: 1}
	enc.Encode(r)
	r.RequestID++
	r.Generation++
	r.Action = "reload"
	enc.Encode(r)
	enc.Encode(request{Type: "tile", LayoutID: 1, RequestID: 3, Scale: 1, TileSize: 512})
	launches := 0
	err := service.Serve(t.Context(), &input, &output, func() (*exec.Cmd, error) {
		launches++
		if launches >= 2 {
			return nil, io.ErrClosedPipe
		}
		return fixturePeer()
	})
	if err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&output)
	for _, kind := range []string{"layout", "error", "tile"} {
		h, _ := readFrame(t, rd)
		if h.Type != kind {
			t.Fatalf("want %s, got %s %s", kind, h.Type, h.Text)
		}
	}
}

func TestSupervisedSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>offline fixture</title><p>recorded</p>")
	}))
	defer server.Close()
	run := func(mode string, archive []byte) []byte {
		t.Helper()
		var input, output bytes.Buffer
		enc := json.NewEncoder(&input)
		var requests []request
		if mode == "replay" {
			requests = append(requests, request{Type: "snapshotChunk", Snapshot: archive})
		}
		requests = append(requests, request{Type: "snapshotStart", Action: mode},
			request{Type: "layout", Generation: 1, Width: 400, Scale: 1, URL: server.URL, Native: true},
			request{Type: "snapshotFinish"})
		for i, r := range requests {
			r.RequestID = int64(i + 1)
			if err := enc.Encode(r); err != nil {
				t.Fatal(err)
			}
		}
		if err := service.Serve(t.Context(), &input, &output, fixturePeer); err != nil {
			t.Fatal(err)
		}
		rd := bufio.NewReader(&output)
		var data []byte
		for _, r := range requests {
			h, b := readFrame(t, rd)
			if h.Type != r.Type || (h.Type == "layout" && h.Title != "offline fixture") {
				t.Fatalf("%s %s: %+v", mode, r.Type, h)
			}
			data = b
		}
		return data
	}
	archive := run("record", nil)
	server.Close()
	run("replay", archive)
}

func TestSupervisedHistoryCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "private, max-age=0")
		if r.URL.Path == "/secret" {
			w.Header().Set("Cache-Control", "no-store")
		}
		fmt.Fprintf(w, "<title>%d</title><p style='height:2000px'>page %d</p>", n, n)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	steps := []struct {
		action, path            string
		top, wantTop, wantVisit int
	}{
		{"load", "/news", 0, 0, 1},
		{"follow", "/item?id=1", 321, 0, 2},
		{"back", "", 123, 321, 1},
		{"forward", "", 234, 123, 2},
		{"back", "", 345, 234, 1},
		{"reload", "", 0, 0, 3},
		{"load", "/secret", 0, 0, 4},
		{"load", "/news", 0, 0, 5},
		{"back", "", 0, 0, 6},
		{"forward", "", 0, 0, 5},
		{"load", "/news", 0, 0, 7},
		{"back", "", 0, 0, 5},
		{"clearCache", "", 0, 0, 0},
		{"forward", "", 0, 0, 8},
		{"back", "", 0, 0, 9},
	}
	for i, s := range steps {
		r := request{Type: "layout", Action: s.action, Generation: i + 1, RequestID: int64(i + 1), URL: srv.URL + s.path, Native: true, Initial: true, FixedLayers: true, Staged: true, Width: 500, Scale: 1, Viewport: 300, PreviousTop: s.top}
		if s.action == "clearCache" {
			r = request{Type: "clearCache"}
		}
		if i == len(steps)-1 {
			r.DisableDomainBlocking = true
		}
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	err := service.Serve(t.Context(), &in, &out, fixturePeer)
	if err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	var last int64
	for i, s := range steps {
		h, _ := readFrame(t, rd)
		if s.action == "clearCache" {
			if h.Type != "clearCache" {
				t.Fatal(h.Type)
			}
			continue
		}
		if h.Type != "layout" || h.Title != fmt.Sprint(s.wantVisit) || h.Target != s.wantTop || h.LayoutID <= last || h.ReuseDocumentFrom != 0 {
			t.Fatalf("step %d (%s): got %s %q target %d layout %d reuse %d: %s", i, s.action, h.Type, h.Title, h.Target, h.LayoutID, h.ReuseDocumentFrom, h.Text)
		}
		if s.wantTop != 0 && (h.Timing == nil || h.Timing.Fetch != 0 || h.Timing.Parse != 0) {
			t.Fatal(h.Timing)
		}
		last = h.LayoutID
	}
	if hits.Load() != 9 {
		t.Fatal(hits.Load())
	}
}

func TestSupervisedHistoryDepth(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "private, max-age=0")
		fmt.Fprintf(w, "<title>%d</title><p style='height:2000px'>visit %d</p>", n, n)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	var want []int
	previous := 0
	send := func(action string, visit int) {
		want = append(want, visit)
		n := len(want)
		r := request{Type: "layout", Action: action, Generation: n, RequestID: int64(n), URL: fmt.Sprintf("%s/item?id=%d", srv.URL, visit),
			Native: true, Initial: true, FixedLayers: true, Staged: true, Width: 500, Scale: 1, Viewport: 300, PreviousTop: previous * 50}
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		previous = visit
	}
	for i := 1; i <= 12; i++ {
		send("load", i)
	}
	for i := 11; i >= 2; i-- {
		send("back", i)
	}
	for i := 3; i <= 12; i++ {
		send("forward", i)
	}
	for i := 11; i >= 2; i-- {
		send("back", i)
	}
	send("back", 13) // Visit 1 was evicted.
	err := service.Serve(t.Context(), &in, &out, fixturePeer)
	if err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for i, n := range want {
		h, _ := readFrame(t, rd)
		top := 0
		if i >= 12 && n != 13 {
			top = n * 50
		}
		if h.Type != "layout" || h.Title != fmt.Sprint(n) || h.Target != top {
			t.Fatalf("step %d: got %s %q at %d, want visit %d at %d: %s", i, h.Type, h.Title, h.Target, n, top, h.Text)
		}
	}
	if hits.Load() != 13 {
		t.Fatalf("got %d requests, want 13", hits.Load())
	}
}

// Both documents reference the same cacheable stylesheet. A visible link
// distinguishes a blocked sheet from an allowed one even on a cache hit.
func TestHistoryStylesheetPolicy(t *testing.T) {
	var pages, sheets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/style.css" {
			sheets.Add(1)
			w.Header().Set("Content-Type", "text/css")
			w.Header().Set("Cache-Control", "max-age=3600")
			io.WriteString(w, "a { display: none }")
			return
		}
		pages.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "private, max-age=0")
		if r.URL.Path == "/blocked" {
			w.Header().Set("Content-Security-Policy", "style-src 'none'")
		}
		fmt.Fprintf(w, `<title>%s</title><link rel="stylesheet" href="/style.css"><body><a href="/test">Visible</a>`, r.URL.Path)
	}))
	defer srv.Close()
	tab := newTab(t)
	for i, s := range []struct {
		action, path, title string
		links               int
	}{
		{"load", "/allowed", "/allowed", 0},
		{"follow", "/blocked", "/blocked", 1},
		{"back", "", "/allowed", 0},
		{"forward", "", "/blocked", 1},
		{"back", "", "/allowed", 0},
	} {
		r := request{Type: "layout", Action: s.action, Generation: i + 1, RequestID: int64(i + 1), URL: srv.URL + s.path, Native: true, Initial: true, DisableJavaScript: true, Width: 400, Scale: 1, Viewport: 300}
		if i >= 3 {
			r.Width = 500
		}
		f := tab.exchange(r).header
		if f.Type != "layout" || f.Title != s.title || len(f.Links) != s.links {
			t.Fatalf("%s: %s %q, %d links, want %s with %d links: %s", s.action, f.Type, f.Title, len(f.Links), s.title, s.links, f.Text)
		}
	}
	if pages.Load() != 2 || sheets.Load() != 1 {
		t.Fatalf("got %d documents and %d stylesheets, want 2 and 1", pages.Load(), sheets.Load())
	}
}
