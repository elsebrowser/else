package client

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/elsebrowser/else/internal/network/cache"
)

// The response headers and encoded body are immutable after publication.
type cacheKey struct {
	partition, kind, address, accept, variant, agent string
	// Zero denotes an explicitly public response. Even an empty Cookie
	// header has a nonzero digest, keeping anonymous variants separate.
	cookies [sha256.Size]byte
}

func (k cacheKey) public() cacheKey {
	k.cookies = [sha256.Size]byte{}
	return k
}

type cacheEntry struct {
	documentTLS *tls.ConnectionState
	ref         *cacheRef
	decoded     decodedImage
	header      http.Header
	body        []byte
	until       time.Time
	used        uint64
	size        int
	encoded     int64 // original transfer body size for scripts
}

type httpCache struct {
	mu           sync.Mutex
	entries      map[cacheKey]*cacheEntry
	budget, used int
	decodedBytes int
	tick         uint64
}

// AssetCache belongs to one supervisor. Only explicitly public assets
// enter it. Swapping on clear also detaches outstanding response bodies.
type AssetCache struct {
	mu      sync.Mutex
	current *httpCache
}

func (p *AssetCache) Clear() {
	p.mu.Lock()
	if p.current != nil {
		p.current.clear()
	}
	p.current = nil
	p.mu.Unlock()
}

func (p *AssetCache) cache() *httpCache {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil {
		p.current = newHTTPCache()
	}
	return p.current
}

func newHTTPCache() *httpCache {
	return &httpCache{entries: make(map[cacheKey]*cacheEntry), budget: 16 << 20}
}

func (c *Client) SetCache(enabled, reload bool) {
	c.reload = reload
	if !enabled {
		if c.cache != nil {
			c.cache.clear()
		}
		c.cache = nil
	} else if c.cache == nil {
		c.cache = newHTTPCache()
	}
}

func (c *httpCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	c.used, c.decodedBytes = 0, 0
}

func (c *httpCache) drop(k cacheKey) {
	if e := c.entries[k]; e != nil {
		c.used -= e.size
		c.decodedBytes -= e.decoded.bytes
		delete(c.entries, k)
	}
}

func (c *httpCache) put(k cacheKey, h http.Header, data []byte, until time.Time, encoded int64, documentTLS *tls.ConnectionState) *cacheRef {
	// Only the live response (including a 304) can update the cookie jar.
	// Header.Clone shares one backing array, so clear the values as well.
	h = h.Clone()
	for _, name := range []string{"Set-Cookie", "Set-Cookie2"} {
		clear(h.Values(name))
		h.Del(name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Never leave overlapping public and cookie-specific versions.
	if k == k.public() {
		for other := range c.entries {
			if other.public() == k {
				c.drop(other)
			}
		}
	} else {
		c.drop(k.public())
		c.drop(k)
	}
	size := len(k.cookies) + len(data) + len(k.address) + len(k.partition) + len(k.kind) + len(k.accept) + len(k.variant) + len(k.agent)
	for name, values := range h {
		size += len(name)
		for _, v := range values {
			size += len(v)
		}
	}
	if size > c.budget {
		return nil
	}
	for c.used+size > c.budget || len(c.entries) >= 256 {
		var oldest cacheKey
		var min uint64
		for key, e := range c.entries {
			if min == 0 || e.used < min {
				min, oldest = e.used, key
			}
		}
		c.drop(oldest)
	}
	c.tick++
	ref := &cacheRef{cache: weak.Make(c), key: k}
	c.entries[k] = &cacheEntry{documentTLS: documentTLS, ref: ref, header: h, body: data, until: until, encoded: encoded, used: c.tick, size: size}
	c.used += size
	return ref
}

func (k *cacheKey) cachePolicy(h http.Header, now time.Time) (time.Time, bool) {
	until, shared, ok := cache.Policy(h, now)
	if shared {
		*k = k.public()
	}
	return until, ok
}

// A history entry retains the rendered page even when HTTP freshness
// expires. Never retain a no-store document or cross a cookie change.
func historyCookies(resp *http.Response) [sha256.Size]byte {
	if resp.Request == nil || strings.Contains(strings.ToLower(strings.Join(resp.Header.Values("Cache-Control"), ",")), "no-store") {
		return [sha256.Size]byte{}
	}
	return sha256.Sum256([]byte(resp.Request.Header.Get("Cookie")))
}

func (c *Client) HistoryCookiesMatch(u *url.URL, saved [sha256.Size]byte) bool {
	return c.cookiesMatch(u, saved, c.previous != nil && originKey(c.previous) != originKey(u))
}

func (c *Client) cookiesMatch(u *url.URL, saved [sha256.Size]byte, crossed bool) bool {
	req := &http.Request{URL: u, Method: http.MethodGet, Header: make(http.Header)}
	if c.cookies != nil {
		c.cookieMu.Lock()
		if c.loadCookies != nil && c.loadCookies(u) != nil {
			c.cookieMu.Unlock()
			return false
		}
		req, _ = c.cookies.withCookies(req, crossed)
		c.cookieMu.Unlock()
	}
	return sha256.Sum256([]byte(req.Header.Get("Cookie"))) == saved
}

type cacheTransport struct {
	http.RoundTripper
	cache, shared *httpCache
	top, kind     string
	record        func(*cacheRef)
	reload        bool
	diskDir       string
	script        *scriptTransfer
}

type cachedBody struct {
	io.ReadCloser
	revalidated bool
}

func (e *cacheEntry) response(req *http.Request, h http.Header, checked bool) *http.Response {
	return &http.Response{TLS: e.documentTLS, StatusCode: 200, Status: "200 OK", Request: req, Header: h.Clone(),
		ContentLength: int64(len(e.body)), Body: &cachedBody{io.NopCloser(bytes.NewReader(e.body)), checked}}
}

// Key the small supported set even before Vary is known. Keep absence,
// empty values and repeated fields distinct. Other Vary fields bypass storage.
func requestVariant(h http.Header) string {
	var b strings.Builder
	for _, name := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers", "Accept-Encoding"} {
		for _, value := range h.Values(name) {
			b.WriteString(name)
			b.WriteByte(0)
			b.WriteString(value)
			b.WriteByte(0)
		}
	}
	return b.String()
}

func (t cacheTransport) reuse(e *cacheEntry, req *http.Request, h http.Header, validated bool) *http.Response {
	if t.script != nil {
		t.script.cached = true
		t.script.revalidated = validated
		t.script.encoded = e.encoded
	}
	return e.response(req, h, validated)
}

func (c *httpCache) lookup(key cacheKey) *cacheEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	if e == nil {
		e = c.entries[key.public()]
	}
	if e != nil {
		c.tick++
		e.used = c.tick
	}
	return e
}

// A response that sets cookies stays with the requesting tab, even when
// explicitly public. No other tab may skip that first exchange.
func (t cacheTransport) destination(key cacheKey, h http.Header) *httpCache {
	if t.shared != nil && key == key.public() && len(h.Values("Set-Cookie")) == 0 && len(h.Values("Set-Cookie2")) == 0 {
		return t.shared
	}
	return t.cache
}

func (t cacheTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c := t.cache
	if req.Method != http.MethodGet {
		// A submission may change related URLs.
		c.clear()
		return t.RoundTripper.RoundTrip(req)
	}
	if req.URL.User != nil || req.Header.Get("Authorization") != "" ||
		req.Header.Get("Range") != "" || req.Header.Get("Cache-Control") != "" {
		return t.RoundTripper.RoundTrip(req)
	}
	address := *req.URL
	address.Fragment, address.RawFragment = "", ""
	partition := t.top
	if t.kind == "Document" {
		partition = originKey(req.URL)
	}
	key := cacheKey{
		partition: partition, kind: t.kind, address: address.String(), accept: req.Header.Get("Accept"),
		variant: requestVariant(req.Header),
		cookies: sha256.Sum256([]byte(strings.Join(req.Header.Values("Cookie"), "\n"))),
	}
	if t.shared != nil {
		if req.URL.Scheme != "https" || LocalDestination(req.URL) {
			t.shared = nil
		} else {
			key.agent = req.UserAgent()
		}
	}
	file := t.file(req, key)
	old := c.lookup(key)
	if old == nil && t.shared != nil {
		old = t.shared.lookup(key.public())
	}
	if old == nil && file != "" {
		old = file.read()
	}
	outbound := req
	if old != nil {
		if !t.reload && time.Now().Before(old.until) {
			if t.record != nil {
				t.record(old.ref)
			}
			return t.reuse(old, req, old.header, false), nil
		}
		outbound = req.Clone(req.Context())
		tag, modified := old.header.Get("ETag"), old.header.Get("Last-Modified")
		if tag != "" {
			outbound.Header.Set("If-None-Match", tag)
		}
		if modified != "" {
			outbound.Header.Set("If-Modified-Since", modified)
		}
		if tag == "" && modified == "" {
			old = nil
		}
	}
	if t.reload {
		if outbound == req {
			outbound = req.Clone(req.Context())
		}
		outbound.Header.Set("Cache-Control", "no-cache")
	}
	start := time.Now()
	var resp *http.Response
	var err error
	if t.script != nil {
		resp, err = countTransfer(t.RoundTripper, outbound, &t.script.encoded, MaxResourceBytes)
	} else {
		resp, err = t.RoundTripper.RoundTrip(outbound)
	}
	if err != nil {
		return nil, err
	}
	// Snapshot decoded pixels under the owning cache's lock. A second
	// tab can finish decoding while this one waits for a validator.
	var decoded decodedImage
	for _, store := range []*httpCache{c, t.shared} {
		if store == nil {
			continue
		}
		store.mu.Lock()
		if old != nil && old.ref != nil && old.ref.cache.Value() == store {
			decoded = old.decoded
		}
		store.drop(key)
		store.drop(key.public())
		store.mu.Unlock()
	}
	if file != "" {
		os.Remove(string(file))
	}
	var documentTLS *tls.ConnectionState
	if t.kind == "Document" {
		documentTLS = resp.TLS
	}
	if resp.StatusCode == http.StatusNotModified && old != nil {
		resp.Body.Close()
		h := old.header.Clone()
		h.Del("Age")
		h.Del("Date")
		for _, name := range []string{"Cache-Control", "Expires", "Last-Modified", "Date", "Age", "ETag", "Vary", "Set-Cookie", "Set-Cookie2", "Content-Type", "X-Content-Type-Options", "Content-Security-Policy", "Access-Control-Allow-Origin", "Cross-Origin-Resource-Policy"} {
			if vs := resp.Header.Values(name); len(vs) > 0 {
				h[http.CanonicalHeaderKey(name)] = vs
			}
		}
		if err := checkFields(h); err != nil {
			return nil, err
		}
		if until, ok := key.cachePolicy(h, start); ok && t.script.check(old.body) {
			file.write(h, old.body, until, old.encoded)
			ref := t.destination(key, h).put(key, h, old.body, until, old.encoded, documentTLS)
			// The validator confirmed the same bytes. Only carry pixels
			// forward within the same public or cookie-specific variant.
			if ref != nil && old.ref != nil && old.ref.key == key && decoded.img != nil {
				ref.Store(decoded.width, decoded.img)
			}
			if t.record != nil {
				t.record(ref)
			}
		}
		validated := t.reuse(old, req, h, true)
		validated.TLS = documentTLS
		return validated, nil
	}
	if resp.StatusCode == http.StatusOK && !isChallenge(resp) && resp.ContentLength <= int64(c.budget) {
		if until, ok := key.cachePolicy(resp.Header, start); ok {
			resp.Body = &captureBody{documentTLS: documentTLS, file: file, script: t.script, ReadCloser: resp.Body, cache: t.destination(key, resp.Header), key: key, record: t.record, header: resp.Header.Clone(), until: until}
		}
	}
	return resp, nil
}

// Capture only what the caller actually reads. Truncated responses
// and downloads closed before EOF never enter the cache.
type captureBody struct {
	documentTLS *tls.ConnectionState
	file        diskFile
	script      *scriptTransfer
	io.ReadCloser
	cache  *httpCache
	record func(*cacheRef)
	key    cacheKey
	header http.Header
	until  time.Time
	data   []byte
}

func (b *captureBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.cache != nil {
		if len(b.data)+n > b.cache.budget {
			b.cache = nil
			b.data = nil
			return n, err
		}
		b.data = append(b.data, p[:n]...)
		if err == io.EOF && b.script.check(b.data) {
			var encoded int64
			if b.script != nil {
				encoded = b.script.encoded
			}
			b.file.write(b.header, b.data, b.until, encoded)
			ref := b.cache.put(b.key, b.header, bytes.Clone(b.data), b.until, encoded, b.documentTLS)
			if b.record != nil {
				b.record(ref)
			}
		}
		if err != nil {
			b.cache = nil
		}
	}
	return n, err
}
