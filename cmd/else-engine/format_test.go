package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPageFormats(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/original":
			w.Header().Set("Link", `</other>; rel=preload; title="a,b", <data>; rel="alternate"; type="application/json"`)
			fmt.Fprint(w, `<base href="/sub/"><link rel="ALTERNATE" type="text/markdown; charset=utf-8" href="read"><title>Article</title><p>Original</p>`)
		case "/sub/read":
			if r.Header.Get("Accept") != "text/markdown" {
				t.Error("wrong Accept")
			}
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprint(w, "# Reader\n\n[Next](next)")
		case "/data":
			if r.Header.Get("Accept") != "application/json" {
				t.Error("wrong Accept")
			}
			fmt.Fprint(w, "<p>Not JSON</p>")
		case "/sub/next":
			fmt.Fprint(w, `<link rel=index type="text/markdown" href="index"><link rel=alternate type="text/markdown" href="https://other.example/doc"><main><h1>Next</h1><a href="more">Continue</a></main>`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	e := newTab(t)

	r := request{Type: "layout", RequestID: 1, Native: true, URL: srv.URL + "/original", Width: 800, Scale: 1, Initial: true}
	load := func(format string) event {
		r.Generation++
		r.Format = format
		return e.exchange(r).header
	}
	r.WebStyles = map[string]string{"": "a { display: none !important }"}
	var next string
	for _, format := range []string{"", "MD", "TXT", "JSON", "HTML"} {
		h := load(format)
		if format == "JSON" {
			if h.Type != "error" {
				t.Fatal("accepted wrong media type")
			}
			continue
		}
		if h.Type != "layout" || h.Back || h.Forward || h.URL != r.URL || h.Title != "Article" || !slices.Equal(h.Formats, []string{"HTML", "MD", "TXT", "JSON"}) {
			t.Fatal(format, h)
		}
		preferred := format
		if format == "HTML" {
			preferred = ""
		}
		if h.SelectedFormat != format || h.PreferredFormat != preferred {
			t.Fatalf("format %q: got %q, preference %q", format, h.SelectedFormat, h.PreferredFormat)
		}
		switch format {
		case "":
			if requests.Load() != 1 {
				t.Fatal("probed alternates")
			}
		case "MD":
			if len(h.Links) == 0 || h.Links[0].Text != srv.URL+"/sub/next" {
				t.Fatal(h.Links)
			}
			next = h.Links[0].Text
		case "TXT":
			if !strings.Contains(string(e.exchange(request{Type: "source", Generation: r.Generation}).data), "Original") {
				t.Fatal("TXT did not use original")
			}
		}
	}
	if requests.Load() != 3 {
		t.Fatal(requests.Load())
	}
	r.WebStyles = nil
	r.Action, r.URL = "follow", next
	if h := load(""); !h.Back || !slices.Equal(h.Formats, []string{"HTML", "MD", "TXT"}) {
		t.Fatal(h)
	}
	if h := load("MD"); h.Type != "layout" || requests.Load() != 4 || !h.Back || h.URL != next || len(h.Links) != 1 || h.Links[0].Text != srv.URL+"/sub/more" {
		t.Fatal("local reader", h)
	}
	if src := e.exchange(request{Type: "source", Generation: r.Generation}).data; !strings.Contains(string(src), "# Next") {
		t.Fatalf("missing synthesised heading: %s", src)
	}
	r.ReaderCSS = new("a {display:none}")
	if h := load("MD"); h.Type != "layout" || len(h.Links) != 0 || requests.Load() != 4 {
		t.Fatal("local reader style", h)
	}
	if h := load("HTML"); h.Type != "layout" || len(h.Links) != 1 || requests.Load() != 4 {
		t.Fatal("restore original", h)
	}
}

func TestDirectMarkdown(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/guide.md":
			if !strings.HasPrefix(r.Header.Get("Accept"), "text/markdown") {
				t.Error("expected Markdown preference")
			}
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			fmt.Fprint(w, "# Guide\n\n[Next](next.md)")
		case "/next.md":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "# Next\n\n[Another](more)")
		case "/more":
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprint(w, "# More")
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	e := newTab(t)

	r := request{Type: "layout", RequestID: 1, Native: true, URL: srv.URL + "/guide.md?x=1", Width: 800, Scale: 1, Initial: true}
	load := func(action, format string) event {
		r.Generation++
		r.Action, r.Format = action, format
		h := e.exchange(r).header
		if h.Type != "layout" || !slices.Equal(h.Formats, []string{"MD", "TXT"}) {
			t.Fatal(h)
		}
		if format != "TXT" && !strings.Contains(string(e.exchange(request{Type: "dom", Generation: r.Generation}).data), "h1") {
			t.Fatal("missing Markdown heading")
		}
		return h
	}
	first := load("load", "")
	txt := load("load", "TXT")
	if len(txt.Links) < 2 || txt.Links[0].Text != srv.URL+"/next.md" {
		t.Fatal(txt.Links)
	}
	if h := load("load", "MD"); h.Back || h.URL != first.URL || requests.Load() != 1 {
		t.Fatal(h)
	}
	r.URL = first.Links[0].Text
	second := load("follow", "")
	if !second.Back || second.URL != srv.URL+"/next.md" {
		t.Fatal(second)
	}
	r.URL = second.Links[0].Text
	load("follow", "")
	if h := load("back", ""); h.URL != second.URL || !h.Forward {
		t.Fatal(h)
	}
}

func TestUserStylesheets(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/search?q=walks", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<style>#story { display:block }</style>
<a id="global" href="/global">Global</a>
<a id="host" href="/host">Host</a>
<a id="tads" style="display:block!important" href="/paid">Paid</a>
<a id="story" href="/story">Story</a>`)
	}))
	defer srv.Close()
	tab := newTab(t)
	r := request{Type: "layout", RequestID: 1, Native: true, Width: 480, Scale: 1, Initial: true, DisableDomainBlocking: true,
		WebStyles: map[string]string{
			"":                 "#global {display:none!important} #story {display:none}",
			"127.0.0.1":        "#host, #story {display:none!important}",
			"127.0.0.1/search": "#tads {display:none!important} #story {display:block!important}",
			"other.test":       "a {display:none!important}",
		}}
	check := func(path string, want ...string) {
		t.Helper()
		r.URL = srv.URL + path
		if r.Initial {
			r.Generation++
		}
		h := tab.exchange(r).header
		var got []string
		for _, link := range h.Links {
			got = append(got, strings.TrimPrefix(link.Text, srv.URL))
		}
		if h.Type != "layout" || !slices.Equal(got, want) {
			t.Fatalf("%s: %s %s links %v, want %v", path, h.Type, h.Text, got, want)
		}
	}
	check("/start", "/story")
	before := requests.Load()
	r.Initial, r.UpdateStyles = false, true
	saved := r.WebStyles["127.0.0.1"]
	delete(r.WebStyles, "127.0.0.1")
	check("/start", "/host", "/story")
	r.UpdateStyles = false
	check("/start", "/host", "/story")
	r.UpdateStyles = true
	all := r.WebStyles
	r.WebStyles = nil
	check("/start", "/global", "/host", "/paid", "/story")
	r.WebStyles = all
	r.WebStyles["127.0.0.1"] = saved
	check("/start", "/story")
	if requests.Load() != before {
		t.Fatal("editing CSS reloaded the page")
	}
	r.Initial, r.UpdateStyles = true, false
	check("/search/other", "/paid")
	delete(r.WebStyles, "127.0.0.1")
	check("/search?q=walks", "/host", "/story")
	check("/other", "/host", "/paid", "/story")
	r.WebStyles = nil
	check("/search?q=walks", "/global", "/host", "/paid", "/story")
}

func TestPreferredFormatNavigation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reader" {
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprint(w, "# Advertised")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/first" {
			w.Header().Set("Link", `</reader>; rel="alternate"; type="text/markdown"`)
		}
		fmt.Fprintf(w, "<main><h1>Article %s</h1><p>Body</p></main>", r.URL.Path)
	}))
	defer srv.Close()
	tab := newTab(t)
	r := request{Type: "layout", RequestID: 1, Native: true, Width: 800, Scale: 1, Initial: true}
	for _, step := range []struct{ action, path, preferred, want string }{
		{"load", "/first", "MD", "# Advertised"},
		{"follow", "/second", "MD", "# Article /second"},
		{"reload", "/second", "MD", "# Article /second"},
		{"back", "/first", "TXT", "Article /first"},
		{"forward", "/second", "TXT", "Article /second"},
		{"reload", "/second", "", "<h1>Article /second</h1>"},
	} {
		r.Generation++
		r.Action, r.PreferredFormat = step.action, step.preferred
		if r.Action == "load" || r.Action == "follow" {
			r.URL = srv.URL + step.path
		}
		h := tab.exchange(r).header
		if h.Type != "layout" || h.URL != srv.URL+step.path || h.SelectedFormat != step.preferred || h.PreferredFormat != step.preferred {
			t.Fatalf("%+v: %s %s %s", step, h.Type, h.URL, h.Text)
		}
		var source struct{ Text string }
		if err := json.Unmarshal(tab.exchange(request{Type: "source", Generation: r.Generation}).data, &source); err != nil {
			t.Fatal(err)
		}
		src := source.Text
		if !strings.Contains(src, step.want) || step.preferred == "TXT" && strings.Contains(src, "<h1>") {
			t.Fatalf("%+v: %q", step, src)
		}
	}
}

// Bundled pages keep the reader preference for the next site. A second
// initial layout of the same generation must report the same decision.
func TestBundledFormatPreference(t *testing.T) {
	tab := newTab(t)
	r := request{Type: "layout", RequestID: 1, Generation: 1, Native: true, Initial: true, URL: "else:welcome", Width: 800, Scale: 1, PreferredFormat: "TXT"}
	for range 2 {
		h := tab.exchange(r).header
		if h.Type != "layout" || h.SelectedFormat != "" || h.PreferredFormat != "TXT" {
			t.Fatalf("type %s displayed %q preferred %q", h.Type, h.SelectedFormat, h.PreferredFormat)
		}
		r.RequestID++
		r.Width++
	}
}
