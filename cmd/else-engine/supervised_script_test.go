package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/script/launch"
	"github.com/elsebrowser/else/internal/script/runner"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

type scriptLease struct{ cmd *exec.Cmd }

func (l scriptLease) Close() error {
	_ = l.cmd.Process.Kill()
	return l.cmd.Wait()
}

// scriptWorkers starts the JS worker that the environment names whenever a page
// asks for one, and returns what was started.
func scriptWorkers(t *testing.T) *[]worker.Kind {
	return observeScriptWorkers(t, nil)
}

func observeScriptWorkers(t *testing.T, started func(*os.Process)) *[]worker.Kind {
	t.Helper()
	js := os.Getenv("ELSE_TEST_JS_WORKER")
	if bundle := os.Getenv("ELSE_SUPERVISED"); bundle != "" {
		helpers := filepath.Join(bundle, "Contents/XPCServices/com.elsebrowser.Else.WorkerService.xpc/Contents/Helpers")
		js = filepath.Join(helpers, "else-js")
	}
	if js == "" {
		t.Skip("requires a JS worker")
	}
	prior := worker.Open
	t.Cleanup(func() { worker.Open = prior })
	launches := new([]worker.Kind)
	worker.Open = func(k worker.Kind) (*worker.Pipes, error) {
		if k != worker.JavaScript && k != worker.JavaScriptModules {
			return nil, errors.New("unexpected worker")
		}
		*launches = append(*launches, k)
		cmd, err := launch.Command(t.Context(), js, false)
		if err != nil {
			return nil, err
		}
		if dir := os.Getenv("ELSE_SCROLL_PROFILE"); dir != "" {
			cmd.Env = append(cmd.Env, "ELSE_SCROLL_PROFILE="+dir)
		}
		cmd.Args = append(cmd.Args, "--supervised")
		if k == worker.JavaScriptModules {
			cmd.Args = append(cmd.Args, "--modules")
		}
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			in.Close()
			return nil, err
		}
		if err = cmd.Start(); err != nil {
			in.Close()
			out.Close()
			return nil, err
		}
		if started != nil {
			started(cmd.Process)
		}
		return worker.NewPipes(in, out, scriptLease{cmd}), nil
	}
	return launches
}

// The signed suite uses both production sandbox profiles. The jsfixture
// build exercises the same messages with trusted local pages only.
func TestSupervisedJavaScript(t *testing.T) {
	launches := scriptWorkers(t)
	// The third worker has the endless script, which need not run for long.
	open, allowance := worker.Open, runner.StartupAllowance
	defer func() { runner.StartupAllowance = allowance }()
	worker.Open = func(k worker.Kind) (*worker.Pipes, error) {
		runner.StartupAllowance = allowance
		if len(*launches) == 2 {
			runner.StartupAllowance = 100 * time.Millisecond
		}
		return open(k)
	}
	var cross, classic, fetch atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cross.Add(1) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/classic":
			fmt.Fprintf(w, `<base href="/assets/"><title>static</title><script src="%s/foreign.js"></script><script src="start.js"></script>`, other.URL)
		case "/assets/start.js":
			classic.Add(1)
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprintf(w, `fetch("%s/forbidden").catch(()=>{});fetch("data").then(r=>r.text()).then(t=>document.querySelector("title").textContent=t)`, other.URL)
		case "/assets/data":
			fetch.Add(1)
			if r.Method != "GET" || r.Header.Get("Cookie") != "" {
				t.Error("unexpected fetch credentials or method")
			}
			fmt.Fprint(w, "fetched")
		case "/module":
			fmt.Fprint(w, `<title>static</title><script type="module">import {msg} from "./m.js";document.querySelector("title").textContent=msg</script>`)
		case "/m.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `export const msg="module"`)
		case "/loop":
			fmt.Fprint(w, `<title>fallback</title><script>document.querySelector("title").textContent="partial";while(true){}</script>`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	for i, path := range []string{"/classic", "/classic", "/module", "/loop", "/classic"} {
		generation := []int{1, 1, 2, 3, 4}[i]
		if err := json.NewEncoder(&in).Encode(request{Type: "layout", RequestID: int64(i + 1), Generation: generation, URL: srv.URL + path, Width: 400 + i, Viewport: 300, Scale: 1, Native: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for i, want := range []string{"fetched", "fetched", "module", "fallback", "fetched"} {
		h, _ := readFrame(t, rd)
		if h.Type != "layout" || h.Title != want {
			t.Errorf("step %d: %q title %q, want %q, %s", i, h.Type, h.Title, want, h.Text)
		}
	}
	if cross.Load() != 0 || classic.Load() != 2 || fetch.Load() != 2 || len(*launches) != 4 || (*launches)[1] != worker.JavaScriptModules {
		t.Fatalf("foreign %d classic %d fetch %d workers %v", cross.Load(), classic.Load(), fetch.Load(), *launches)
	}
	checkScriptAssets(t)
	t.Run("parallel downloads", checkScriptDownloads)
	t.Run("parallel fetch reads", checkParallelReads)
}

// Require overlap without depending on the speed of individual responses.
// The classic script runs first even though the deferred one is listed first.
func checkScriptDownloads(t *testing.T) {
	var entries, imports atomic.Int32
	started, linked := make(chan struct{}), make(chan struct{})
	wait := func(count *atomic.Int32, n int32, ready chan struct{}) {
		if count.Add(1) == n {
			close(ready)
		}
		select {
		case <-ready:
		case <-time.After(3 * time.Second):
			t.Errorf("only %d of %d downloads overlapped", count.Load(), n)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<title>start</title><script defer src="/defer.js"></script>
				<script src="/classic.js"></script><link rel="stylesheet" href="/style.css">
				<script type="module" src="/entry.js"></script><script type="module" src="/entry.js"></script>`)
		case "/style.css":
			wait(&entries, 4, started)
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, "body{color:blue}")
		case "/classic.js", "/defer.js":
			wait(&entries, 4, started)
			fmt.Fprintf(w, `document.title+=%q`, r.URL.Path)
		case "/entry.js":
			wait(&entries, 4, started)
			fmt.Fprint(w, `import "./a.js"; import "./b.js"; document.title+="/done"`)
		case "/a.js", "/b.js":
			wait(&imports, 2, linked)
			fmt.Fprintf(w, `document.title+=%q`, r.URL.Path)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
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
	if h.Title != "start/classic.js/defer.js/a.js/b.js/done" || entries.Load() != 4 || imports.Load() != 2 {
		t.Fatalf("title %q, startup requests %d, imports %d", h.Title, entries.Load(), imports.Load())
	}
}

func TestSupervisedJavaScriptToggle(t *testing.T) {
	launches := scriptWorkers(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>static</title><script>document.querySelector("title").textContent="scripted"</script>`)
	}))
	defer srv.Close()
	tab := newTab(t)
	for i, step := range []struct {
		action, path  string
		disabled      bool
		title, reload string
	}{
		{"load", "/", false, "scripted", ""},
		{"follow", "/next", false, "scripted", ""},
		{"back", "", true, "static", ""},
		{"reload", "", false, "scripted", "miss · settings changed"},
		{"reload", "", false, "scripted", "miss · JavaScript changed document"}, // Identical HTML still runs startup scripts.
		{"reload", "", true, "static", "miss · settings changed"},
		{"reload", "", true, "static", "hit"},
	} {
		r := request{Type: "layout", Generation: i + 1, RequestID: int64(i + 1), Action: step.action, Width: 400, Scale: 1, Native: true, Initial: true, DisableJavaScript: step.disabled}
		if step.path != "" {
			r.URL = srv.URL + step.path
		}
		h, err := tab.layoutReply(r)
		if h.ReloadLayout != step.reload {
			t.Errorf("step %d: reload %q want %q", i, h.ReloadLayout, step.reload)
		}
		if err != nil || h.Title != step.title {
			t.Fatalf("step %d: title %q want %q, %v", i, h.Title, step.title, err)
		}
	}
	if len(*launches) != 4 {
		t.Fatalf("started %d workers, want 4", len(*launches))
	}
}

func TestSupervisedScriptPolicy(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	var launched int
	worker.Open = func(k worker.Kind) (*worker.Pipes, error) { launched++; return nil, io.ErrClosedPipe }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/header" {
			w.Header().Set("Content-Security-Policy", "script-src 'none'")
		}
		if r.URL.Path == "/meta" {
			fmt.Fprint(w, `<meta http-equiv="Content-Security-Policy" content="script-src 'none'">`)
		}
		if r.URL.Path == "/integrity" {
			// A classic script with integrity uses the module loader for CORS.
			// The loopback page cannot load it, but must still render.
			fmt.Fprint(w, `<script src="https://cdn.example/app.js" integrity="sha256-LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ="></script><p>fallback</p>`)
			return
		}
		fmt.Fprint(w, `<title>static</title><p>original</p><script>document.title="wrong"</script><noscript>fallback</noscript>`)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	// A second direct visit must retry the script, even when the previous
	// worker failed and left only the static fallback visible.
	paths := []string{"/header", "/header", "/header", "/meta", "/off", "/fail", "/integrity", "/fail"}
	for i, path := range paths {
		r := request{Type: "layout", Generation: i + 1, RequestID: int64(i + 1), URL: srv.URL + path, Width: 400, Scale: 1, Native: true, Geometry: binaryGeometry, DisableJavaScript: path == "/off"}
		if i == 1 {
			r.Format = "TXT"
		} else if i == 2 {
			r.Format = "HTML"
		}
		if err := json.NewEncoder(&in).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for i := range paths {
		h, data := readFrame(t, rd)
		if h.Type != "layout" || !bytes.Contains(data, []byte("fallback")) {
			t.Errorf("step %d: %s %s", i, h.Type, h.Text)
		}
	}
	if launched != 2 {
		t.Fatalf("launched %d workers, want both visits to /fail", launched)
	}
}

// TestMacJavaScript uses the signed XPC services and bundled worker without
// any test launcher or -js opt-in. Check the displayed DOM, not script source.
func TestMacJavaScript(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" || os.Getenv("ELSE_SUPERVISED") == "" {
		t.Skip("requires signed supervised app")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/classic":
			fmt.Fprint(w, `<p>original</p><script>fetch("/data").then(r=>r.text()).then(s=>document.querySelector("p").textContent=s)</script>`)
		case "/data":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "classic result")
		case "/module":
			fmt.Fprint(w, `<p>original</p><script type=module src="/start.js"></script>`)
		case "/start.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `document.querySelector("p").textContent="module result"`)
		case "/click":
			// Each button is of a kind that has a native view of its own.
			fmt.Fprint(w, `<!doctype html><p>original</p><div style="position:fixed;bottom:0;left:0;right:0;height:80px;background:white">
<button style="background:red" data-to="submit closed">Reject</button><button type=button data-to="button closed">Accept</button>
<form action="/csp"><button data-to="form closed">Send</button></form></div><script>
document.querySelector("form").onclick=e=>e.preventDefault()
for(const b of document.querySelectorAll("button"))b.onclick=()=>{document.querySelector("p").textContent=b.dataset.to;document.querySelector("div").remove()}</script>`)
		case "/csp":
			w.Header().Set("Content-Security-Policy", "script-src 'none'")
			fmt.Fprint(w, `<p>static result</p><script>document.querySelector("p").textContent="wrong"</script>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	nativeFixture(t, "--javascript-fixture", srv.URL)
	signedScriptAssets(t)
}

// The first GET can only complete if the second starts while it is in flight.
// Promise.all must still return the two bodies in the original order.
func checkParallelReads(t *testing.T) {
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<title>waiting</title><script>
 Promise.all([fetch("/a").then(r=>r.text()),fetch("/b").then(r=>r.text())])
 .then(values=>document.querySelector("title").textContent=values.join(""));
 </script>`)
		case "/a":
			select {
			case <-ready:
			case <-time.After(3 * time.Second):
				t.Error("independent reads ran serially")
			}
			fmt.Fprint(w, "first")
		case "/b":
			close(ready)
			fmt.Fprint(w, "second")
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	if err := json.NewEncoder(&in).Encode(request{Type: "layout", RequestID: 1, Generation: 1, Native: true, URL: srv.URL, Width: 480, Viewport: 300, Scale: 1}); err != nil {
		t.Fatal(err)
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	h, _ := readFrame(t, bufio.NewReader(&out))
	if h.Title != "firstsecond" {
		t.Fatalf("title %q, %s", h.Title, h.Text)
	}
}

func TestSupervisedScriptRestrictions(t *testing.T) {
	scriptWorkers(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>page</title><button onclick="document.title += ' clicked'">Click</button>
		<script>
		document.querySelector("button").click();
		try { document.title += eval("' compiled'") } catch (e) { document.title += " " + e.name }
		</script>`)
	}))
	defer srv.Close()
	tab := newTab(t)
	for i, tc := range []struct {
		handlers, dynamic bool
		title             string
	}{
		{true, false, "page compiled"},
		{false, true, "page clicked EvalError"},
		{true, true, "page EvalError"},
		{false, false, "page clicked compiled"},
	} {
		r := request{Type: "layout", Generation: i + 1, RequestID: int64(i + 1), Action: "reload", Width: 400, Scale: 1, Native: true, Initial: true}
		if i == 0 {
			r.Action, r.URL = "load", srv.URL+"/"
		}
		r.ScriptRestrictions.InlineHandlers = tc.handlers
		r.ScriptRestrictions.DynamicCode = tc.dynamic
		h, err := tab.layoutReply(r)
		if err != nil || h.Title != tc.title {
			t.Fatalf("step %d: title %q want %q, %v", i, h.Title, tc.title, err)
		}
	}
}

func TestSupervisedSiteJavaScript(t *testing.T) {
	launches := scriptWorkers(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>static</title><script>document.querySelector("title").textContent="scripted"</script>`)
	}))
	defer srv.Close()
	tab := newTab(t)
	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	allow := map[string]bool{"127.0.0.1": true}
	for i, step := range []struct {
		action, address string
		off             bool
		sites           map[string]bool
		scripted        bool
	}{
		{"load", other + "/redirect", true, allow, false},
		{"load", srv.URL + "/redirect", true, allow, true},
		{"load", other + "/two", true, allow, false},
		{"back", "", true, nil, false},
		{"reload", "", true, allow, true},
		{"reload", "", false, map[string]bool{"127.0.0.1": false}, false},
	} {
		r := request{Type: "layout", Generation: i + 1, RequestID: int64(i + 1), Action: step.action, URL: step.address, Width: 400, Scale: 1, Native: true, Initial: true, DisableJavaScript: step.off, JavaScriptSites: step.sites}
		h, err := tab.layoutReply(r)
		if err != nil || (h.Title == "scripted") != step.scripted || h.JavaScriptDisabled == step.scripted {
			t.Fatalf("step %d: %s %q disabled=%v err=%v", i, h.URL, h.Title, h.JavaScriptDisabled, err)
		}
	}
	if len(*launches) != 2 {
		t.Fatalf("got %d workers, want 2", len(*launches))
	}
}
