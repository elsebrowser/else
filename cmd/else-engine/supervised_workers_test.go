package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

type scriptSink struct{ io.Writer }

func (scriptSink) Close() error { return nil }

type countedLease struct{ closed *atomic.Int32 }

func (l countedLease) Close() error { l.closed.Add(1); return nil }

// Exercise real renderer fallback and the next navigation, with only the
// JS worker replaced. An incomplete fetch must never reach the server.
func TestSupervisedWorkerRecovery(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	const valid = `[{"Depth":1,"Type":3,"Data":"html"},{"Depth":2,"Type":3,"Data":"head"},{"Depth":3,"Type":3,"Data":"title"},{"Depth":4,"Type":1,"Data":"recovered"}]`
	replies := []string{
		"", `{"Method":"GET","URL":"/unexpected"}`, valid,
		valid + "\n[]\n", valid + "\n" + `{"URL":"/unexpected","Method":"GET"}` + "\n",
		"[" + strings.Repeat("x", protocol.MaxReply) + "]\n",
		`[{"Count":1000000}]` + "\n", `[{"Depth":2,"Type":3,"Data":"html"}]` + "\n",
		valid + "\n",
	}
	var closed atomic.Int32
	opened := 0
	worker.Open = func(k worker.Kind) (*worker.Pipes, error) {
		if k != worker.JavaScript || opened >= len(replies) {
			return nil, errors.New("unexpected worker")
		}
		out := io.NopCloser(strings.NewReader("\"ready\"\n" + replies[opened]))
		opened++
		return worker.NewPipes(scriptSink{io.Discard}, out, countedLease{&closed}), nil
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>static</title><p>original</p><script>document.title="changed"</script>`)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	for i := range replies {
		r := request{Type: "layout", RequestID: int64(i + 1), Generation: i + 1, URL: fmt.Sprintf("%s/page?i=%d", srv.URL, i), Width: 400, Scale: 1, Native: true}
		if err := json.NewEncoder(&in).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for i := range replies {
		want := "static"
		if i == len(replies)-1 {
			want = "recovered"
		}
		h, _ := readFrame(t, rd)
		if h.Type != "layout" || h.Title != want {
			t.Errorf("step %d: %s %q, want %q, %s", i, h.Type, h.Title, want, h.Text)
		}
	}
	if opened != len(replies) || int(closed.Load()) != opened {
		t.Errorf("workers opened %d, closed %d", opened, closed.Load())
	}
}

// A header can allow a page's own scripts, as Cloudflare's does. What it
// blocks is neither run nor asked for, and the console says so.
func TestSupervisedScriptHeader(t *testing.T) {
	scriptWorkers(t)
	policies := map[string]string{
		"/open":     "default-src 'self'; script-src 'self' 'unsafe-inline' https://cdn.example.com",
		"/combined": "script-src 'nonce-b'",
		"/nonce":    "script-src 'nonce-a'; connect-src 'none'",
		"/none":     "script-src 'none'",
		"/sandbox":  "sandbox allow-forms",
	}
	var mu sync.Mutex
	asked := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path+" "+r.URL.RawQuery] = true
		mu.Unlock()
		switch r.URL.Path {
		case "/own.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `document.querySelector("title").textContent+=" own"`)
		case "/data":
			fmt.Fprint(w, "x")
		default:
			w.Header().Set("Content-Type", "text/html")
			if policy := policies[r.URL.Path]; policy != "" {
				w.Header().Set("Content-Security-Policy", policy)
			}
			if r.URL.Path == "/combined" || r.URL.Path == "/meta" {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-a'"><meta http-equiv="Content-Security-Policy" content="connect-src 'none'">`)
			}
			if r.URL.Path == "/dynamic" {
				fmt.Fprint(w, `<meta http-equiv="Content-Security-Policy" content="script-src 'nonce-a'"><title>static</title><script nonce="a">const s=document.createElement("script");s.nonce=document.currentScript.nonce;s.src="/own.js?dynamic";document.head.appendChild(s)</script>`)
				return
			}
			fmt.Fprintf(w, `<title>static</title><p>x</p><script>document.querySelector("title").textContent="inline"</script><script src="/own.js?%[1]s"></script>
<script nonce=a>document.querySelector("title").textContent+=" nonce";fetch("/data?%[1]s").then(()=>document.querySelector("title").textContent+=" data",()=>document.querySelector("title").textContent+=" refused")</script>`, r.URL.Path[1:])
		}
	}))
	defer srv.Close()
	pages := []struct{ path, title, console string }{
		{"/open", "inline own nonce data", ""},
		{"/nonce", "static nonce refused", "blocked by the page's security policy: " + srv.URL + "/own.js?nonce"},
		{"/meta", "static nonce refused", "blocked by the page's security policy"},
		{"/combined", "static", "blocked by the page's security policy"},
		{"/dynamic", "static own", ""},
		{"/none", "static", "No scripts are run"},
		{"/sandbox", "static", "No scripts are run"},
	}
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	for i, p := range pages {
		enc.Encode(request{Type: "layout", Generation: i + 1, RequestID: int64(2*i + 1), URL: srv.URL + p.path, Width: 400, Scale: 1, Native: true})
		enc.Encode(request{Type: "console", Generation: i + 1, RequestID: int64(2*i + 2), Scale: 1})
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for _, p := range pages {
		h, _ := readFrame(t, rd)
		_, data := readFrame(t, rd)
		var view ipc.SourceView
		if err := json.Unmarshal(data, &view); err != nil {
			t.Fatal(err)
		}
		if h.Title != p.title || !strings.Contains(view.Text, p.console) || p.console == "" && view.Text != "" {
			t.Errorf("%s: %s %q title %q, console %q", p.path, h.Type, h.Text, h.Title, view.Text)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, not := range []string{"/own.js meta", "/data meta", "/own.js combined", "/data combined", "/own.js nonce", "/own.js none", "/data nonce", "/own.js sandbox"} {
		if asked[not] {
			t.Errorf("asked for %s", not)
		}
	}
	if !asked["/own.js open"] || !asked["/data open"] {
		t.Errorf("the open page asked for %v", asked)
	}
}

// Scripts measure pictures once they have loaded, as the page is shown.
func TestSupervisedLoaded(t *testing.T) {
	scriptWorkers(t)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.png" {
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture.Bytes())
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><body style="margin:0"><div id=box style="height:50px;width:10px;background:#00a"></div><img id=i src="/a.png">
<script>const i=document.getElementById("i"),box=document.getElementById("box");
box.style.width=10+i.naturalWidth+"px";
addEventListener("keydown",()=>box.style.width=i.naturalWidth*10+i.offsetHeight+"px");</script>`)
	}))
	defer srv.Close()
	in, input := io.Pipe()
	output, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := service.Serve(t.Context(), in, out, fixturePeer)
		out.CloseWithError(io.EOF)
		done <- err
	}()
	rd := bufio.NewReader(output)
	id, enc := int64(0), json.NewEncoder(input)
	ask := func(r request) event {
		t.Helper()
		id++
		r.RequestID, r.Generation, r.Scale = id, 1, 1
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		h, _ := readFrame(t, rd)
		if h.Type == "error" {
			t.Fatalf("%s: %s", r.Type, h.Text)
		}
		return h
	}
	layout := ask(request{Type: "layout", URL: srv.URL + "/", Width: 400, Viewport: 300, Native: true, Motion: true}).LayoutID
	h := ask(request{Type: "frame", LayoutID: layout, Time: 1})
	if h.Motion == nil || len(h.Motion.Changed) != 0 {
		t.Fatalf("told of the picture: %+v", h.Motion)
	}
	h = ask(request{Type: "frame", LayoutID: h.LayoutID, Time: 2, Keys: []ipc.Key{{Key: "a"}}})
	if h.Motion == nil || !slices.ContainsFunc(h.Motion.Changed, image.Pt(310, 20).In) || slices.ContainsFunc(h.Motion.Changed, image.Pt(330, 20).In) {
		t.Fatalf("measured without the picture: %+v", h.Motion)
	}
	input.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Keep both pages live. Drive the same pipes as the UI and kill only the
// test-owned children, so the production supervisor needs no fault hooks.
func TestSupervisedTabIsolation(t *testing.T) {
	var scripts []*os.Process
	observeScriptWorkers(t, func(p *os.Process) { scripts = append(scripts, p) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<style>body{margin:0}div{height:100px;background:red}</style><div></div>
 <script>document.title=%q;document.querySelector("div").onclick=function(){this.style.background="blue"}</script>`, r.URL.Path)
	}))
	defer srv.Close()

	type page struct {
		ask      func(request) event
		renderer *os.Process
		script   *os.Process
		layout   int64
		close    func()
	}
	open := func(path string) page {
		t.Helper()
		in, input := io.Pipe()
		output, out := io.Pipe()
		done := make(chan error, 1)
		first := make(chan *exec.Cmd, 1)
		go func() {
			var once sync.Once
			err := service.Serve(t.Context(), in, out, func() (*exec.Cmd, error) {
				cmd, err := fixturePeer()
				once.Do(func() { first <- cmd })
				return cmd, err
			})
			out.CloseWithError(err)
			done <- err
		}()
		stop := sync.OnceFunc(func() {
			input.Close()
			output.Close()
			if err := <-done; err != nil {
				t.Errorf("%s: %v", path, err)
			}
		})
		t.Cleanup(stop)
		rd, enc := bufio.NewReader(output), json.NewEncoder(input)
		var id int64
		ask := func(r request) event {
			t.Helper()
			id++
			r.RequestID, r.Generation, r.Scale = id, 1, 1
			if err := enc.Encode(r); err != nil {
				t.Fatal(err)
			}
			h, _ := readFrame(t, rd)
			if h.RequestID != id {
				t.Fatalf("%s: reply for wrong request", path)
			}
			return h
		}
		before := len(scripts)
		h := ask(request{Type: "layout", URL: srv.URL + path, Width: 400, Viewport: 300, Native: true, Motion: true})
		if h.Type != "layout" || h.Title != path || len(scripts) != before+1 {
			t.Fatalf("%s: %q %q %s", path, h.Type, h.Title, h.Text)
		}
		return page{ask, (<-first).Process, scripts[before], h.LayoutID, stop}
	}
	a, b := open("/one"), open("/two")
	if a.renderer.Pid == b.renderer.Pid || a.script.Pid == b.script.Pid {
		t.Fatal("tabs share a worker")
	}
	click := func(p page) event {
		return p.ask(request{Type: "frame", LayoutID: p.layout, Time: 1, Pointer: &ipc.Pointer{Page: image.Pt(20, 20), Fixed: image.Pt(20, -1), Clicked: true}})
	}
	tile := func(p page) event { return p.ask(request{Type: "tile", LayoutID: p.layout, TileSize: 512}) }
	if err := a.script.Kill(); err != nil {
		t.Fatal(err)
	}
	if h := click(a); h.Type != "frame" {
		t.Fatalf("lost renderer after script exit: %s", h.Text)
	}
	if h := tile(a); h.Type != "tile" || h.Bytes == 0 {
		t.Fatalf("no pixels after script exit: %s", h.Text)
	}
	if err := a.renderer.Kill(); err != nil {
		t.Fatal(err)
	}
	if h := tile(a); h.Type != "error" {
		t.Fatalf("expected renderer failure, got %s", h.Type)
	}
	a.close()
	if h := tile(b); h.Type != "tile" || h.Bytes == 0 {
		t.Fatalf("lost second renderer: %s", h.Text)
	}
	if h := click(b); h.Type != "frame" || h.Motion == nil || len(h.Motion.Changed) == 0 {
		t.Fatalf("second script failed: %+v %s", h.Motion, h.Text)
	}
}

func TestLiveConsole(t *testing.T) {
	prior := worker.Open
	t.Cleanup(func() { worker.Open = prior })
	worker.Open = func(k worker.Kind) (*worker.Pipes, error) {
		if k != worker.JavaScript {
			return nil, errors.New("unexpected worker")
		}
		out := io.NopCloser(strings.NewReader(`"ready"
"warn early"
[{"Depth":1,"Type":3,"Data":"html"}]
`))
		return worker.NewPipes(scriptSink{io.Discard}, out, countedLease{new(atomic.Int32)}), nil
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "script-src 'unsafe-inline'")
		io.WriteString(w, `<script src="/blocked.js"></script><script>console.warn("early")</script>`)
	}))
	defer srv.Close()
	tab := newTab(t)
	var lines []string
	tab.progress = func(e event) {
		if e.ConsoleLine == nil {
			return
		}
		if e.RequestID != 7 || e.Completed != 0 || len(e.ConsoleLine.Spans) != 1 || e.ConsoleLine.Spans[0].Start != 0 {
			t.Errorf("bad console event: %+v", e)
		}
		lines = append(lines, e.ConsoleLine.Text)
	}
	r := request{Type: "layout", Native: true, Generation: 1, RequestID: 7, Progress: true, Width: 480, Scale: 1, URL: srv.URL}
	if _, _, err := tab.render(r); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || !strings.Contains(lines[0], "blocked.js") || !strings.Contains(lines[1], "warn  early") {
		t.Fatalf("live console: %q", lines)
	}
	var final ipc.SourceView
	r.Type = "console"
	data, err := tab.inspect(r)
	if err != nil || json.Unmarshal(data, &final) != nil || final.Text != strings.Join(lines, "") {
		t.Fatalf("final console %q, %v", data, err)
	}
}
