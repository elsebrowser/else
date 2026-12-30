package graphics

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics/bitmap"
)

func TestParallelRasterDecode(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"overlap", "budget", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			both := make(chan struct{})
			var calls, downloads atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				downloads.Add(1)
				if mode == "overlap" && r.URL.Path == "/last" {
					select {
					case <-both:
					case <-r.Context().Done():
						return
					}
				}
				w.Header().Set("Content-Type", "image/png")
				w.Write(encoded.Bytes())
			}))
			defer srv.Close()
			origin, _ := url.Parse(srv.URL)
			r := client.New().Resources(origin)
			defer r.Close()
			remaining := 300
			if mode == "budget" {
				remaining = 100
			}
			d := imageDecoder{remaining: &remaining, cache: make(map[*content.Document]image.Image)}
			d.decode = func(ctx context.Context, doc *content.Document, size, kept image.Point, width int) image.Image {
				n := calls.Add(1)
				if mode == "cancel" {
					cancel()
					return nil
				}
				if mode == "overlap" {
					if n == 2 {
						close(both)
					}
					select {
					case <-both:
					case <-ctx.Done():
						return nil
					}
				}
				return bitmap.Decode(ctx, doc, size, kept, width)
			}
			a, b, c := origin.JoinPath("first"), origin.JoinPath("second"), origin.JoinPath("last")
			alias := *a
			alias.Fragment = "other"
			// Dispatch B first. A must still receive the first pixel reservation.
			var queue []client.Transfer
			for _, u := range []*url.URL{b, a, &alias, c} {
				queue = append(queue, client.Transfer{URL: u, Kind: client.Image, Pixels: remaining})
			}
			d.prefetch(ctx, r, queue, []*url.URL{a, &alias, b, c})
			if mode == "cancel" {
				if ctx.Err() != context.Canceled || calls.Load() < 1 {
					t.Fatal(ctx.Err(), calls.Load())
				}
				return
			}
			if ctx.Err() != nil || remaining != 0 || downloads.Load() != 3 {
				t.Fatal(ctx.Err(), remaining, downloads.Load())
			}
			if d.cache[r.LoadImage(ctx, a, 1)] == nil {
				t.Fatal("lost first image")
			}
			if mode == "budget" {
				_, blank := d.cache[r.LoadImage(ctx, b, 1)].(content.Blank)
				if calls.Load() != 1 || !blank {
					t.Fatal("exceeded pixel budget")
				}
			} else if calls.Load() != 3 || len(d.cache) != 3 {
				t.Fatal("duplicate decode", calls.Load(), len(d.cache))
			}
		})
	}
}

// Like the renderer, this loader queues transfers but leaves the pool
// with its peer. Each URL returns the same document on subsequent reads.
type remoteImages map[string]*content.Document

func (remoteImages) Prefetch(context.Context, []client.Transfer) {}
func (remoteImages) Load(context.Context, *url.URL, client.ResourceKind) *content.Document {
	return nil
}
func (r remoteImages) LoadImage(_ context.Context, u *url.URL, _ int) *content.Document {
	return r[u.Path]
}

func TestRemoteParallelRasterDecode(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	r := remoteImages{}
	for _, path := range []string{"a", "b", "c", "d"} {
		r[path] = &content.Document{MediaType: "image/png", Body: body.Bytes()}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var calls atomic.Int32
	// Hold each worker until all three distinct images are decoding.
	started := make(chan struct{})
	remaining := 300
	d := imageDecoder{remaining: &remaining, cache: make(map[*content.Document]image.Image)}
	d.decode = func(ctx context.Context, doc *content.Document, size, kept image.Point, width int) image.Image {
		if calls.Add(1) == 3 {
			close(started)
		}
		select {
		case <-started:
			return bitmap.Decode(ctx, doc, size, kept, width)
		case <-ctx.Done():
			return nil
		}
	}
	var batch resourceBatch
	var applied string
	for i, path := range []string{"a", "a", "b", "c", "d"} {
		// The last transfer has highest priority, but only the first three
		// distinct images fit the page's pixel budget.
		batch = append(batch, task{u: &url.URL{Path: path}, kind: client.Image, priority: i, decodeAhead: true, apply: func(context.Context) bool {
			img := d.cache[r[path]]
			_, blank := img.(content.Blank)
			if img == nil || blank != (path == "d") {
				t.Errorf("image %s got %T", path, img)
			}
			applied += path
			return true
		}})
	}
	batch.run(ctx, r, &d, 0)
	if ctx.Err() != nil || calls.Load() != 3 || remaining != 0 || applied != "aabcd" {
		t.Fatalf("context %v, %d decodes, %d pixels left, applied %q", ctx.Err(), calls.Load(), remaining, applied)
	}
}

func TestRemoteOrderedImageBudget(t *testing.T) {
	var body bytes.Buffer
	pixels := image.NewRGBA(image.Rect(0, 0, 10, 10))
	if err := png.Encode(&body, pixels); err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse("https://example.org/")
	for name, first := range map[string]*content.Document{
		"PNG":         {MediaType: "image/png", Body: body.Bytes()},
		"native JPEG": {MediaType: "image/jpeg", Pixels: pixels},
		"SVG":         {MediaType: "image/svg+xml", Body: []byte(`<svg width="10" height="10"><rect width="10" height="10"/></svg>`)},
	} {
		t.Run(name, func(t *testing.T) {
			src := `<img src="/first"><img src="/second"><img src="/second"><img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(body.Bytes()) + `"><img src="/third"><img src="/fourth">`
			p, err := html.ParseAt([]byte(src), origin)
			if err != nil {
				t.Fatal(err)
			}
			r := remoteImages{"/first": first}
			for _, path := range []string{"/second", "/third", "/fourth"} {
				r[path] = &content.Document{MediaType: "image/png", Body: body.Bytes()}
			}
			budget := decodeBudget{pixels: 400, display: Display{Width: 320, Density: 1}}
			page, _, err := budget.prepare(t.Context(), r, &p, 320, false, true, nil)
			if err != nil {
				t.Fatal(err)
			}
			if budget.pixels != 0 || len(page.Images) != 6 {
				t.Fatalf("%d pixels left, %d images", budget.pixels, len(page.Images))
			}
			for i, ref := range p.Images {
				img := page.Images[ref.Node]
				_, blank := img.(content.Blank)
				if img == nil || blank != (i == 5) {
					t.Errorf("image %d got %T", i, img)
				}
			}
		})
	}
}

func TestDecodedRasterBudget(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 8))); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=600")
		w.Write(b.Bytes())
	}))
	defer srv.Close()
	c := client.New()
	c.SetCache(true, false)
	u, _ := url.Parse(srv.URL)
	load := func(pixels int) image.Image {
		t.Helper()
		r := c.Resources(u)
		defer r.Close()
		doc := r.LoadImage(t.Context(), u, 1000)
		if doc == nil {
			t.Fatal("missing raster")
		}
		left := pixels
		img := decode(t.Context(), doc, &left, 500)
		if pixels >= 128 && left != pixels-128 || pixels < 128 && left != pixels {
			t.Fatalf("incorrect charge %d -> %d", pixels, left)
		}
		return img
	}
	first := load(130)
	if first == nil || load(129) != first || load(127) != content.NewBlank(image.Pt(16, 8)) {
		t.Fatal("cached decode skipped image budget")
	}
	c.ClearDecodedImages()
	if load(128) == first || hits.Load() != 1 {
		t.Fatal("expected a new decode without a new transfer")
	}
}

func TestWebPDecodeWorkers(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(6))
	for _, tc := range []struct {
		media      string
		side, want int
	}{
		{"image/webp", 512, 6},
		{"image/webp", 2048, 3},
		{"image/png", 512, 3},
	} {
		synctest.Test(t, func(t *testing.T) {
			d := imageDecoder{cache: make(map[*content.Document]image.Image), reserved: make(map[*content.Document]rasterSize)}
			size := image.Pt(tc.side, tc.side)
			var docs []*content.Document
			for range 8 {
				doc := &content.Document{MediaType: tc.media}
				docs = append(docs, doc)
				d.reserved[doc] = rasterSize{size, size}
			}
			release := make(chan struct{})
			var started atomic.Int32
			d.decode = func(context.Context, *content.Document, image.Point, image.Point, int) image.Image {
				started.Add(1)
				<-release
				return nil
			}
			go d.parallel(t.Context(), len(docs), slices.Values(docs))
			synctest.Wait()
			got := int(started.Load())
			close(release)
			if got != tc.want {
				t.Errorf("%s side %d: %d simultaneous decodes, want %d", tc.media, tc.side, got, tc.want)
			}
		})
	}
}

// The retained image is small but each worker must first decode the original.
// Hold the decoders without allocating large bitmaps.
func TestConcurrentSourcePixelBudget(t *testing.T) {
	for _, tc := range []struct {
		size image.Point
		want int
	}{
		{image.Pt(4000, 4000), 2},
		{image.Pt(8000, 4000), 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			d := imageDecoder{cache: make(map[*content.Document]image.Image), reserved: make(map[*content.Document]rasterSize)}
			var docs []*content.Document
			for range 4 {
				doc := &content.Document{MediaType: "image/png"}
				docs = append(docs, doc)
				d.reserved[doc] = rasterSize{tc.size, content.ShrunkSize(tc.size, 800)}
			}
			release := make(chan struct{})
			var started atomic.Int32
			d.decode = func(context.Context, *content.Document, image.Point, image.Point, int) image.Image {
				started.Add(1)
				<-release
				return nil
			}
			go d.parallel(t.Context(), len(docs), slices.Values(docs))
			synctest.Wait()
			if got := int(started.Load()); got != tc.want {
				t.Errorf("%v: %d active decodes, want %d", tc.size, got, tc.want)
			}
			close(release)
			synctest.Wait()
			if int(started.Load()) != len(docs) {
				t.Error("lost queued decodes")
			}
		})
	}
}

// Run with -benchtime=1x in a fresh process for peak memory measurements.
// Input generation is outside the timed loop.
func BenchmarkShrinkBatch(b *testing.B) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 4800, 4000))); err != nil {
		b.Fatal(err)
	}
	var docs []*content.Document
	for range 3 {
		docs = append(docs, &content.Document{MediaType: "image/png", Body: encoded.Bytes()})
	}
	runtime.GC()
	b.ReportAllocs()
	for b.Loop() {
		remaining := MaxPagePixels
		d := imageDecoder{remaining: &remaining, width: 960, cache: make(map[*content.Document]image.Image), decode: bitmap.Decode}
		d.parallel(b.Context(), len(docs), slices.Values(docs))
		for _, doc := range docs {
			if img := d.cache[doc]; img == nil || content.Kept(img) != image.Pt(960, 800) {
				b.Fatal("missing resized image")
			}
		}
	}
}

func TestCanceledImageWork(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	left := 100
	d := imageDecoder{remaining: &left, cache: make(map[*content.Document]image.Image)}
	r := imageRequests{paths: make(map[string]bool)}
	batch := resourceBatch{
		{u: &url.URL{Path: "/one"}, kind: client.Image, decodeAhead: true},
		{u: &url.URL{Path: "/two"}, kind: client.Image, decodeAhead: true},
	}
	if batch.run(ctx, r, &d, 0) || len(r.paths) != 0 {
		t.Error("prefetched after cancellation")
	}
	doc := &content.Document{Pixels: image.NewRGBA(image.Rect(0, 0, 10, 10))}
	d.parallel(ctx, 1, slices.Values([]*content.Document{doc}))
	if left != 100 || len(d.cache) != 0 {
		t.Error("charged or cached pixels after cancellation")
	}
}

func TestCancelQueuedLargeDecodes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		d := imageDecoder{cache: make(map[*content.Document]image.Image), reserved: make(map[*content.Document]rasterSize)}
		var docs []*content.Document
		for range 5 {
			doc := &content.Document{MediaType: "image/png"}
			docs = append(docs, doc)
			d.reserved[doc] = rasterSize{image.Pt(8000, 4000), image.Pt(800, 400)}
		}
		var started atomic.Int32
		d.decode = func(context.Context, *content.Document, image.Point, image.Point, int) image.Image {
			started.Add(1)
			<-ctx.Done()
			return nil
		}
		go d.parallel(ctx, len(docs), slices.Values(docs))
		synctest.Wait()
		cancel()
		synctest.Wait()
		if started.Load() != 1 {
			t.Fatalf("started %d decodes", started.Load())
		}
	})
}
