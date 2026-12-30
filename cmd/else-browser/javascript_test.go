package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// make test-js builds the actual opt-in pair into a private directory.
func TestJavaScript(t *testing.T) {
	binary := os.Getenv("ELSE_TEST_CLI")
	if binary == "" {
		t.Skip("requires make test-js")
	}
	foreign := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("cross-origin script requested") }))
	defer foreign.Close()
	var requests atomic.Int32
	const page = `<p id="result">static</p><noscript>fallback</noscript>
 <script type="application/json">invalid JS</script>
 <template><script>throw Error()</script></template>
 <script nomodule src="/unused"></script>
 <script>const message=document.querySelector("noscript")?.textContent==="" ? "updated" : "missing placeholder"</script>
 <script>document.getElementById("result").textContent = message</script>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/deferred":
			fmt.Fprint(w, `<p>static</p><script defer src="/library.js"></script>
 <script>window.library.initialize()</script>`)
			return
		case "/library.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `window.library={initialize(){document.querySelector("p").textContent="initialized"}};
 document.querySelector("p").textContent="deferred"`)
			return
		case "/platform":
			fmt.Fprint(w, `<p>static</p><script>
 const address = new URL("../?q=hello+world",location.href);
 const bytes = new TextEncoder().encode(address.searchParams.get("q"));
 const copy = structuredClone(bytes,{transfer:[bytes.buffer]});
 if (bytes.byteLength !== 0) throw Error("original still attached");
 document.querySelector("p").textContent=atob(btoa(new TextDecoder().decode(copy)));
 </script>`)
			return
		case "/shadow":
			fmt.Fprint(w, `<x-greeting><span slot=label>updated</span><i>hidden</i></x-greeting>
 <script type=module>
 class Greeting extends HTMLElement {
 connectedCallback(){
 const root=this.attachShadow({mode:"open"});
 root.innerHTML='<style>:host{display:block}</style><p><slot name="label">fallback</slot></p>';
 }
 }
 customElements.define("x-greeting",Greeting);
 </script>`)
			return
		case "/modules":
			fmt.Fprint(w, `<base href="/assets/"><p id=result>static</p>
 <script type="module" src="entry.js"></script>
 <script>window.order="up"</script>
 <script type="module">import {end} from "./lib/end.js";document.querySelector("p").textContent=order+end</script>`)
			return
		case "/assets/entry.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `import './lib/end.js'; order+="dat"`)
			return
		case "/assets/lib/end.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `export const end="ed"`)
			return
		case "/fetch":
			fmt.Fprint(w, `<base href="/assets/"><p id=result>static</p>
 <script>(async()=>{
 const result=document.getElementById('result');
 const response=await fetch('slow');
 if(!response.ok||!response.url.endsWith('/assets/slow'))return;
 const data=await response.json();
 const missing=await fetch('/missing');
 if(missing.status!==404||missing.ok)return;
 result.textContent=data.title+await missing.text();
 })()</script>`)
			return
		case "/assets/slow":
			// Waiting for the browser does not consume the one-second VM allowance.
			time.Sleep(1100 * time.Millisecond)
			fmt.Fprint(w, `{"title":"up"}`)
			return
		case "/missing":
			w.WriteHeader(404)
			fmt.Fprint(w, "dated")
			return
		case "/external":
			fmt.Fprintf(w, `<base href="/assets/"><div id=result>static</div>
 <script>window.order="a"</script>
 <script defer src="end.js"></script>
 <script src="start.js">throw Error()</script>
 <script src="wrong.js"></script>
 <script integrity="sha384-invalid" src="/assets/wrong-hash.js"></script>
 <script integrity="sha256-old sha384-q9d5RIa3kVV26DDW3xYIHg3drcvhPqYwV6rtQXf000gyEVDi3RyF7i0lRJeBNwBt" src="/assets/hash.js"></script>
 <script src="%s"></script><script src="redirect.js"></script>
 <script>order+="c"</script>`, foreign.URL)
			return
		case "/assets/redirect.js":
			http.Redirect(w, r, foreign.URL, 302)
			return
		case "/assets/wrong-hash.js", "/assets/hash.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `order+="h";`)
			return
		case "/assets/wrong.js":
			fmt.Fprint(w, "throw Error()")
			return
		case "/assets/start.js", "/assets/end.js":
			requests.Add(1)
			w.Header().Set("Content-Type", "application/javascript")
			if r.URL.Path == "/assets/start.js" {
				fmt.Fprint(w, `order+="b";`)
			} else {
				fmt.Fprint(w, `document.querySelector("#result").innerHTML="<strong>"+order+"d</strong>"`)
			}
			return
		case "/header":
			w.Header().Set("Content-Security-Policy", "script-src 'none'")
			fmt.Fprint(w, `<script src="/unused"></script>`)
		case "/meta":
			fmt.Fprint(w, `<script src="/unused"></script><meta http-equiv="Content-Security-Policy" content="script-src 'none'">`)
		case "/unused":
			t.Error("requested external script")
		case "/expected":
			fmt.Fprint(w, `<p id="result">updated</p>`)
			return
		}
		fmt.Fprint(w, page)
		switch r.URL.Path {
		case "/error":
			fmt.Fprint(w, "<script>throw Error()</script>")
		}
	}))
	defer server.Close()
	run := func(path string, args ...string) (string, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append(args, server.URL+path)...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err, stderr.String())
		}
		return string(out), stderr.String()
	}
	if off, diag := run("/external"); strings.TrimSpace(off) != "static" || diag != "" || requests.Load() != 0 {
		t.Fatal(off, diag, requests.Load())
	}
	on, skipped := run("/external", "-js")
	if strings.TrimSpace(on) != "abhcd" || strings.Count(skipped, "\n") != 4 || requests.Load() != 2 {
		t.Fatal(on, skipped, requests.Load())
	}
	for _, message := range []string{"not loaded: " + server.URL + "/assets/wrong.js", "hash doesn't match: " + server.URL + "/assets/wrong-hash.js", "script blocked by same-origin policy: " + foreign.URL, "not loaded: " + server.URL + "/assets/redirect.js"} {
		if !strings.Contains(skipped, message) {
			t.Errorf("no %q in %q", message, skipped)
		}
	}
	if on, diag := run("/deferred", "-js"); strings.TrimSpace(on) != "deferred" || strings.Contains(diag, "JavaScript skipped") {
		t.Fatal(on, diag)
	}
	if on, diag := run("/platform", "-js"); strings.TrimSpace(on) != "hello world" || diag != "" {
		t.Fatal(on, diag)
	}
	off, diag := run("/")
	if !strings.Contains(off, "static") || !strings.Contains(off, "fallback") || diag != "" {
		t.Fatal(off, diag)
	}
	if on, diag := run("/", "-js"); strings.TrimSpace(on) != "updated" || diag != "" {
		t.Fatal(on, diag)
	}
	for _, path := range []string{"/header", "/meta", "/error"} {
		out, diag := run(path, "-js")
		if out != off || strings.Contains(diag, "JavaScript skipped") != (path == "/error") {
			t.Errorf("%s: %q %q", path, out, diag)
		}
	}
	png := func(path string, args ...string) []byte {
		file := filepath.Join(t.TempDir(), "page.png")
		if _, diag := run(path, append(args, "-png", file)...); diag != "" {
			t.Fatal(diag)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !bytes.Equal(png("/shadow", "-js"), png("/expected")) {
		t.Fatal("shadow slot differs from static equivalent")
	}
	if !bytes.Equal(png("/modules", "-js"), png("/expected")) {
		t.Fatal("module imports or deferred order missing from PNG")
	}
	if !bytes.Equal(png("/fetch", "-js"), png("/expected")) {
		t.Fatal("asynchronous DOM changes missing from PNG")
	}
	if !bytes.Equal(png("/", "-js"), png("/expected")) {
		t.Fatal("scripted PNG differs from static equivalent")
	}
}
