package graphics

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
)

func distantPNG(t *testing.T) *content.Document {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 80, 40))
	m.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, m); err != nil {
		t.Fatal(err)
	}
	return &content.Document{MediaType: "image/png", Body: data.Bytes()}
}

func TestDistantRasterLayoutAndScroll(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<style>body{margin:0}img{display:block}</style>
 <img src="/near"><div style="height:3000px"></div>
 <img srcset="/a 2x"><img src="/a"><img src="/b"><img src="/high" fetchpriority="high">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	r := remoteImages{"/near": distantPNG(t), "/a": distantPNG(t), "/b": distantPNG(t), "/high": distantPNG(t)}
	d := Display{Width: 400, Height: 300, Density: 2, OnDemand: true}
	updates := &PageResources{display: d}
	budget := decodeBudget{display: d, pixels: 4 * 80 * 40}
	page, _, err := budget.prepare(t.Context(), r, &p, d.Width, false, true, updates)
	if err != nil {
		t.Fatal(err)
	}
	if budget.pixels != 0 || len(updates.distant) != 3 || updates.Needed(d) {
		t.Fatalf("remaining %d, distant %v", budget.pixels, updates.distant)
	}
	for i, ref := range p.Images {
		img := page.Images[ref.Node]
		_, blank := img.(content.Blank)
		if img == nil || blank != (i > 0 && i < 4) || img.Bounds().Size() != image.Pt(80, 40) {
			t.Fatalf("image %d: %T", i, img)
		}
	}
	if page.ImageDensity[p.Images[1].Node] != 2 {
		t.Fatal("lost source density")
	}
	before, err := page.LayoutViewport(d.Width, d.Height, 1)
	if err != nil {
		t.Fatal(err)
	}
	if updates.ImageRange(before, d) == nil {
		t.Fatal("missing scroll range")
	}
	d.Top = 2800
	if !updates.Update(t.Context(), d) || updates.Needed(d) {
		t.Fatal("scroll did not resolve the distant images")
	}
	for _, ref := range p.Images {
		img := page.Images[ref.Node]
		if img == nil {
			t.Fatal("missing image after scroll")
		}
		if red, _, _, _ := img.At(0, 0).RGBA(); red != 65535 {
			t.Fatalf("missing pixels after scroll: %T", img)
		}
	}
	if page.Images[p.Images[1].Node] != page.Images[p.Images[2].Node] || budget.pixels != 0 {
		t.Fatal("duplicate image charged twice")
	}
	after, err := page.LayoutViewport(d.Width, d.Height, 1)
	if err != nil || before.Bounds != after.Bounds {
		t.Fatalf("scroll changed layout: %v, %v", before.Bounds, err)
	}
}

func TestDistantRasterSharedWithBackground(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<div style="height:3000px;background-image:url(/photo)"></div><img src="/photo">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 400, Height: 300, Density: 1, OnDemand: true}
	r := remoteImages{"/photo": distantPNG(t)}
	updates := &PageResources{display: d}
	budget := decodeBudget{display: d, pixels: 80 * 40}
	page, _, err := budget.prepare(t.Context(), r, &p, d.Width, false, true, updates)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Backgrounds) != 1 {
		t.Fatal("missing background")
	}
	d.Top = 2900
	if !updates.Update(t.Context(), d) {
		t.Fatal("missing scroll update")
	}
	for _, bg := range page.Backgrounds {
		if bg == nil || bg != page.Images[p.Images[0].Node] || budget.pixels != 0 {
			t.Fatal("background and image did not share the decode")
		}
	}
}

func TestDistantRasterCorruptBody(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<div style="height:3000px"></div><img src="/bad" alt="broken">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	doc := distantPNG(t)
	doc.Body = doc.Body[:33] // Valid PNG header without the pixel data.
	d := Display{Width: 400, Height: 300, Density: 1, OnDemand: true}
	page, updates, err := PrepareRemote(t.Context(), remoteImages{"/bad": doc}, &p, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := p.Images[0].Node
	if _, ok := page.Images[n].(content.Blank); !ok {
		t.Fatal("missing initial image size")
	}
	d.Top = 2900
	if !updates.Update(t.Context(), d) || !page.Broken[n] || page.Images[n] != nil || updates.Needed(d) {
		t.Fatal("invalid body left a permanent placeholder")
	}
}

func TestDistantRasterReselection(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<div style="height:3000px"></div><img srcset="/a 1x, /b 2x">`), origin)
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 400, Height: 300, Density: 1, OnDemand: true}
	page, updates, err := PrepareRemote(t.Context(), remoteImages{"/a": distantPNG(t), "/b": distantPNG(t)}, &p, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := p.Images[0].Node
	d.Density = 2
	if !updates.Update(t.Context(), d) || page.ImageDensity[n] != 2 {
		t.Fatal("distant image retained the old source density")
	}
	if _, ok := page.Images[n].(content.Blank); !ok {
		t.Fatal("resize decoded a distant image")
	}
	d.Top = 2900
	if !updates.Update(t.Context(), d) {
		t.Fatal("no pixels on scroll")
	}
	if _, ok := page.Images[n].(content.Blank); ok {
		t.Fatal("placeholder remained on scroll")
	}
}

func TestSmallImageScheduling(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	const icon = `<img width=18 height=18 src="/icon">`
	const spacer = `<img width=80 height=1 src="/space">`
	for _, tc := range []struct {
		name, markup string
		eager        bool
	}{
		{"icons and spacers", icon + spacer + `<img width=0 height=10 src="/space">`, true},
		{"three sources", icon + spacer + `<img width=1 height=1 src="/other">`, false},
		{"many references", strings.Repeat(icon, 33), false},
		{"repeated spacers", icon + strings.Repeat(spacer, 100) + `<img width=240 height=1 src="/space">`, true},
		{"collapsed spacers", icon + strings.Repeat(spacer, 40) + `<div hidden>` + spacer + `</div>`, true},
		{"lazy spacer", strings.Repeat(spacer, 40) + `<img width=40 height=1 loading=lazy src="/space">`, false},
		{"lazy", `<img width=18 height=18 loading=LAZY src="/icon">`, false},
		{"responsive", `<img width=18 height=18 srcset="/icon 1x">`, false},
		{"picture", "<picture>" + icon + "</picture>", false},
		{"replacement", "<style>img{content:url(/other)}</style>" + icon, false},
		{"css sizing", "<style>img{width:400px}</style>" + icon, false},
		{"area", `<img width=40 height=40 src="/icon">`, false},
		{"width", `<img width=100 height=1 src="/icon">`, false},
		{"unsized", icon + `<img src="/space">`, false},
		{"invalid", icon + `<img width=-1 height=1 src="/space">`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := html.ParseAt([]byte(`<div style="height:3000px"></div>`+tc.markup), origin)
			if err != nil {
				t.Fatal(err)
			}
			doc := distantPNG(t)
			r := imageRequests{remoteImages{"/icon": doc, "/space": doc, "/other": doc}, map[string]bool{}}
			d := Display{Width: 400, Height: 300, Density: 1, OnDemand: true}
			page, updates, err := PrepareRemote(t.Context(), r, &p, d, nil)
			if err != nil {
				t.Fatal(err)
			}
			n := p.Images[0].Node
			_, parked := updates.distant[n]
			if parked == tc.eager {
				t.Fatalf("parked=%t, requests=%v", parked, r.paths)
			}
			d.Top = 2900
			if updates.Update(t.Context(), d) != parked {
				t.Fatal("unexpected image update on scroll")
			}
			if img := page.Images[n]; img == nil || img.Bounds().Size() != image.Pt(80, 40) {
				t.Fatalf("missing decoded pixels after scroll: %T", img)
			}
		})
	}
}

func TestProgressiveSpacers(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	const spacer = `<img width=80 height=1 src="/space">`
	for _, tc := range []struct {
		name, extra string
		pending     bool
	}{
		{"shared background", `<style>div{background-image:url(/arrow)}</style>`, false},
		{"cross origin", `<img width=12 height=12 src="https://other.example/icon">`, true},
		{"large image", `<img width=400 height=300 src="/hero">`, true},
		{"many backgrounds", `<style>div{background-image:url(/a),url(/b),url(/c)}</style>`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := html.ParseAt([]byte(`<div>`+strings.Repeat(spacer, 100)+tc.extra+`</div>`), origin)
			if err != nil {
				t.Fatal(err)
			}
			doc := distantPNG(t)
			r := imageRequests{remoteImages{"/space": doc, "/arrow": doc}, map[string]bool{}}
			d := Display{Width: 400, Height: 300, Density: 1, OnDemand: true, ProgressiveImages: true}
			page, updates, err := PrepareRemote(t.Context(), r, &p, d, nil)
			if err != nil {
				t.Fatal(err)
			}
			if updates.ImagesPending() != tc.pending {
				t.Fatalf("pending=%t, paths=%v", updates.ImagesPending(), r.paths)
			}
			if !tc.pending && (page.Images[p.Images[99].Node] == nil || !r.paths["/arrow"]) {
				t.Fatal("missing first-pass image", r.paths)
			}
		})
	}
}
