package javascript

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/test/internal/fixture"
)

// make test-js builds this test beside the optional JavaScript worker.
func requireWorker(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "else-js")); os.IsNotExist(err) {
		t.Skip("requires make test-js")
	}
}

func TestRustBookJavaScript(t *testing.T) {
	requireWorker(t)
	const chapter = "/book/ch01-02-hello-world.html"
	root := filepath.Join(fixture.Dir(t, "sites"), "rustdoc")
	files := http.FileServer(http.Dir(root))
	prefix := "rustdoc-js"
	var scripts http.Handler
	if dir := os.Getenv("ELSE_RUST_BOOK_SCRIPTS"); dir != "" {
		prefix += "-full"
		scripts = http.StripPrefix("/book/", http.FileServer(http.Dir(dir)))
	}
	var served atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hide ReadFrom, as some sandboxes block the sendfile call it makes.
		w = struct{ http.ResponseWriter }{w}
		if scripts != nil && strings.HasSuffix(r.URL.Path, ".js") {
			served.Add(1)
			scripts.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == chapter {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer server.Close()
	for _, width := range []int{390, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			c := client.New()
			b := session.New(c)
			b.SetViewport(width, 0)
			served.Store(0)
			b.EnableJavaScript(func(err error) {
				// The saved page has only one of its scripts.
				if scripts != nil || !strings.HasPrefix(err.Error(), "script not loaded: "+server.URL+"/book/") {
					t.Error(err)
				}
			})
			if err := b.Open(t.Context(), server.URL+chapter); err != nil {
				t.Fatal(err)
			}
			page := b.Page()
			if scripts != nil {
				if served.Load() != 8 || len(selector.QueryAll(page.DOM, "pre code .hljs-string")) == 0 {
					t.Fatalf("expected eight scripts and highlighted code, saw %d requests", served.Load())
				}
			}
			for _, query := range []string{"mdbook-sidebar-scrollbox a.active", "mdbook-sidebar-scrollbox .on-this-page a.header-in-summary"} {
				if len(selector.QueryAll(page.DOM, query)) == 0 {
					t.Error("missing generated content", query)
				}
			}
			current := selector.QueryAll(page.DOM, "mdbook-sidebar-scrollbox a.current-header")
			if len(current) != 1 {
				t.Fatalf("expected one current section, got %d", len(current))
			}
			if href, _ := state.Attr(current[0], "href"); href != "#hello-world" {
				t.Errorf("initial section %q", href)
			}
			if len(selector.QueryAll(page.DOM, "iframe")) != 0 {
				t.Error("noscript frame retained")
			}
			prepared, err := graphics.PrepareWidth(t.Context(), c, page, width)
			if err != nil {
				t.Fatal(err)
			}
			list, err := prepared.Layout(width)
			if err != nil {
				t.Fatal(err)
			}
			links := selector.QueryAll(page.DOM, `mdbook-sidebar-scrollbox a[href="ch01-01-installation.html"]`)
			if len(links) != 1 {
				t.Fatalf("expected one sidebar installation link, got %d", len(links))
			}
			visible := false
			for _, a := range list.Links {
				if a.Node == links[0] && a.Bounds.Overlaps(list.Bounds) {
					hit := list.HitTest(a.Bounds.Min.Add(a.Bounds.Size().Div(2)))
					visible = hit != nil && hit.Node == a.Node && hit.URL.Path == "/book/ch01-01-installation.html"
					if visible {
						break
					}
				}
			}
			if visible != (width == 1280) {
				t.Errorf("sidebar chapter link visible = %t at width %d", visible, width)
			}
			if *fixture.WriteRenders {
				canvas, err := raster.Paint(list, list.Bounds, 1)
				if err != nil {
					t.Fatal(err)
				}
				fixture.Save(t, fmt.Sprintf("%s-%d.png", prefix, width), canvas)
			}
		})
	}
}

func TestJavaScriptFetch(t *testing.T) {
	requireWorker(t)
	foreign := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("foreign destination contacted") }))
	defer foreign.Close()
	var hits, writes atomic.Int32
	started, stopped := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/startup":
			fmt.Fprint(w, `<template><script>throw Error("inert")</script></template><p>start</p>
<script type=importmap>{"imports":{"answer":"/lib.js","alias/":"/pkg/"}}</script>
<script>document.write('<script src="/written.js"><\/script>');</script>
<script>
 const p=document.querySelector("p");
 if(window.written!==true)throw Error("written script order");
 const xhr=new XMLHttpRequest();
 xhr.open("GET","/xhr");
 xhr.onload=()=>p.textContent+=xhr.responseText;
 xhr.send();
 const blocked=new XMLHttpRequest();
 blocked.open("GET","/redirect");
 blocked.onerror=()=>p.textContent+="-blocked";
 blocked.send();
</script>
<script type=module>import {answer} from "answer";document.querySelector("p").textContent=answer</script>`)
		case "/timezone":
			fmt.Fprint(w, `<p>loading</p><script type=module>
 const ny = new Intl.DateTimeFormat("en-US", {timeZone: "America/New_York", hour: "2-digit", hourCycle: "h23"});
 const hour = month => ny.formatToParts(Date.UTC(2026, month, 15, 12)).find(p => p.type === "hour").value;
 document.querySelector("p").textContent = hour(0) + "," + hour(6);
 </script>`)
		case "/transform":
			fmt.Fprint(w, `<p>loading</p><script type=module>
 class Append extends TransformStream {
   constructor() { super({flush(c) { c.enqueue(new TextEncoder().encode("!")); }}); }
 }
 const body = new Blob(["ready"]).stream().pipeThrough(new Append());
 new Response(body).text().then(text => document.querySelector("p").textContent = text);
 </script>`)
		case "/written.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `window.written=document.currentScript.src.endsWith("/written.js")`)
		case "/lib.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `export {answer} from "alias/number.js"`)
		case "/pkg/number.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `export const answer="42"`)
		case "/xhr":
			if r.Method != "GET" || r.Header.Get("Cookie") != "" {
				t.Error("unexpected XHR credentials or method")
			}
			fmt.Fprint(w, "-xhr")
		case "/policy":
			fmt.Fprintf(w, `<base href="%s/"><p>failed</p><script>
 (async()=>{
  const origin=location.origin;
  location.href="%s";
  const reject=async(url,opts)=>{try{await fetch(url,opts);return false}catch(e){return e instanceof TypeError}};
  if(!await reject('relative') || !await reject(origin+'/redirect') ||
     !await reject(origin+'/write',{method:'TRACE'}))return;
  for(const opts of [{method:'PUT',body:'x'},{method:'POST',body:'x'},{headers:{Cookie:'bad'}},{credentials:'include'}])
   if(!(await fetch(origin+'/write',opts)).ok)return;
  if(typeof process!=='undefined'||typeof queueFetch!=='undefined'||typeof require!=='undefined')return;
  const response=await fetch(origin+'/data');
  if(response.headers.get('x-public')!=='yes'||response.headers.has('set-cookie'))return;
  if((await response.clone().bytes()).join()!=='111,107')return;
  document.querySelector('p').textContent=await response.text();
 })();
 </script>`, foreign.URL, foreign.URL)
		case "/write":
			writes.Add(1)
			if r.Header.Get("Cookie") != "" {
				t.Errorf("%s with cookies %q", r.Method, r.Header.Get("Cookie"))
			}
		case "/redirect":
			http.Redirect(w, r, foreign.URL, 302)
		case "/budget":
			fmt.Fprint(w, `<p>failed</p><script>
 Promise.allSettled([fetch('/data'),fetch('/data'),fetch('/data')]).then(results=>{
 document.querySelector('p').textContent=results.map(r=>r.status).join(',');
 });</script>`)
		case "/data":
			w.Header().Set("X-Public", "yes")
			w.Header().Set("Set-Cookie", "hidden=1")
			hits.Add(1)
			fmt.Fprint(w, "ok")
		case "/cancel":
			fmt.Fprint(w, `<script>fetch('/pending')</script>`)
		case "/pending":
			close(started)
			<-r.Context().Done()
			close(stopped)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	b := session.New(client.New())
	b.EnableJavaScript(func(err error) { t.Error(err) })
	check := func(path, want string) {
		t.Helper()
		if err := b.Open(t.Context(), srv.URL+path); err != nil {
			t.Fatal(err)
		}
		p := selector.QueryAll(b.Page().DOM, "p")[0]
		if p.FirstChild.Data != want {
			t.Errorf("%s: got %q", path, p.FirstChild.Data)
		}
	}
	check("/transform", "ready!")
	check("/timezone", "07,08")
	check("/startup", "42-xhr-blocked")
	check("/policy", "ok")
	if hits.Load() != 1 || writes.Load() != 4 || b.Page().ScriptRequests != 6 {
		t.Fatal("incorrect origin or hop accounting", hits.Load(), writes.Load(), b.Page().ScriptRequests)
	}
	old := client.MaxFetchRequests
	defer func() { client.MaxFetchRequests = old }()
	client.MaxFetchRequests = 2
	check("/budget", "fulfilled,fulfilled,rejected")
	if hits.Load() != 3 || b.Page().ScriptBytes != 4 {
		t.Fatal("incorrect fetch budget", hits.Load(), b.Page().ScriptBytes)
	}
	previous := b.Page()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- b.Open(ctx, srv.URL+"/cancel") }()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("no pending fetch")
	}
	if err := <-done; !errors.Is(err, context.Canceled) || b.Page() != previous {
		t.Fatal("cancelled page replaced previous document", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP request survived navigation cancellation")
	}
}
