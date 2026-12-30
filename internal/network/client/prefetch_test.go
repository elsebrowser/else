package client

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
)

func testImages(urls ...*url.URL) []Transfer {
	var q []Transfer
	for _, u := range urls {
		q = append(q, Transfer{URL: u, Kind: Image, Pixels: 100})
	}
	return q
}

func TestPrefetchOverlapAndAliases(t *testing.T) {
	arrivals := make(chan string, 4)
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrivals <- r.URL.Path
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		if r.URL.Path == "/a" {
			http.Redirect(w, r, "/b", 302)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=90")
		w.Write([]byte("<svg/>"))
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	c := New()
	c.SetCookies(true, origin)
	c.SetCache(true, false)
	var events []RequestInfo
	c.OnRequest = func(info RequestInfo) { events = append(events, info) }
	r := c.Resources(origin)
	defer r.Close()
	a, b := origin.JoinPath("a"), origin.JoinPath("b")
	alias := *b
	alias.Fragment = "icon"
	external, _ := url.Parse("https://example.invalid/foreign")
	done := make(chan struct{})
	go func() { r.Prefetch(t.Context(), testImages(a, b, &alias, external)); close(done) }()
	for range 2 {
		select {
		case <-arrivals:
		case <-time.After(3 * time.Second):
			close(gate)
			<-done
			t.Fatal("requests did not overlap")
		}
	}
	close(gate)
	<-done
	doc := r.LoadImage(t.Context(), a, 100)
	if doc == nil || doc != r.LoadImage(t.Context(), b, 100) || len(events) != 2 {
		t.Fatalf("alias or duplicate: %+v", events)
	}
	if n, size := r.Usage(); n != 2 || size != 6 {
		t.Fatal(n, size)
	}
}

func TestPrefetchCancellationAndBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() }))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	r := New().Resources(origin)
	defer r.Close()
	r.remaining = 2
	urls := []*url.URL{origin.JoinPath("a"), origin.JoinPath("b"), origin.JoinPath("c")}
	r.bytes = sharedImageBytes
	r.Prefetch(ctx, testImages(urls...))
	if r.remaining != 2 {
		t.Fatal("insufficient budget should fall back to serial loads")
	}
	r.bytes = 2 * (sharedImageBytes + 1)
	r.Prefetch(ctx, testImages(urls...))
	if ctx.Err() == nil || r.remaining != 0 || r.bytes != 2*(sharedImageBytes+1) {
		t.Fatal("incorrect cancellation accounting")
	}
}

func TestPrefetchRefillsWithoutWaitingForSlowest(t *testing.T) {
	release := make(chan struct{})
	var active, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		switch r.URL.Path {
		case "/fast":
		case "/last":
			close(release)
		default:
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "text/css")
		w.Write([]byte("a{}"))
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	r := New().Resources(origin)
	defer r.Close()
	var q []Transfer
	for i := range MaxConcurrentResources - 1 {
		q = append(q, Transfer{URL: origin.JoinPath(strconv.Itoa(i)), Kind: Sheet})
	}
	for _, s := range []string{"fast", "last"} {
		q = append(q, Transfer{URL: origin.JoinPath(s), Kind: Sheet})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r.Prefetch(ctx, q)
	if ctx.Err() != nil || peak.Load() > MaxConcurrentResources {
		t.Fatal(ctx.Err(), peak.Load())
	}
	if n, size := r.Usage(); n != len(q) || size != int64(3*len(q)) {
		t.Fatal(n, size)
	}
}

func TestEarlyTransferCancellation(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-r.Context().Done() }))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	ctx, cancel := context.WithCancel(t.Context())
	r := New().Resources(origin)
	defer r.Close()
	defer cancel()
	r.Start(ctx, testImages(origin, origin))
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no early request")
	}
	cancel()
	r.Wait()
	if n, size := r.Usage(); n != 1 || size != 0 || r.pool != nil {
		t.Fatal(n, size)
	}
}

func TestImageHeadersOverlapWithinBodyBudget(t *testing.T) {
	var arrived atomic.Int32
	all := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if arrived.Add(1) == MaxConcurrentResources {
			close(all)
		}
		select {
		case <-all:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte("<svg/>"))
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	r := New().Resources(origin)
	defer r.Close()
	var urls []*url.URL
	for i := range MaxConcurrentResources {
		urls = append(urls, origin.JoinPath(strconv.Itoa(i)))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	r.Prefetch(ctx, testImages(urls...))
	if n, size := r.Usage(); ctx.Err() != nil || n != len(urls) || size != int64(6*n) {
		t.Fatal(ctx.Err(), n, size)
	}
}

func TestConcurrentBodyBudget(t *testing.T) {
	for _, streamed := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/css")
			if streamed {
				w.(http.Flusher).Flush()
			}
			w.Write(make([]byte, MaxSheetBytes))
		}))
		origin, _ := url.Parse(srv.URL)
		r := New().Resources(origin)
		r.bytes = 2*MaxSheetBytes + 1
		var q []Transfer
		for i := range MaxConcurrentResources {
			q = append(q, Transfer{URL: origin.JoinPath(strconv.Itoa(i)), Kind: Sheet})
		}
		r.Prefetch(t.Context(), q)
		r.Close()
		srv.Close()
		count := 0
		for _, v := range r.cache {
			if v.doc != nil {
				count++
			}
		}
		if count != 2 || r.bytes != 1 {
			t.Fatalf("streamed %v: %d sheets, remaining %d", streamed, count, r.bytes)
		}
	}
}

func TestStreamedBodiesShareLastReservation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.(http.Flusher).Flush()
		w.Write([]byte("p{}"))
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	r := New().Resources(origin)
	defer r.Close()
	r.bytes = MaxSheetBytes + 1
	a, b := origin.JoinPath("a"), origin.JoinPath("b")
	r.Prefetch(t.Context(), []Transfer{{URL: a, Kind: Sheet}, {URL: b, Kind: Sheet}})
	if r.Load(t.Context(), a, Sheet) == nil || r.Load(t.Context(), b, Sheet) == nil || r.bytes != MaxSheetBytes-5 {
		t.Fatal("short chunked response lost near the page limit", r.bytes)
	}
}

type pendingFormats struct {
	started chan struct{}
	ready   chan struct{}
}

func (p pendingFormats) Formats() []string {
	select {
	case p.started <- struct{}{}:
	default:
	}
	<-p.ready
	return []string{"image/gif"}
}
func (pendingFormats) Decode(context.Context, *content.Document, int, int) image.Image { return nil }

// Reserving transfer slots must not wait for the image worker. Only the
// outgoing request needs to know which image types can be advertised.
func TestStartWhileProbingFormats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "image/gif") {
			t.Error("missing negotiated format")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	resources := New().Resources(origin)
	probe := pendingFormats{make(chan struct{}, 1), make(chan struct{})}
	previous := content.NativeImages
	content.NativeImages = probe
	defer func() { content.NativeImages = previous }()
	queued := make(chan struct{})
	go func() {
		resources.Start(t.Context(), testImages(origin))
		close(queued)
	}()
	defer func() { close(probe.ready); <-queued; resources.Close() }()
	select {
	case <-probe.started:
	case <-time.After(2 * time.Second):
		t.Fatal("no format query")
	}
	select {
	case <-queued:
	case <-time.After(2 * time.Second):
		t.Fatal("Start blocked on image formats")
	}
}

func TestBatchServesReadySheetBeforeSlowTail(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/0" {
			select {
			case <-gate:
			case <-req.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "text/css")
		w.Write([]byte("a{}"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	r := New().Resources(u)
	defer r.Close()
	defer cancel()
	var q []Transfer
	for i := range MaxConcurrentResources + 3 {
		q = append(q, Transfer{URL: u.JoinPath(strconv.Itoa(i)), Kind: Sheet})
	}
	r.StartBatch(ctx, q)
	first := r.Load(ctx, q[0].URL, Sheet)
	close(gate)
	last := r.Load(ctx, q[len(q)-1].URL, Sheet)
	r.Wait()
	if n, size := r.Usage(); first == nil || last == nil || ctx.Err() != nil || n != len(q) || size != int64(3*len(q)) {
		t.Fatalf("first=%v requests=%d bytes=%d err=%v", first, n, size, ctx.Err())
	}
}

// Neither destination can finish until both have started. The two aliases
// must share a single transfer even when both first hops finish together.
func TestBatchImageRedirectsOverlap(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	ready := make(chan struct{})
	var started atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/a", "/alias":
			http.Redirect(w, req, "/first#fragment", 302)
		case "/b":
			http.Redirect(w, req, "/second", 302)
		default:
			if started.Add(1) == 2 {
				close(ready)
			}
			select {
			case <-ready:
			case <-req.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte("<svg/>"))
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	r := New().Resources(u)
	defer r.Close()
	defer cancel()
	a, b, alias := u.JoinPath("a"), u.JoinPath("b"), u.JoinPath("alias")
	r.StartBatch(ctx, testImages(a, b, alias))
	first := r.LoadImage(ctx, a, 100)
	second := r.LoadImage(ctx, b, 100)
	other := r.LoadImage(ctx, alias, 100)
	r.Wait()
	if first == nil || second == nil || other != first || first == second || ctx.Err() != nil {
		t.Fatalf("redirect targets failed to overlap or share results: %v", ctx.Err())
	}
	if n, size := r.Usage(); n != 5 || size != 12 {
		t.Fatalf("%d requests, %d bytes", n, size)
	}
}

func TestImageRedirectPrefetchLimits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/start":
			http.Redirect(w, req, "/next", 302)
		case "/next":
			http.Redirect(w, req, "/end", 302)
		case "/loop":
			http.Redirect(w, req, "/loop", 302)
		case "/blocked":
			http.Redirect(w, req, "https://example.invalid/private", 302)
		default:
			t.Errorf("unexpected request: %s", req.URL.Path)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	for _, tc := range []struct {
		path               string
		hops, budget, want int
	}{
		{"start", 1, 5, 2}, {"start", 3, 1, 1}, {"loop", 3, 5, 1}, {"blocked", 3, 5, 1},
	} {
		c := New()
		c.redirects = tc.hops
		r := c.Resources(u)
		r.remaining = tc.budget
		a := u.JoinPath(tc.path)
		r.StartBatch(t.Context(), testImages(a))
		r.Wait()
		if got := tc.budget - r.remaining; got != tc.want || r.LoadImage(t.Context(), a, 100) != nil || tc.budget-r.remaining != tc.want {
			t.Errorf("%+v: prefetched %d requests, finished with %d left", tc, got, r.remaining)
		}
		r.Close()
	}
}

func TestBatchImageRedirectBackToOrigin(t *testing.T) {
	origin, _ := url.Parse("https://docs.example.org")
	foreign, _ := url.Parse("https://cdn.example.org/start")
	target := origin.JoinPath("picture")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/start" {
			http.Redirect(w, req, target.String(), 302)
			return
		}
		if req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Error("foreign redirect regained document credentials or referrer")
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte("<svg/>"))
	}))
	defer srv.Close()
	local, _ := url.Parse(srv.URL)
	c := New()
	c.SetCookies(true, nil)
	c.cookies.store(origin, []*http.Cookie{{Name: "id", Value: "test", Secure: true, Path: "/"}})
	r := c.Resources(origin)
	defer r.Close()
	r.http.Transport = fixtureTransport{local}
	r.StartBatch(t.Context(), testImages(foreign))
	r.Wait()
	if n, _ := r.Usage(); n != 2 {
		t.Fatalf("prefetched %d requests", n)
	}
	if r.LoadImage(t.Context(), foreign, 100) == nil {
		t.Fatal("missing redirected image")
	}
	if _, ok := r.cache[resourceKey{Image, target.String(), ordinary}]; ok {
		t.Fatal("redirect shared an ordinary cache entry")
	}
}

// The first free slot starts a redirect to the last entry in the queue.
// The waiting enqueue must recheck the URL before taking another slot.
func TestPrefetchRedirectToQueuedImage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	ready := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/first":
			http.Redirect(w, req, "/last", 302)
			return
		case "/last":
			if hits.Add(1) == 1 {
				close(ready)
			}
		default:
			select {
			case <-ready:
			case <-req.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte("<svg/>"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	r := New().Resources(u)
	defer r.Close()
	defer cancel()
	urls := []*url.URL{u.JoinPath("first")}
	for i := range MaxConcurrentResources - 1 {
		urls = append(urls, u.JoinPath(strconv.Itoa(i)))
	}
	urls = append(urls, u.JoinPath("last"))
	r.Prefetch(ctx, testImages(urls...))
	if n, _ := r.Usage(); ctx.Err() != nil || n != len(urls) || hits.Load() != 1 {
		t.Fatalf("requests=%d destination hits=%d error=%v", n, hits.Load(), ctx.Err())
	}
}
