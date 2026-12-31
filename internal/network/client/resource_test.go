package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestResourcePolicy(t *testing.T) {
	origin, _ := url.Parse("https://example.invalid")
	r := New().Resources(origin)
	defer r.Close()
	for _, target := range []string{"http://example.invalid", "https://localhost", "https://127.0.0.1", "https://[::ffff:10.0.0.1]", "https://[fe80::1]", "https://user@example.invalid", "https://169.254.169.254", "https://100.64.0.1"} {
		u, _ := url.Parse(target)
		if r.allowed(u, Sheet) {
			t.Error(target)
		}
	}
}

func TestPageRequestBudget(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Write([]byte("body{}"))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	c := New()
	r := c.Resources(u)
	defer r.Close()
	for i := 1; i <= 200; i++ {
		if r.Load(t.Context(), u.JoinPath(strconv.Itoa(i)), Sheet) == nil {
			t.Fatalf("request %d failed", i)
		}
	}
	next := u.JoinPath("201")
	if r.Load(t.Context(), next, Sheet) != nil {
		t.Fatal("allowed a 201st request")
	}
	if r.Load(t.Context(), u.JoinPath("1"), Sheet) == nil {
		t.Fatal("cached stylesheet unavailable after exhausting budget")
	}
	page := c.Resources(u)
	defer page.Close()
	if page.Load(t.Context(), next, Sheet) == nil {
		t.Fatal("new page did not get a fresh budget")
	}
}

func TestResourceLimits(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/next", 302)
			return
		}
		w.Header().Set("Content-Type", "text/css")
		w.Write([]byte("body{}"))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	r := New().Resources(u)
	defer r.Close()
	r.remaining = 1
	if r.Load(context.Background(), u, Sheet) != nil || r.remaining != 0 {
		t.Fatal("redirect exceeded budget")
	}
	r.remaining = 3
	r.bytes = 5
	u2, _ := u.Parse("/next")
	if r.Load(context.Background(), u2, Sheet) != nil || r.bytes != 5 {
		t.Fatal("oversized declared body was read")
	}
	other, _ := url.Parse("http://localhost:9090/")
	if r.allowed(other, Sheet) {
		t.Fatal("cross-origin loopback")
	}
}

func TestFrameResources(t *testing.T) {
	foreign := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("foreign frame requested") }))
	defer foreign.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/html" {
			t.Error("wrong accept")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, foreign.URL, 302)
			return
		case "/deny":
			w.Header().Set("X-Frame-Options", "DENY")
		case "/none":
			w.Header().Set("Content-Security-Policy", "default-src *; frame-ancestors 'none'")
		case "/ok":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		case "/css":
			w.Header().Set("Content-Type", "text/css")
		case "/large":
			w.Header().Set("Content-Length", strconv.FormatInt(MaxFrameBytes+1, 10))
		}
		w.Write([]byte("<p>embedded"))
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	resources := New().Resources(u)
	defer resources.Close()
	for _, path := range []string{"/deny", "/none", "/redirect", "/css", "/large", "/ok"} {
		if doc := resources.Load(t.Context(), u.JoinPath(path), Frame); (doc != nil) != (path == "/ok") {
			t.Errorf("frame %s: %v", path, doc)
		}
	}
	public, _ := url.Parse("https://example.invalid/")
	other, _ := url.Parse("https://other.invalid/")
	c := New()
	page := c.Resources(public)
	defer page.Close()
	var blocked RequestInfo
	c.OnRequest = func(info RequestInfo) { blocked = info }
	ad, _ := url.Parse("https://ads.doubleclick.net/")
	if page.Load(t.Context(), ad, Frame) != nil || blocked.Kind != "Frame" || blocked.BlockedBy != "doubleclick.net" {
		t.Errorf("missing blocked frame: %+v", blocked)
	}
	if page.allowed(other, Frame) {
		t.Error("allowed cross-origin frame")
	}
}

func TestScriptResourceBudget(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	other, _ := url.Parse("https://cdn.invalid/script.js")
	if (&Resources{origin: u, client: New()}).allowed(other, Script) {
		t.Error("public cross-origin script allowed")
	}
	for host, want := range map[string]bool{"https://cdn.shop.example.com": true, "https://example.com": true, "http://cdn.example.com": false, "https://example.org": false, "https://localhost": false} {
		page, _ := url.Parse("https://www.example.com/")
		u, _ := url.Parse(host + "/script.js")
		if got := (&Resources{origin: page, client: New()}).allowed(u, Script); got != want {
			t.Errorf("script from %s: %v", host, got)
		}
	}
	shared, _ := url.Parse("https://one.github.io/")
	if u, _ := url.Parse("https://two.github.io/x.js"); (&Resources{origin: shared, client: New()}).allowed(u, Script) {
		t.Error("allowed another owner's script")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write([]byte("window.loaded=true"))
	}))
	defer server.Close()
	u, _ = url.Parse(server.URL)
	c := New()
	r := c.Resources(u)
	defer r.Close()
	if r.Load(t.Context(), u, Script) == nil {
		t.Fatal("missing script")
	}
	count, size := r.Usage()
	if count != 1 || size != 18 {
		t.Fatal(count, size)
	}
	visual := c.Resources(u)
	defer visual.Close()
	visual.remaining = 1
	visual.Charge(count, size)
	if visual.Load(t.Context(), u, Script) != nil {
		t.Error("reused script budget")
	}
}

// A font is known by its signature, whatever type the server gives.
func TestFontSignature(t *testing.T) {
	for _, media := range []string{"", "binary/octet-stream", "application/font-woff2", "font/woff2", "text/plain"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", media)
			w.Write([]byte(r.URL.Path[1:]))
		}))
		u, _ := url.Parse(s.URL)
		r := New().Resources(u)
		for sig, want := range map[string]string{"wOF2": "font/woff2", "wOFF": "font/woff", "OTTO": "font/otf", "true": "font/ttf", "\x00\x01\x00\x00": "font/ttf"} {
			d := r.Load(t.Context(), u.JoinPath(sig+"data"), Font)
			if d == nil || d.MediaType != want || string(d.Body) != sig+"data" {
				t.Errorf("%s %q: %v", media, sig, d)
			}
		}
		if r.Load(t.Context(), u.JoinPath("icon.woff2"), Script) != nil {
			t.Errorf("accepted %q as JavaScript", media)
		}
		if r.Load(t.Context(), u.JoinPath("junkdata"), Font) != nil || r.Load(t.Context(), u.JoinPath("wOF2data"), Sheet) != nil {
			t.Error(media)
		}
		r.Close()
		s.Close()
	}
}

func TestModuleCORS(t *testing.T) {
	origin, _ := url.Parse("https://example.invalid/")
	r := New().Resources(origin)
	defer r.Close()
	req, _ := http.NewRequest("GET", "https://cdn.invalid/lib.js", nil)
	if !r.allowed(req.URL, Module) || r.allowed(req.URL, Script) || r.accepts(req, nil, Module) {
		t.Fatal("unexpected module or classic script policy")
	}
	req.Header.Set("Origin", "https://example.invalid")
	for _, tc := range []struct {
		values []string
		ok     bool
	}{
		{nil, false}, {[]string{"*"}, true}, {[]string{"https://example.invalid"}, true}, {[]string{"https://other.invalid"}, false}, {[]string{"*", "*"}, false},
	} {
		if r.accepts(req, http.Header{"Access-Control-Allow-Origin": tc.values}, Module) != tc.ok {
			t.Error(tc.values)
		}
	}
}
