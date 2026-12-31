package client

import (
	"image"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSharedAssets(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		shared bool
	}{
		{"Image", true}, {"Stylesheet", true}, {"Script", true}, {"Font", true}, {"Module", true},
		{"Document", false}, {"Frame", false}, {"private", false}, {"vary", false}, {"cookie", false},
		{"private tab", false}, {"replay", false}, {"user agent", false}, {"origin", false}, {"no-store", false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			pool := new(AssetCache)
			hits := 0
			transport := cannedTransport(func(req *http.Request) (*http.Response, error) {
				hits++
				h := http.Header{"Cache-Control": {"public, max-age=600"}}
				switch tc.mode {
				case "private":
					h.Set("Cache-Control", "private, max-age=600")
				case "no-store":
					h.Set("Cache-Control", "no-store")
				case "vary":
					h.Set("Vary", "Cookie")
				case "cookie":
					h.Set("Set-Cookie", "id=abc")
				}
				return &http.Response{Request: req, Header: h, StatusCode: 200, Body: io.NopCloser(strings.NewReader("fixture"))}, nil
			})
			get := func(second bool) *cacheRef {
				t.Helper()
				c := New()
				top, _ := url.Parse("https://example.org/")
				c.SharedAssets = pool
				if second {
					switch tc.mode {
					case "private tab":
						c.SharedAssets = nil
					case "replay":
						c.WrapTransport = func(string, http.RoundTripper) http.RoundTripper { return transport }
					case "user agent":
						c.SetUserAgent("Another")
					case "origin":
						top, _ = url.Parse("https://other.example.org/")
					}
				}
				c.SetCache(true, false)
				kind := "Image"
				switch tc.mode {
				case "Document", "Frame", "Stylesheet", "Script", "Module", "Font":
					kind = tc.mode
				}
				req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://example.org/asset", nil)
				var ref *cacheRef
				resp, err := c.doTracked(&http.Client{Transport: transport}, req, kind, top, func(r *cacheRef) { ref = r })
				if err != nil {
					t.Fatal(err)
				}
				b, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || string(b) != "fixture" {
					t.Fatal(err, string(b))
				}
				return ref
			}
			first := get(false)
			img := image.NewRGBA(image.Rect(0, 0, 2, 2))
			if tc.mode == "Image" {
				first.Store(320, img)
			}
			next := get(true)
			if (hits == 1) != tc.shared || tc.shared && (first == nil || next != first) {
				t.Fatalf("hits=%d shared=%v", hits, tc.shared)
			}
			if tc.mode == "Image" && (next.Lookup(320) != img || next.Lookup(400) != nil) {
				t.Fatal("decoded image width mismatch")
			}
			if tc.shared {
				pool.Clear()
				if get(false) == first || hits != 2 {
					t.Fatal("cache survived clearing")
				}
			}
		})
	}
}

func TestSharedAssetRevalidation(t *testing.T) {
	pool := new(AssetCache)
	top, _ := url.Parse("https://example.org/")
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 2))
	hits := 0
	transport := cannedTransport(func(req *http.Request) (*http.Response, error) {
		hits++
		h := http.Header{"Cache-Control": {"public, no-cache"}}
		h.Set("ETag", `"v1"`)
		status, data := 200, "picture"
		if hits == 2 {
			if req.Header.Get("If-None-Match") != `"v1"` {
				t.Fatal("missing cross-tab validator")
			}
			status, data = 304, ""
			h.Set("Cache-Control", "private, max-age=60")
		}
		return &http.Response{Request: req, Header: h, StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	for i := 0; i < 3; i++ {
		c := New()
		c.SharedAssets = pool
		c.SetCache(true, false)
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://example.org/image", nil)
		var ref *cacheRef
		resp, err := c.doTracked(&http.Client{Transport: transport}, req, "Image", top, func(r *cacheRef) { ref = r })
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(data) != "picture" || ref == nil {
			t.Fatal(err, string(data))
		}
		if i == 0 {
			ref.Store(100, pixels)
		}
		if i == 1 && (ref.cache.Value() != c.cache || ref.Lookup(100) != nil) {
			t.Fatal("private variant inherited public pixels")
		}
	}
	if hits != 3 {
		t.Fatal("private revalidation exposed to third tab")
	}
}
