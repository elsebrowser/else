package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func TestStaticRevisit(t *testing.T) {
	for _, mode := range []string{"fresh", "cached", "follow", "changed", "policy", "stale-css", "validated-css", "changed-css", "failed-css", "no-store-css", "no-store", "form", "resize", "reload", "clear", "filter", "cross-site", "query", "script-setting", "font-setting", "handler-setting", "eval-setting"} {
		t.Run(mode, func(t *testing.T) {
			var docs, sheets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/away":
					io.WriteString(w, "<title>Away</title><p style='height:2000px'>away")
				case "/style":
					n := sheets.Add(1)
					w.Header().Set("Content-Type", "text/css")
					w.Header().Set("Cache-Control", "max-age=0")
					switch mode {
					case "validated-css":
						w.Header().Set("ETag", `"v1"`)
						if n == 2 {
							if r.Header.Get("If-None-Match") != `"v1"` {
								t.Error("missing stylesheet validator")
							}
							w.WriteHeader(http.StatusNotModified)
							return
						}
					case "changed-css":
						if n == 2 {
							io.WriteString(w, "p{height:4000px}")
							return
						}
					case "failed-css":
						if n == 2 {
							w.WriteHeader(http.StatusNotFound)
							return
						}
					case "no-store-css":
						w.Header().Set("Cache-Control", "no-store")
					case "stale-css":
					default:
						w.Header().Set("Cache-Control", "max-age=3600")
					}
					io.WriteString(w, "p{height:2000px}")
				default:
					n := docs.Add(1)
					w.Header().Set("Cache-Control", "max-age=0")
					if mode == "cached" {
						w.Header().Set("Cache-Control", "max-age=600")
					}
					if mode == "no-store" && n == 2 {
						w.Header().Set("Cache-Control", "no-store")
					}
					if mode == "policy" && n == 2 {
						w.Header().Set("Content-Security-Policy", "form-action 'none'")
					}
					title := "First"
					if mode == "changed" && n == 2 {
						title = "Changed"
					}
					fmt.Fprintf(w, "<title>%s</title><link rel=stylesheet href=/style><p>hello</p>", title)
					if mode == "form" || mode == "stale-css" {
						io.WriteString(w, `<form action="/search"><input type=search name=q value="initial"><input type=checkbox checked></form>`)
					}
				}
			}))
			defer srv.Close()
			var in, out bytes.Buffer
			enc := json.NewEncoder(&in)
			r := request{Type: "layout", Width: 480, Viewport: 300, Scale: 1, Native: true, Initial: true, FixedLayers: true, Geometry: binaryGeometry}
			send := func(action, path string, top int) {
				r.RequestID++
				r.Generation++
				r.Action, r.URL, r.PreviousTop = action, srv.URL+path, top
				if err := enc.Encode(r); err != nil {
					t.Fatal(err)
				}
			}
			send("load", "/", 0)
			if mode != "reload" {
				send("follow", "/away", 345)
			}
			if mode == "resize" {
				r.Width++
			}
			if mode == "filter" {
				r.DisableDomainBlocking = true
			}
			if mode == "cross-site" {
				r.DisableCrossSiteBlocking = true
			}
			if mode == "handler-setting" {
				r.ScriptRestrictions.InlineHandlers = true
			}
			if mode == "eval-setting" {
				r.ScriptRestrictions.DynamicCode = true
			}
			if mode == "font-setting" {
				r.TrustedFontsOnly = true
			}
			if mode == "script-setting" {
				r.DisableJavaScript = true
			}
			if mode == "clear" {
				enc.Encode(request{Type: "clearCache"})
			}
			action := "load"
			if mode == "follow" || mode == "reload" {
				action = mode
			}
			dest := "/"
			if mode == "query" {
				dest += "?other"
			}
			send(action, dest, 123)
			fast := mode == "fresh" || mode == "follow" || mode == "cached" || mode == "form" || mode == "stale-css" || mode == "validated-css"
			if fast {
				send("back", "", 12)
				send("back", "", 23)
			}
			err := service.Serve(t.Context(), &in, &out, fixturePeer)
			if err != nil {
				t.Fatal(err)
			}
			rd := bufio.NewReader(&out)
			var last int64
			frame := func(title string, top int) event {
				t.Helper()
				h, _ := readFrame(t, rd)
				var reuse int64
				if mode == "reload" {
					reuse = last
				}
				if h.Type != "layout" || h.Title != title || h.Target != top || h.LayoutID <= last || h.Timing == nil || h.ReuseDocumentFrom != reuse {
					t.Fatalf("got %q %q %s top %d id %d after %d", h.Type, h.Title, h.Text, h.Target, h.LayoutID, last)
				}
				last = h.LayoutID
				return h
			}
			frame("First", 0)
			if mode != "reload" {
				frame("Away", 0)
			}
			if mode == "clear" {
				readFrame(t, rd)
			}
			title := "First"
			if mode == "changed" {
				title = "Changed"
			}
			h := frame(title, 0)
			if mode == "form" || mode == "stale-css" {
				if len(h.Forms) != 1 || h.Forms[0].Action != srv.URL+"/search" || len(h.Controls) != 2 ||
					h.Controls[0].Value != "initial" || !h.Controls[1].Checked {
					t.Fatalf("missing form defaults: %+v %+v", h.Forms, h.Controls)
				}
			}
			if mode == "changed-css" && h.DocumentHeight < 4000 || mode == "failed-css" && h.DocumentHeight >= 2000 {
				t.Fatalf("stale CSS, height %d", h.DocumentHeight)
			}
			wantReuse := fast || mode == "reload"
			if (h.Timing.Prepare == 0 && h.Timing.Parse == 0 && h.Timing.Layout == 0) != wantReuse || h.Timing.Fetch == 0 {
				t.Fatalf("wanted reuse %v, got %+v", wantReuse, h.Timing)
			}
			if fast {
				frame("Away", 123)
				frame("First", 345)
			}
			wantSheets := int32(1)
			switch mode {
			case "stale-css", "validated-css", "changed-css", "failed-css", "no-store-css", "clear":
				wantSheets = 2
			}
			// The second Back rebuilds the older visit from its saved HTML.
			if mode == "stale-css" || mode == "validated-css" {
				wantSheets++
			}
			wantDocs := int32(2)
			if mode == "cached" {
				wantDocs = 1
			}
			if docs.Load() != wantDocs || sheets.Load() != wantSheets {
				t.Fatalf("%d documents, %d stylesheets", docs.Load(), sheets.Load())
			}
		})
	}
}

func TestDecodedRevisit(t *testing.T) {
	prev := content.NativeImages
	decoder := new(fixtureImages)
	content.NativeImages = decoder
	defer func() { content.NativeImages = prev }()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/img" {
			hits.Add(1)
			w.Header().Set("Content-Type", "image/avif")
			w.Header().Set("Cache-Control", "max-age=600")
			io.WriteString(w, "fixture")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>%s</title><img src=/img>", r.URL.Path)
	}))
	defer srv.Close()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	for n := 1; n <= 5; n++ {
		if n == 3 {
			enc.Encode(request{Type: "trim"})
		}
		if n == 5 {
			enc.Encode(request{Type: "clearCache"})
		}
		enc.Encode(request{Type: "layout", RequestID: int64(n), Generation: n, URL: fmt.Sprintf("%s/%d", srv.URL, n), Native: true, Initial: true, Width: 500, Viewport: 300, Scale: 1})
	}
	err := service.Serve(t.Context(), &in, &out, fixturePeer)
	if err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for n := 1; n <= 5; n++ {
		if n == 5 {
			readFrame(t, rd)
		}
		if h, _ := readFrame(t, rd); h.Type != "layout" || h.Title != fmt.Sprintf("/%d", n) {
			t.Fatalf("step %d: %s %s", n, h.Type, h.Text)
		}
	}
	if hits.Load() != 2 || decoder.calls != 3 {
		t.Fatalf("fetches %d, decodes %d", hits.Load(), decoder.calls)
	}
}

func TestReloadLayoutKey(t *testing.T) {
	for _, mode := range []string{"same", "body", "ages", "mixed", "query", "policy", "resize", "style", "clear", "no-store", "css"} {
		t.Run(mode, func(t *testing.T) {
			var docs atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/style" {
					w.Header().Set("Content-Type", "text/css")
					w.Header().Set("Cache-Control", "max-age=0")
					if mode == "css" && docs.Load() > 1 {
						io.WriteString(w, "p{height:4000px}")
					} else {
						io.WriteString(w, "p{height:2000px}")
					}
					return
				}
				n := docs.Add(1)
				if mode == "query" && n == 2 {
					http.Redirect(w, r, "/item?id=2", http.StatusFound)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				w.Header().Set("Cache-Control", "private; max-age=0")
				if n == 2 && mode == "policy" {
					w.Header().Set("Content-Security-Policy", "form-action 'none'")
				}
				if mode == "no-store" {
					w.Header().Set("Cache-Control", "no-store")
				}
				io.WriteString(w, "<link rel=stylesheet href=/style><p>article")
				if mode == "ages" || mode == "mixed" {
					fmt.Fprintf(w, "<a>%d minutes ago</a><span>%d hours ago</span>", n+8, n+1)
				}
				if n == 2 && (mode == "body" || mode == "mixed") {
					io.WriteString(w, "<p>new comment")
				}
			}))
			defer srv.Close()
			tab := newTab(t)
			r := request{Type: "layout", Action: "load", URL: srv.URL + "/item?id=1", Native: true, Initial: true, RequestID: 1, Generation: 1, Motion: true, Width: 480, Viewport: 300, FixedLayers: true, Scale: 1, Geometry: binaryGeometry}
			first, err := tab.layoutReply(r)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := tab.render(request{Type: "frame", RequestID: 2, Generation: 1, LayoutID: first.LayoutID, Scale: 1, Time: 1}); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "resize":
				r.Width++
			case "style":
				r.WebStyles = map[string]string{"": "p{color:red}"}
			case "clear":
				tab.exchange(request{Type: "clearCache"})
			}
			r.Action, r.RequestID, r.Generation = "reload", 3, 2
			h, err := tab.layoutReply(r)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"same":     "hit",
				"ages":     "miss · HTML changed · only relative times changed (2)",
				"mixed":    "miss · HTML changed · 2 relative time changes, then line 1, byte 89",
				"body":     "miss · HTML changed · first difference at line 1, byte 44",
				"query":    "miss · URL changed",
				"resize":   "miss · view changed",
				"style":    "miss · user styles changed",
				"clear":    "miss · cache cleared",
				"css":      "miss · resource validation failed",
				"policy":   "miss · document policy or cookies changed",
				"no-store": "miss · no eligible layout",
			}
			if h.ReloadLayout != want[mode] || first.ReloadLayout != "" {
				t.Errorf("reload result %q, initial %q", h.ReloadLayout, first.ReloadLayout)
			}
			if docs.Load() < 2 || h.LayoutID <= first.LayoutID || h.Timing == nil {
				t.Fatal("reload skipped the document check or reused the old navigation ID")
			}
			if mode == "same" {
				if h.ReuseDocumentFrom != first.LayoutID || h.Timing.Layout != 0 || h.Timing.Parse != 0 || h.Timing.Prepare != 0 {
					t.Fatalf("miss: %+v", h.Timing)
				}
			} else if h.ReuseDocumentFrom != 0 || h.Timing.Layout == 0 {
				t.Fatal("stale layout")
			}
			if (mode == "body" || mode == "css") && h.DocumentHeight < 4000 {
				t.Fatal("missing change")
			}
		})
	}
}

// All four paths use the same live renderers. History restores an exact visit
// while reload and link visits must still check the document.
func TestSharedLayoutCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "private, max-age=0")
		fmt.Fprintf(w, "<title>%s</title><p style='height:2000px'>article</p>", r.URL.Query().Get("id"))
	}))
	defer srv.Close()
	tab := newTab(t)
	var last int64
	for i, step := range []struct {
		action, id      string
		leaving, target int
		reuse           bool
	}{
		{"load", "a", 0, 0, false},
		{"follow", "b", 100, 0, false},
		{"follow", "c", 200, 0, false},
		{"follow", "d", 300, 0, false},
		{"back", "c", 400, 300, true},
		{"back", "b", 301, 200, true},
		{"back", "a", 201, 100, true},
		{"forward", "b", 101, 201, true},
		{"forward", "c", 202, 301, true},
		{"forward", "d", 302, 400, true},
		{"follow", "a", 401, 0, true},
		{"reload", "a", 102, 0, true},
		{"back", "d", 103, 401, true},
		{"forward", "a", 402, 103, true},
	} {
		r := request{Action: step.action, Generation: i + 1, RequestID: int64(i + 1), Width: 500, Viewport: 300, Scale: 1, Native: true, Initial: true, FixedLayers: true, PreviousTop: step.leaving}
		if step.action == "load" || step.action == "follow" {
			r.URL = srv.URL + "/item?id=" + step.id
		}
		h, err := tab.layoutReply(r)
		if err != nil || h.Title != step.id || h.Target != step.target || h.LayoutID <= last || h.Timing == nil {
			t.Fatalf("step %d %s: %q at %d, layout %d, error %v", i, step.action, h.Title, h.Target, h.LayoutID, err)
		}
		if (h.Timing.Layout == 0 && h.Timing.Parse == 0 && h.Timing.Prepare == 0) != step.reuse {
			t.Fatalf("step %d %s: want reuse %v, got %+v", i, step.action, step.reuse, h.Timing)
		}
		if (step.action == "reload") != (h.ReuseDocumentFrom == last && last != 0) {
			t.Fatalf("step %d: unexpected pixel reuse %d", i, h.ReuseDocumentFrom)
		}
		last = h.LayoutID
	}
	if hits.Load() != 6 {
		t.Fatalf("got %d document requests, want 6", hits.Load())
	}
}

// A changed frame or viewport origin isn't a new document. Reload should
// start at the original position and never display a previous hover state.
func TestReloadAfterViewportUpdates(t *testing.T) {
	for _, mode := range []string{"scroll", "fixed", "pointer", "hover", "press", "hover-size", "transition", "fade-out", "click"} {
		t.Run(mode, func(t *testing.T) {
			css := ""
			switch mode {
			case "fixed":
				css = "body{background:linear-gradient(red,blue) fixed}"
			case "hover", "press", "click":
				css = "div:hover{background:blue} div:active{background:lime}"
			case "transition", "fade-out":
				css = "div{transition:background-color 1s linear}div:hover{background-color:blue}"
			case "hover-size":
				css = "div:hover{height:1500px;background:blue}"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, "<!doctype html><style>body{margin:0}div{height:900px;background:red}%s</style><div></div>", css)
			}))
			defer srv.Close()
			tab := newTab(t)
			r := request{Type: "layout", RequestID: 1, Action: "load", URL: srv.URL, Native: true, Initial: true, Cookies: true, DisableJavaScript: true, Width: 480, Viewport: 300, Generation: 1, Motion: true, FixedLayers: true, Scale: 1}
			first, err := tab.layoutReply(r)
			if err != nil {
				t.Fatal(err)
			}
			pixels := func(id int64) []byte {
				_, data, err := tab.render(request{Type: "tile", RequestID: 2, LayoutID: id, TileSize: 512, Scale: 1})
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			initial := pixels(first.LayoutID)
			scroll := r
			scroll.RequestID, scroll.Initial, scroll.Cookies, scroll.PixelsOnly, scroll.Top = 3, false, false, true, 1
			next, err := tab.layoutReply(scroll)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "fixed" && (!next.ScrollDependent || next.LayoutID == first.LayoutID) {
				t.Fatal("did not exercise scroll-dependent layout")
			}
			if mode != "scroll" && mode != "fixed" {
				h, _, err := tab.render(request{Type: "frame", RequestID: 4, LayoutID: next.LayoutID, Generation: 1, Scale: 1, Time: 1, Top: 1, Pointer: &ipc.Pointer{Page: image.Pt(10, 11), Fixed: image.Pt(10, 10), Pressed: mode == "press", Clicked: mode == "click"}})
				if err != nil {
					t.Fatal(err)
				}
				if mode == "transition" || mode == "fade-out" {
					if h.Motion.Wake == nil {
						t.Fatal("transition did not start")
					}
					h, _, err = tab.render(request{Type: "frame", RequestID: 6, LayoutID: h.LayoutID, Generation: 1, Scale: 1, Time: 1.5, Pointer: &ipc.Pointer{Page: image.Pt(10, 11), Fixed: image.Pt(10, 10)}})
					if err != nil || bytes.Equal(initial, pixels(h.LayoutID)) {
						t.Fatal("transition did not progress", err)
					}
					if mode == "fade-out" {
						h, _, err = tab.render(request{Type: "frame", RequestID: 7, LayoutID: h.LayoutID, Generation: 1, Scale: 1, Time: 1.51})
						if err != nil || h.Motion.Wake == nil {
							t.Fatal("missing fade out", err)
						}
					}
				} else if mode == "hover-size" {
					if !h.Motion.Relayout {
						t.Fatal("expected a layout change")
					}
				} else if mode != "pointer" && bytes.Equal(initial, pixels(h.LayoutID)) {
					t.Fatal("hover did not change the picture")
				}
			}
			r.RequestID, r.Generation, r.Action, r.PreviousTop = 5, 2, "reload", 1
			got, err := tab.layoutReply(r)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "click" {
				if got.ReloadLayout == "hit" {
					t.Fatal("reused a click")
				}
				return
			}
			if got.ReloadLayout != "hit" || got.Timing.Parse != 0 || got.Timing.Prepare != 0 || got.Timing.Layout != 0 || got.Target != 0 || got.DocumentHeight != first.DocumentHeight {
				t.Fatalf("%s, timings %+v, top %d height %d", got.ReloadLayout, got.Timing, got.Target, got.DocumentHeight)
			}
			if !bytes.Equal(initial, pixels(got.LayoutID)) {
				t.Fatal("reload retained pointer or scroll styling")
			}
		})
	}
}

// A fresh worker must see a reload navigation, even when its renderer
// keeps the original layout. Only the reload listener prevents the click.
func TestScriptedReload(t *testing.T) {
	for _, mode := range []string{"unchanged", "startup edit", "script changed", "sheet changed", "no-store script"} {
		t.Run(mode, func(t *testing.T) {
			launches := scriptWorkers(t)
			var scripts, sheets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/script.js":
					w.Header().Set("Content-Type", "text/javascript")
					w.Header().Set("Cache-Control", "max-age=0")
					if mode == "no-store script" {
						w.Header().Set("Cache-Control", "no-store")
					}
					n := scripts.Add(1)
					io.WriteString(w, `if (performance.getEntriesByType("navigation")[0].type === "reload") {
 document.addEventListener("click", e=>{e.preventDefault(); document.body.textContent="changed";});
 }`)
					if mode == "startup edit" {
						io.WriteString(w, `if(performance.getEntriesByType("navigation")[0].type==="reload")document.title="updated"`)
					}
					if mode == "script changed" && n > 1 {
						io.WriteString(w, ";window.second=true")
					}
				case "/style.css":
					w.Header().Set("Content-Type", "text/css")
					w.Header().Set("Cache-Control", "max-age=0")
					n := sheets.Add(1)
					if mode == "sheet changed" && n > 1 {
						io.WriteString(w, "body{margin:0;height:3000px}")
					} else {
						io.WriteString(w, "body{margin:0;height:2000px}")
					}
				default:
					w.Header().Set("Content-Type", "text/html")
					io.WriteString(w, `<title>original</title><link rel="stylesheet" href="/style.css"><body><a href="#x">Click me</a><script src="/script.js"></script>`)
				}
			}))
			defer srv.Close()
			tab := newTab(t)
			r := request{Type: "layout", URL: srv.URL, Native: true, Motion: true, Width: 400, Viewport: 300, Scale: 1, Initial: true, Action: "load", Generation: 1, RequestID: 1}
			first, err := tab.layoutReply(r)
			if err != nil {
				t.Fatal(err)
			}
			r.Action = "reload"
			r.Generation++
			r.RequestID++
			h, err := tab.layoutReply(r)
			if err != nil || h.Timing == nil || len(*launches) != 2 || h.LayoutID == first.LayoutID {
				t.Fatalf("reload: %v, %d launches, layout %d", err, len(*launches), h.LayoutID)
			}
			if mode != "unchanged" {
				if h.ReloadLayout == "hit" || h.Timing.Layout == 0 {
					t.Fatalf("stale hit for %s", mode)
				}
				if mode == "startup edit" && h.Title != "updated" {
					t.Fatal("lost startup mutation")
				}
				if mode == "sheet changed" && h.DocumentHeight == first.DocumentHeight {
					t.Fatal("lost updated CSS")
				}
				return
			}
			if h.ReloadLayout != "hit" || h.Timing.Layout != 0 || h.Timing.Prepare != 0 || h.Timing.Parse == 0 {
				t.Fatalf("%s %+v", h.ReloadLayout, h.Timing)
			}
			f := tab.exchange(request{Type: "frame", RequestID: 3, Generation: 2, Scale: 1, LayoutID: h.LayoutID, Time: 1, Pointer: &ipc.Pointer{Page: image.Pt(6, 6), Clicked: true}})
			if f.header.Motion == nil || !f.header.Motion.Prevented || (!f.header.Motion.Relayout && len(f.header.Motion.Changed) == 0) {
				t.Fatalf("reload listener failed: %+v %s", f.header.Motion, f.header.Text)
			}
			r.Generation++
			r.RequestID = 4
			h, err = tab.layoutReply(r)
			if err != nil || h.ReloadLayout == "hit" || h.Title != "original" || len(*launches) != 3 {
				t.Fatalf("edited document reused: %s %v", h.ReloadLayout, err)
			}
		})
	}
}
