package client

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersistentFonts(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	server := cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := http.Header{}
		h.Set("Content-Type", "font/woff2")
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cache-Control", "max-age=3600")
		h.Set("ETag", "v1")
		status := 200
		if req.Header.Get("If-None-Match") == "v1" {
			status = 304
		}
		switch req.URL.Path {
		case "/private":
			h.Set("Cache-Control", "private, max-age=3600")
		case "/no-store":
			h.Set("Cache-Control", "no-store")
		case "/vary":
			h.Set("Vary", "Cookie")
		case "/set":
			h.Set("Set-Cookie", "id=secret")
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader("font")), ContentLength: 4, Request: req}, nil
	})
	get := func(path, top, store, cookie string, reload bool) {
		t.Helper()
		c := New()
		c.SetFontCache(store)
		c.SetCache(true, reload)
		req, _ := http.NewRequest("GET", "https://cdn.example"+path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		origin, _ := url.Parse(top)
		resp, err := c.do(&http.Client{Transport: server}, req, "Font", origin)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(data) != "font" || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatal(resp, err)
		}
		if reload && resp.Request.Header.Get("If-None-Match") != "" {
			t.Fatal("conditional request leaked")
		}
	}
	const a = "https://a.example"
	get("/face", a, dir, "", false)
	get("/face", a, dir, "", false)
	if calls != 1 {
		t.Fatal("not reused", calls)
	}
	get("/face", a, dir, "", true)
	get("/face", a, dir, "", false)
	if calls != 2 {
		t.Fatal("reload", calls)
	}
	get("/face", "https://b.example", dir, "", false)
	get("/face", a, "", "", false)
	get("/face", a, dir, "id=secret", false)
	if calls != 5 {
		t.Fatal("partition", calls)
	}
	for _, path := range []string{"/private", "/no-store", "/set", "/vary"} {
		before := calls
		get(path, a, dir, "", false)
		get(path, a, dir, "", false)
		if calls != before+2 {
			t.Fatal(path)
		}
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 2 {
		t.Fatal(files)
	}
	before := calls
	ClearFontCache(dir)
	get("/face", a, dir, "", false)
	if calls != before+1 {
		t.Fatal("clear", calls)
	}
}

func TestFontDiskRechecksPolicy(t *testing.T) {
	dir := t.TempDir()
	page, _ := url.Parse("https://example.org")
	asset, _ := url.Parse("https://cdn.invalid/face")
	calls := 0
	server := cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := http.Header{}
		h.Set("Content-Type", "font/woff2")
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", `"one"`)
		h.Set("Access-Control-Allow-Origin", "*")
		status := 200
		if calls == 2 {
			if req.Header.Get("If-None-Match") != `"one"` {
				t.Error("missing disk validator")
			}
			status = 304
			h.Set("Access-Control-Allow-Origin", "https://another.invalid")
			h.Set("Cache-Control", "max-age=60")
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader("wOF2")), ContentLength: 4, Request: req}, nil
	})
	load := func(want bool) {
		t.Helper()
		c := New()
		c.SetCache(true, false)
		c.SetFontCache(dir)
		r := c.Resources(page)
		defer r.Close()
		r.http.Transport = server
		if got := r.Load(t.Context(), asset, Font) != nil; got != want {
			t.Fatalf("font accepted = %v, want %v", got, want)
		}
	}
	load(true)
	load(false)
	load(false)
	if calls != 2 {
		t.Fatal(calls)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if err := os.WriteFile(filepath.Join(dir, entries[0].Name()), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	load(true)
	if calls != 3 {
		t.Fatal("damaged entry reused")
	}
	trimDisk(dir, ".font", 1)
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
