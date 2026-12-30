package graphics

import (
	"context"
	"image"
	"net/url"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
)

type imageRequests struct {
	remoteImages
	paths map[string]bool
}

func (r imageRequests) Prefetch(_ context.Context, queue []resource.Transfer) {
	for _, tr := range queue {
		r.paths[tr.URL.Path] = true
	}
}

func (r imageRequests) LoadImage(ctx context.Context, u *url.URL, pixels int) *content.Document {
	r.paths[u.Path] = true
	return r.remoteImages.LoadImage(ctx, u, pixels)
}

func TestCSSImageSelectionAndScroll(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	sheet, _ := origin.Parse("/styles/site.css")
	p, err := html.ParseAt([]byte(`<link rel="stylesheet" href="/styles/site.css">
		<picture><source srcset="/large 2x"><img src="/original"></picture>
		<div style="height:3000px"></div>
		<img srcset="/other 2x" width="40" height="20" class="far">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	p.ScriptSheets = map[string]*content.Document{sheet.String(): {URL: sheet, MediaType: "text/css", Body: []byte(`img{content:url(near)}.far{content:url(far)}`)}}
	r := imageRequests{remoteImages{"/styles/near": distantPNG(t), "/styles/far": distantPNG(t)}, map[string]bool{}}
	d := Display{Width: 400, Height: 300, Density: 2, OnDemand: true}
	page, updates, err := PrepareRemote(t.Context(), r, &p, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, last := p.Images[0].Node, p.Images[1].Node
	if len(r.paths) != 1 || !r.paths["/styles/near"] || page.Images[first] == nil || page.ImageDensity[first] != 1 {
		t.Fatalf("first viewport requested %v, density %v", r.paths, page.ImageDensity[first])
	}
	d.Top = 2900
	if !updates.Update(t.Context(), d) || len(r.paths) != 2 || !r.paths["/styles/far"] || page.ImageDensity[last] != 1 {
		t.Fatalf("scroll requested %v, density %v", r.paths, page.ImageDensity[last])
	}
	if red, _, _, _ := page.Images[last].At(0, 0).RGBA(); red != 65535 {
		t.Fatal("missing replacement pixels after scroll")
	}
}

func TestCSSImageFallback(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<img style="content:url(/bad)" srcset="/small 1x, /large 2x">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	r := remoteImages{"/bad": {MediaType: "image/png", Body: []byte("invalid")}, "/large": distantPNG(t), "/small": distantPNG(t)}
	d := Display{Width: 400, Density: 2}
	page, updates, err := PrepareRemote(t.Context(), r, &p, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := p.Images[0].Node
	if page.Images[n] == nil || page.Broken[n] || page.ImageDensity[n] != 2 {
		t.Fatal("missing responsive fallback for broken CSS image")
	}
	d.Density = 1
	if !updates.Update(t.Context(), d) || page.ImageDensity[n] != 1 {
		t.Fatal("fallback did not respond to a density change")
	}
}

func TestCSSImageMediaChange(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<style>@media (min-width:600px){img{content:url(/wide)}}</style><img src="/plain">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	r := remoteImages{"/wide": distantPNG(t), "/plain": distantPNG(t)}
	d := Display{Width: 400, Height: 300, Density: 1}
	page, updates, err := PrepareRemote(t.Context(), r, &p, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := p.Images[0].Node
	plain := page.Images[n]
	d.Width = 800
	if !updates.Update(t.Context(), d) || page.Images[n] == nil || page.Images[n] == plain {
		t.Fatal("media query did not replace the plain src")
	}
	d.Width = 400
	if !updates.Update(t.Context(), d) || page.Images[n] != plain {
		t.Fatal("plain src was not restored")
	}
}

// A cache lookup happens on the decoding worker. Hold each worker until
// the other image starts so serial decoding cannot pass this test.
type pairedCache struct {
	ctx     context.Context
	started chan struct{}
	peer    chan struct{}
}

func (c pairedCache) Lookup(int) image.Image {
	close(c.started)
	select {
	case <-c.peer:
	case <-c.ctx.Done():
	}
	return nil
}
func (pairedCache) Store(int, image.Image) {}

func TestCSSAndHTMLShareRasterWorkers(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<img src="/html"><div style="background:url(/svg)"></div>
		<div style="background:url(/css)"></div><p style="content:url(/css)"></p>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	a, b := make(chan struct{}), make(chan struct{})
	r := remoteImages{"/html": distantPNG(t), "/css": distantPNG(t), "/svg": {MediaType: "image/svg+xml", Body: []byte(`<svg width="10" height="10"><rect width="10" height="10"/></svg>`)}}
	r["/html"].Decoded = pairedCache{ctx, a, b}
	r["/css"].Decoded = pairedCache{ctx, b, a}
	budget := decodeBudget{pixels: 2*80*40 + 100, display: Display{Width: 400, Density: 1}}
	page, _, err := budget.prepare(ctx, r, &p, 400, false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || budget.pixels != 0 || len(page.Images) != 2 || len(page.Backgrounds) != 2 {
		t.Fatalf("context %v, pixels left %d, images %d, backgrounds %d", ctx.Err(), budget.pixels, len(page.Images), len(page.Backgrounds))
	}
}

func TestProgressiveImages(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<style>main {background-image:url(/bg)}</style><main>
 <img fetchpriority=high src="/hero"><img width=40 height=30 src="/normal"><img src="/missing">
 </main>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	r := imageRequests{remoteImages{"/hero": distantPNG(t), "/normal": distantPNG(t), "/bg": distantPNG(t)}, map[string]bool{}}
	d := Display{Width: 400, Height: 300, Density: 1, OnDemand: true, ProgressiveImages: true}
	page, updates, err := PrepareRemote(t.Context(), r, &p, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !updates.ImagesPending() || len(r.paths) != 1 || !r.paths["/hero"] || len(page.Broken) != 0 {
		t.Fatalf("preview paths %v broken %d", r.paths, len(page.Broken))
	}
	if !updates.FinishImages(t.Context()) || updates.ImagesPending() || updates.FinishImages(t.Context()) {
		t.Fatal("expected one image pass")
	}
	if !r.paths["/normal"] || !r.paths["/bg"] || page.Images[p.Images[1].Node] == nil || !page.Broken[p.Images[2].Node] {
		t.Fatalf("final paths %v broken %d", r.paths, len(page.Broken))
	}
}
