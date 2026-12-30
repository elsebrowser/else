package client

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestScriptRepeatVisits(t *testing.T) {
	const body = "export const answer=42"
	const size = int64(len(body))
	dir := t.TempDir()
	origin, _ := url.Parse("https://one.example.org/")
	other, _ := url.Parse("https://two.example.org/")
	asset, _ := url.Parse("https://static.example.org/v1.js")
	calls := 0
	var row RequestInfo
	denied := false
	server := cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := http.Header{}
		h.Set("Cache-Control", "max-age=864000")
		h.Set("Content-Type", "application/javascript")
		h.Set("Vary", "Origin, Access-Control-Request-Headers, Access-Control-Request-Method")
		h.Set("ETag", `"one"`)
		h.Set("Access-Control-Allow-Origin", req.Header.Get("Origin"))
		status, data := 200, body
		if denied {
			h.Set("Access-Control-Allow-Origin", "https://denied.example")
		}
		if req.Header.Get("If-None-Match") == `"one"` {
			status, data = 304, ""
		}
		return &http.Response{Request: req, StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(data)), ContentLength: int64(len(data))}, nil
	})
	tab := func(dir string) *Client {
		c := New()
		c.SetCache(true, false)
		c.SetScriptCache(dir)
		c.OnRequest = func(i RequestInfo) { row = i }
		return c
	}
	load := func(c *Client, top *url.URL, kind ResourceKind, ok bool, n int, want ipc.LibraryStats) {
		t.Helper()
		r := c.Resources(top)
		defer r.Close()
		r.http.Transport = server
		row = RequestInfo{}
		doc := r.Load(t.Context(), asset, kind)
		if calls != n || (doc != nil) != ok || doc != nil && string(doc.Body) != body {
			t.Fatalf("calls %d want %d, loaded=%v want %v", calls, n, doc != nil, ok)
		}
		var stats ipc.LibraryStats
		if delta := c.TakeLibraryStats(); delta != nil {
			stats = *delta
		}
		if stats != want || row.Library != "" || row.ScriptRevalidated != (want.Revalidated == 1) {
			t.Fatalf("stats %+v want %+v, row %+v", stats, want, row)
		}
	}
	miss := ipc.LibraryStats{Downloaded: 1}
	hit := ipc.LibraryStats{Reused: 1, SavedBytes: size}
	validated := ipc.LibraryStats{Revalidated: 1, SavedBytes: size}
	c := tab(dir)
	load(c, origin, Script, true, 1, miss)
	load(c, origin, Script, true, 1, hit)
	load(tab(dir), origin, Script, true, 1, hit)
	load(tab(dir), other, Script, true, 2, miss)
	load(tab(dir), origin, Module, true, 3, miss)
	load(tab(dir), origin, Module, true, 3, hit)
	c = tab(dir)
	c.SetCache(true, true)
	load(c, origin, Module, true, 4, validated)
	denied = true
	load(c, origin, Module, false, 5, ipc.LibraryStats{})
	load(tab(dir), origin, Module, false, 5, ipc.LibraryStats{})
	denied = false
	private := tab("")
	load(private, origin, Script, true, 6, ipc.LibraryStats{})
	load(private, origin, Script, true, 6, ipc.LibraryStats{})
	load(tab(""), origin, Script, true, 7, ipc.LibraryStats{})
	ClearScriptCache(dir)
	load(tab(dir), origin, Script, true, 8, miss)
}

func TestScriptDiskVariants(t *testing.T) {
	dir := t.TempDir()
	top, _ := url.Parse("https://example.com")
	calls := 0
	server := cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := make(http.Header)
		h.Set("Cache-Control", "max-age=3600")
		h.Set("Vary", "Origin, Access-Control-Request-Headers, Access-Control-Request-Method")
		switch req.URL.Path {
		case "/private":
			h.Set("Cache-Control", "private,max-age=3600")
		case "/no-store":
			h.Set("Cache-Control", "no-store")
		case "/set":
			h.Set("Set-Cookie", "test=1")
		case "/cookie":
			h.Add("Vary", "Cookie")
		case "/unknown":
			h.Add("Vary", "X-Unknown")
		case "/star":
			h.Add("Vary", "*")
		}
		return &http.Response{StatusCode: 200, Header: h, Request: req, ContentLength: 1, Body: io.NopCloser(strings.NewReader("x"))}, nil
	})
	get := func(c *Client, path, name, value string) {
		t.Helper()
		c.SetCache(true, false)
		c.SetScriptCache(dir)
		req, _ := http.NewRequest("GET", "https://example.com/"+path, nil)
		if name != "" {
			req.Header.Set(name, value)
		}
		resp, err := c.do(&http.Client{Transport: server}, req, "Script", top)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if data, err := io.ReadAll(resp.Body); err != nil || string(data) != "x" {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"private", "no-store", "set", "cookie", "unknown", "star"} {
		before := calls
		get(New(), path, "", "")
		get(New(), path, "", "")
		if calls != before+2 {
			t.Fatal("unexpected disk hit", path)
		}
	}
	for _, name := range []string{"Cookie", "Authorization"} {
		get(New(), "auth", name, "sensitive")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal(files)
	}
	c := New()
	for i, name := range []string{"Origin", "Access-Control-Request-Headers", "Access-Control-Request-Method", "Accept-Encoding"} {
		path := "variant-" + name
		before := calls
		get(c, path, name, "first")
		get(c, path, name, "second")
		get(c, path, name, "first")
		get(New(), path, name, "first")
		get(New(), path, name, "third")
		if calls != before+3 {
			t.Fatalf("variant %d %s: %d requests", i, name, calls-before)
		}
	}
	trimDisk(dir, ".js-cache", 1)
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal(files)
	}
}
