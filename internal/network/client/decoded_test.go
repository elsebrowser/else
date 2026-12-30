package client

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
)

func TestDecodedImageLifetime(t *testing.T) {
	c := New()
	c.SetCache(true, false)
	key := cacheKey{kind: "Image", address: "one"}
	add := func(k cacheKey) *cacheRef { return c.cache.put(k, nil, []byte{1}, time.Now().Add(time.Hour), 0, nil) }
	first := add(key)
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	first.Store(500, img)
	if first.Lookup(501) != nil || first.Lookup(500) != img {
		t.Fatal("wrong viewport")
	}
	first.Store(500, content.NewBlank(img.Rect.Size()))
	if first.Lookup(500) != img {
		t.Fatal("stored blank")
	}
	other := add(cacheKey{kind: "Image", address: "two"})
	// Supply dimensions without allocating a large backing store for this test.
	other.Store(500, &image.RGBA{Rect: image.Rect(0, 0, 4000, 2000)})
	third := add(cacheKey{kind: "Image", address: "three"})
	third.Store(500, &image.RGBA{Rect: image.Rect(0, 0, 1000, 1000)})
	if first.Lookup(500) != nil || other.Lookup(500) != nil || third.Lookup(500) == nil || c.cache.decodedBytes != 4000000 || len(c.cache.entries) != 3 {
		t.Fatal("decoded image eviction")
	}
	fresh := add(key)
	first.Store(500, img)
	if fresh.Lookup(500) != nil {
		t.Fatal("obsolete decoder wrote into new response")
	}
	fresh.Store(500, img)
	c.ClearDecodedImages()
	if fresh.Lookup(500) != nil || c.cache.decodedBytes != 0 || len(c.cache.entries) != 3 {
		t.Fatal("trim changed response cache")
	}
}

func TestDecodedResourceVariants(t *testing.T) {
	var hits atomic.Int32
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=120")
		switch r.URL.Path {
		case "/secret":
			w.Header().Set("Cache-Control", "no-store")
		case "/validate":
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Write(data.Bytes())
	}))
	defer srv.Close()
	c := testClient(srv)
	u, _ := url.Parse(srv.URL)
	c.SetCache(true, false)
	c.SetCookies(true, u)
	load := func(path string) (*Resources, *content.Document) {
		t.Helper()
		r := c.Resources(u)
		d := r.LoadImage(t.Context(), u.JoinPath(path), 100)
		r.Close()
		if d == nil {
			t.Fatal("image unavailable")
		}
		return r, d
	}
	reusable := func(r *Resources) bool {
		_, ok := r.Revalidate(t.Context())
		return ok
	}
	stored, d := load("/images/a")
	if !reusable(stored) || d.Decoded == nil {
		t.Fatal("not stored")
	}
	d.Decoded.Store(500, img)
	_, second := load("/images/a")
	if second.Decoded.Lookup(500) != img {
		t.Fatal("missed unchanged response")
	}
	c.cookies.store(u, []*http.Cookie{{Name: "sid", Value: "new", Secure: true, Path: "/images"}})
	if reusable(stored) {
		t.Fatal("ignored path cookie change")
	}
	_, changed := load("/images/a")
	if changed.Decoded.Lookup(500) != nil || hits.Load() != 2 {
		t.Fatal("reused a different cookie variant")
	}
	secret, d := load("/secret")
	if reusable(secret) || d.Decoded != nil {
		t.Fatal("stored no-store response")
	}
	stale, d := load("/validate")
	d.Decoded.Store(500, img)
	if reusable(stale) {
		t.Fatal("skipped validation")
	}
	validated, d := load("/validate")
	if !reusable(validated) || d.Decoded.Lookup(500) != img || hits.Load() != 5 {
		t.Fatal("lost pixels on revalidation")
	}
	c.SetCache(false, false)
	c.SetCache(true, false)
	if reusable(validated) || second.Decoded.Lookup(500) != nil || d.Decoded.Lookup(500) != nil {
		t.Fatal("cache clear left dependencies valid")
	}
}
