package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestResponseFieldBudget(t *testing.T) {
	for _, delta := range []int{-1, 0, 1} {
		h := http.Header{"X": {"", strings.Repeat("a", int(MaxResponseHeaderBytes)-10+delta)}}
		if (checkFields(h) != nil) != (delta > 0) {
			t.Errorf("field budget delta %d", delta)
		}
	}
}

func TestResponseHeadersByProtocol(t *testing.T) {
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(proto, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Proto != proto {
					t.Errorf("got %s", r.Proto)
				}
				if r.URL.Path == "/large" {
					w.Header().Set("X-Large", strings.Repeat("a", int(MaxResponseHeaderBytes)+1))
				}
				w.Header().Set("Content-Type", "text/plain")
				io.WriteString(w, "ok")
			}))
			srv.EnableHTTP2 = proto == "HTTP/2.0"
			srv.StartTLS()
			defer srv.Close()
			c := testClient(srv)
			if _, err := c.Fetch(srv.URL + "/large"); err == nil {
				t.Fatal("accepted oversized fields")
			}
			if doc, err := c.Fetch(srv.URL); err != nil || string(doc.Body) != "ok" {
				t.Fatalf("next request: %v", err)
			}
		})
	}
}

func TestFailedResponseNotCached(t *testing.T) {
	for _, failure := range []string{"trailer", "short", "long", "zero", "canceled", "checksum", "empty gzip", "revalidation"} {
		t.Run(failure, func(t *testing.T) {
			c := New()
			c.SetCache(true, false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			c.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				h := http.Header{"Content-Type": {"text/plain"}, "Cache-Control": {"max-age=60"}}
				resp := &http.Response{Request: req, StatusCode: 200, Header: h, ContentLength: -1, Body: io.NopCloser(strings.NewReader("data"))}
				large := strings.Repeat("a", int(MaxResponseHeaderBytes)/2)
				switch failure {
				case "trailer":
					resp.Trailer = http.Header{"X": {large, large}}
				case "zero":
					resp.ContentLength = 0
					h.Set("Content-Length", "0")
				case "short":
					resp.ContentLength = 5
				case "long":
					resp.ContentLength = 3
				case "canceled":
					cancel()
				case "checksum", "empty gzip":
					h.Set("Content-Encoding", "gzip")
					var b bytes.Buffer
					if failure == "checksum" {
						z := gzip.NewWriter(&b)
						z.Write([]byte("data"))
						z.Close()
						b.Bytes()[b.Len()-1] ^= 1
					}
					resp.Body = io.NopCloser(&b)
				case "revalidation":
					h.Set("ETag", `"tag"`)
					if calls == 1 {
						h.Set("X-Original", large)
					} else {
						resp.StatusCode = 304
						h.Set("Content-Security-Policy", large)
					}
				}
				return resp, nil
			})
			const address = "https://localhost/"
			if failure == "revalidation" {
				if _, err := c.Fetch(address); err != nil {
					t.Fatal(err)
				}
				c.SetCache(true, true)
			}
			_, err := c.FetchContext(ctx, address)
			if err == nil || len(c.cache.entries) != 0 {
				t.Fatalf("err=%v cache entries=%d", err, len(c.cache.entries))
			}
			if failure == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func TestRepeatedResponseEncoding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Content-Encoding", "identity")
		w.Header().Add("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "data")
	}))
	defer srv.Close()
	c := New()
	u, _ := url.Parse(srv.URL)
	r := c.Resources(u)
	defer r.Close()
	if _, err := c.Fetch(srv.URL); err == nil || r.Fetch(t.Context(), "GET", u) != nil {
		t.Fatal("ignored additional coding")
	}
}
