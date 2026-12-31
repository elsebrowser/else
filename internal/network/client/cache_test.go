package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPRevalidation(t *testing.T) {
	for _, validator := range []string{"ETag", "Last-Modified"} {
		t.Run(validator, func(t *testing.T) {
			value, conditional := `"v1"`, "If-None-Match"
			if validator == "Last-Modified" {
				value, conditional = "Sun, 20 Dec 2026 20:30:00 GMT", "If-Modified-Since"
			}
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				num := hits.Add(1)
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Cache-Control", "max-age=60")
				w.Header().Set(validator, value)
				if num == 2 {
					if r.Header.Get(conditional) != value || r.Header.Get("Cache-Control") != "no-cache" {
						t.Errorf("missing validator: %v", r.Header)
					}
					w.WriteHeader(304)
					return
				}
				fmt.Fprint(w, num)
			}))
			defer srv.Close()
			c := New()
			c.SetCache(true, false)
			read := func(want string) {
				t.Helper()
				doc, err := c.Fetch(srv.URL)
				if err != nil || string(doc.Body) != want {
					t.Fatalf("got %q want %q: %v", doc.Body, want, err)
				}
			}
			read("1")
			read("1")
			c.SetCache(true, true)
			read("1")
			c.SetCache(true, false)
			read("1")
			if hits.Load() != 2 {
				t.Fatal(hits.Load())
			}
			c.SetCache(false, false)
			c.SetCache(true, false)
			read("3")
			body := "a=1"
			origin, _ := url.Parse(srv.URL)
			if _, err := c.FetchForm(context.Background(), origin, srv.URL, &FormBody{Data: strings.NewReader(body), ContentType: "application/x-www-form-urlencoded", Length: int64(len(body))}, nil); err != nil {
				t.Fatal(err)
			}
			read("5")
		})
	}
}

func TestCachePrivacy(t *testing.T) {
	for _, key := range []string{"no-store", "private", "no-cache", "max-age=0", "Vary", "expired", "challenge", "truncated"} {
		t.Run(key, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Cache-Control", "max-age=3600")
				switch key {
				case "challenge":
					w.Header().Set("Cf-Mitigated", "challenge")
				case "Vary":
					w.Header().Set(key, "User-Agent")
				case "expired":
					w.Header().Set("Age", "3601")

				case "truncated":
					w.Header().Set("Content-Length", "100")
				default:
					w.Header().Set("Cache-Control", key)
				}
				io.WriteString(w, "unchanged")
			}))
			defer srv.Close()
			c := testClient(srv)
			c.SetCache(true, false)
			address := srv.URL
			for range 2 {
				_, err := c.Fetch(address)
				if err != nil && key != "truncated" {
					t.Fatal(err)
				}
			}
			if hits.Load() != 2 || len(c.cache.entries) != 0 {
				t.Fatalf("stored %s", key)
			}
		})
	}
}

func TestCacheSetCookieOnce(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("ETag", `"v1"`)
		w.Header().Add("Set-Cookie", fmt.Sprintf("session=%d; Secure; Path=/", n))
		if n == 2 {
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("missing validator")
			}
			w.WriteHeader(http.StatusNotModified)
			return
		}
		io.WriteString(w, "original")
	}))
	defer srv.Close()
	c := testClient(srv)
	u, _ := url.Parse(srv.URL)
	c.SetCookies(true, u)
	var info RequestInfo
	c.OnRequest = func(i RequestInfo) { info = i }
	read := func(reload bool, wantCookie string, sent, received int, cached bool) {
		t.Helper()
		c.SetCache(true, reload)
		doc, err := c.Fetch(srv.URL)
		if err != nil || string(doc.Body) != "original" {
			t.Fatalf("got %q, %v", doc.Body, err)
		}
		req, _ := http.NewRequest("GET", srv.URL, nil)
		if info.FromCache != cached {
			t.Fatalf("fromCache = %v, want %v for %s", info.FromCache, cached, info.Kind)
		}
		if info.CookiesSent != sent || info.CookiesReceived != received || info.CookiesAccepted != received {
			t.Fatalf("cache cookie counts: %+v", info)
		}
		withCookies, _ := c.cookies.withCookies(req, false)
		if got := withCookies.Header.Get("Cookie"); got != wantCookie {
			t.Fatalf("got cookie %q, want %q", got, wantCookie)
		}
	}
	read(false, "session=1", 0, 1, false)
	c.cookies.store(u, []*http.Cookie{{Name: "session", Value: "newer", Secure: true, Path: "/"}})
	read(false, "session=newer", 0, 0, true)
	read(true, "session=2", 1, 1, false)
	c.cookies.store(u, []*http.Cookie{{Name: "session", MaxAge: -1, Secure: true, Path: "/"}})
	read(false, "", 0, 0, true)
	if hits.Load() != 2 {
		t.Fatalf("got %d requests, want one fetch and one revalidation", hits.Load())
	}
}

func TestCachePartitionAndBudget(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/css")
		w.Header().Set("Cache-Control", "max-age=60")
		io.WriteString(w, "body{}")
	}))
	defer srv.Close()
	c := New()
	c.SetCache(true, false)
	for _, origin := range []string{"https://one.invalid", "https://one.invalid", "https://two.invalid"} {
		top, _ := url.Parse(origin)
		req, _ := http.NewRequest("GET", srv.URL, nil)
		resp, err := c.do(c.http, req, "Stylesheet", top)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if hits.Load() != 2 {
		t.Fatal("wrong partition", hits.Load())
	}
	cache := &httpCache{budget: 76, entries: map[cacheKey]*cacheEntry{}}
	for _, s := range []string{"a", "b", "c"} {
		cache.put(cacheKey{address: s}, nil, []byte("12345"), time.Now(), 0, nil)
	}
	if cache.used != 76 || len(cache.entries) != 2 || cache.entries[cacheKey{address: "a"}] != nil {
		t.Fatal(cache)
	}
}

func TestCacheCookieVariants(t *testing.T) {
	for _, tc := range []struct {
		name, control, vary string
		shared              bool
	}{
		{"private", "private, max-age=3600", "", false},
		{"default", "max-age=3600", "", false},
		{"public", "public, max-age=3600", "Accept-Encoding", true},
		{"vary", "public, max-age=3600", "Accept, cOoKiE", false},
		{"conflict", "public, private, max-age=3600", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Cache-Control", tc.control)
				w.Header().Set("Vary", tc.vary)
				w.Header().Set("Set-Cookie", "other=1; Secure; Path=/other")
				w.Header().Set("Content-Type", "text/plain")
				fmt.Fprintf(w, "%s/%s", r.URL.RawQuery, r.Header.Get("Cookie"))
			}))
			defer srv.Close()
			c := testClient(srv)
			c.SetCache(true, false)
			u, _ := url.Parse(srv.URL)
			c.SetCookies(true, u)
			read := func(query, want string) {
				t.Helper()
				doc, err := c.Fetch(srv.URL + "?" + query)
				if err != nil || string(doc.Body) != query+"/"+want {
					t.Fatalf("got %q, %v for %s, want cookie %q", doc.Body, err, query, want)
				}
			}
			read("v=1", "")
			for _, value := range []string{"one", "two", "one"} {
				c.cookies.store(u, []*http.Cookie{{Name: "session", Value: value, Secure: true, Path: "/"}})
				want := "session=" + value
				if tc.shared {
					want = ""
				}
				read("v=1", want)
				read("v=1", want)
			}
			read("v=2", "session=one")
			read("v=2", "session=one")
			c.SetCookies(false, nil)
			read("v=1", "")
			want := int32(4)
			if tc.shared {
				want = 2
			}
			if hits.Load() != want {
				t.Fatalf("requests %d, want %d", hits.Load(), want)
			}
		})
	}
}

func TestCachePublicRevalidatedAsPrivate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		switch hits.Add(1) {
		case 1:
			w.Header().Set("Cache-Control", "public, no-cache")
			w.Header().Set("ETag", `"v1"`)
		case 2:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("missing conditional request")
			}
			w.Header().Set("Vary", "Cookie")
			w.Header().Set("Cache-Control", "public, max-age=60")
			w.WriteHeader(304)
			return
		default:
			if r.Header.Get("If-None-Match") != "" {
				t.Error("validator crossed cookie boundary")
			}
			io.WriteString(w, "new")
			return
		}
		io.WriteString(w, "old")
	}))
	defer srv.Close()
	c := testClient(srv)
	c.SetCache(true, false)
	u, _ := url.Parse(srv.URL + "/news.css?version")
	c.SetCookies(true, u)
	for i, want := range []string{"old", "old", "old", "new"} {
		if i == 1 {
			c.cookies.store(u, []*http.Cookie{{Name: "session", Value: "one", Secure: true}})
		}
		if i == 3 {
			c.SetCookies(false, nil)
		}
		r := c.Resources(u)
		doc := r.Load(t.Context(), u, Sheet)
		r.Close()
		if doc == nil || string(doc.Body) != want {
			t.Fatalf("step %d: got %v, want %s", i, doc, want)
		}
	}
	if hits.Load() != 3 {
		t.Fatal(hits.Load())
	}
}

func TestStaleCookieResponseValidators(t *testing.T) {
	const modified = "Sun, 20 Dec 2026 20:30:00 GMT"
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Cache-Control", "private, max-age=0")
		if n == 1 {
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Last-Modified", modified)
			io.WriteString(w, "old")
			return
		}
		if r.Header.Get("If-Modified-Since") != modified || r.Header.Get("If-None-Match") != fmt.Sprintf(`"v%d"`, n-1) {
			t.Errorf("missing validators on request %d", n)
		}
		if n == 2 {
			w.Header().Set("ETag", `"v2"`)
			w.WriteHeader(304)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=60")
		io.WriteString(w, "new")
	}))
	defer srv.Close()
	c := testClient(srv)
	c.SetCache(true, false)
	u, _ := url.Parse(srv.URL)
	c.SetCookies(true, u)
	c.cookies.store(u, []*http.Cookie{{Name: "session", Value: "one", Secure: true}})
	for _, want := range []string{"old", "old", "new", "new"} {
		doc, err := c.Fetch(srv.URL + "?id=1")
		if err != nil || string(doc.Body) != want {
			t.Fatalf("got %q, %v, want %s", doc.Body, err, want)
		}
	}
	if hits.Load() != 3 {
		t.Fatal(hits.Load())
	}
}

func TestNavigationReload(t *testing.T) {
	const address = "https://example.org/"
	origin, _ := url.Parse(address)
	c := New()
	c.SetCache(true, false)
	var info RequestInfo
	c.OnRequest = func(i RequestInfo) { info = i }
	calls := map[string]int{}
	c.WrapTransport = func(kind string, _ http.RoundTripper) http.RoundTripper {
		return cannedTransport(func(req *http.Request) (*http.Response, error) {
			path := req.URL.Path
			calls[path]++
			h := http.Header{}
			h.Add("Cache-Control", "public")
			h.Add("Cache-Control", "max-age=31536000")
			h.Set("ETag", `"v1"`)
			h.Set("Content-Type", "text/css")
			if kind == "Document" {
				h.Set("Content-Type", "text/html")
			} else if path == "/stale" {
				h.Set("Cache-Control", "no-cache")
			}
			status, body := 200, "body{}"
			if calls[path] == 2 {
				if req.Header.Get("If-None-Match") != `"v1"` || (req.Header.Get("Cache-Control") == "no-cache") != (kind == "Document") {
					t.Errorf("unexpected validation for %s: %v", path, req.Header)
				}
				status, body = 304, ""
			}
			return &http.Response{Request: req, StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
		})
	}
	for _, reload := range []bool{false, true} {
		ctx := WithNavigation(t.Context(), Navigation{Reload: reload})
		if _, err := c.FetchContext(ctx, address); err != nil || info.FromCache || reload && info.Status != 304 {
			t.Fatalf("document: %v, %+v", err, info)
		}
		r := c.Resources(origin)
		for _, path := range []string{"/fresh", "/stale"} {
			doc := r.Load(ctx, origin.JoinPath(path), Sheet)
			if doc == nil || string(doc.Body) != "body{}" || info.FromCache != (reload && path == "/fresh") || (info.Status == 304) != (reload && path == "/stale") {
				t.Fatalf("%s reload=%v: %+v", path, reload, info)
			}
		}
		r.Close()
	}
	if calls["/"] != 2 || calls["/fresh"] != 1 || calls["/stale"] != 2 {
		t.Fatal(calls)
	}
}
