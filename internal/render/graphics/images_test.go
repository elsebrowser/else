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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestFixedIllustration(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/site.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte(`.home::before {content:""; position:fixed; inset:0; z-index:-1; background:url("mark.svg") no-repeat right 3.5vw bottom 5vh / min(18rem, 40vw); opacity:0.08}`))
		case "/assets/mark.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg viewBox="0 0 32 32"><defs><filter id="s"><feDropShadow dx="-2" dy="1" stdDeviation="1" flood-color="#000" flood-opacity=".3"/></filter></defs><g filter="url(#s)"><path fill="#fff" d="M6 12A11 11 0 0 1 28 12V25H6Z"/></g></svg>`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<link rel="stylesheet" href="/assets/site.css"><body class="home" style="background:#000"><main style="height:500px">Hello</main>`), u)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareWidth(t.Context(), client.New(), &p, 400)
	if err != nil {
		t.Fatal(err)
	}
	list, err := prepared.Layout(400)
	if err != nil {
		t.Fatal(err)
	}
	cmd := list.Commands[1]
	bottom := list.Bounds.Dy() - int(float64(list.Bounds.Dy())*.05+.5)
	if cmd.Image == nil || cmd.Bounds != image.Rect(226, bottom-160, 386, bottom) {
		t.Fatalf("missing or misplaced illustration %v", cmd.Bounds)
	}
	if _, _, _, a := cmd.Image.At(80, 40).RGBA(); a>>8 != 20 {
		t.Errorf("arc alpha %d", a>>8)
	}
	if _, _, _, a := cmd.Image.At(22, 80).RGBA(); a == 0 {
		t.Error("missing shadow")
	}

	// Resize the prepared page across the 40vw and 18rem branches.
	for _, tc := range []struct{ width, size, right int }{
		{390, 156, 14},
		{1280, 288, 45},
	} {
		list, err := prepared.Layout(tc.width)
		if err != nil {
			t.Fatal(err)
		}
		x := tc.width - tc.right
		want := image.Rect(x-tc.size, bottom-tc.size, x, bottom)
		if got := list.Commands[1].Bounds; got != want {
			t.Errorf("width %d: illustration %v, want %v", tc.width, got, want)
		}
		canvas, err := raster.Paint(list, want, 1)
		if err != nil {
			t.Fatal(err)
		}
		if r, _, _, _ := canvas.Image.At(tc.size/2, tc.size/4).RGBA(); r>>8 != 20 {
			t.Errorf("width %d: white over black at 8%% opacity gave red %d", tc.width, r>>8)
		}
	}
}

func TestInlineListIllustration(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>ul{list-style:none;margin:0;padding:0}li{position:relative;padding-left:24px}svg{position:absolute;left:0;top:5px}</style><body style="margin:0"><ul><li><svg width="12" height="10" viewBox="0 0 12 10"><path d="M0 0H12V10H0Z" fill="white" fill-opacity=".87"></path></svg>Feature</li></ul>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep, err := PrepareWidth(t.Context(), client.New(), &p, 390)
	if err != nil {
		t.Fatal(err)
	}
	l, err := prep.Layout(390)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Commands) != 3 || l.Commands[1].Text != "Feature" || l.Commands[1].Bounds.Min.X != 24 || l.Commands[2].Image == nil || l.Commands[2].Bounds != image.Rect(0, 5, 12, 15) {
		t.Fatal(l.Commands)
	}
	if _, _, _, a := l.Commands[2].Image.At(5, 5).RGBA(); a>>8 != 222 {
		t.Fatal(a >> 8)
	}
}

func TestImportedSheet(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/css/main.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte(`@import url("sub/base.css");@import "skip.css" print; div{height:48px}`))
		case "/css/sub/base.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte(`div{height:20px;width:120px;background-image:url(pic.svg)}`))
		case "/css/sub/pic.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg viewBox="0 0 4 2"><rect width="4" height="2" fill="green"/></svg>`))
		default:
			t.Error("unexpected request", r.URL)
		}
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL + "/")
	for _, source := range []string{
		`<link rel="stylesheet" href="/css/main.css">`,
		`<style>@import "css/sub/base.css";@import "skip.css" print;div{height:48px}</style>`,
		`<style>div{width:120px;height:48px;background:url(css/sub/pic.svg)}@import "late.css";</style>`,
		`<style media="print">@import "skip.css";</style><link rel="stylesheet" href="/css/main.css">`,
	} {
		page, err := html.ParseAt([]byte(`<!doctype html>`+source+`<div></div>`), u)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := Prepare(t.Context(), client.New(), &page)
		if err != nil {
			t.Fatal(err)
		}
		for _, width := range []int{390, 1280} {
			l, err := prepared.Layout(width)
			if err != nil {
				t.Fatal(err)
			}
			if len(l.Commands) != 2 || l.Commands[1].Image == nil || l.Commands[1].ImageSize != image.Pt(96, 48) {
				t.Fatalf("%s: expected a 96x48 background, got %d commands", source, len(l.Commands))
			}
		}
	}
}

func imageLayout(t *testing.T, page *document.Page) *paint.List {
	t.Helper()
	p, err := Prepare(t.Context(), client.New(), page)
	if err != nil {
		t.Fatal(err)
	}
	l, err := p.Layout(390)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestBackgroundImageLayers(t *testing.T) {
	var requests atomic.Int32
	both := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		ink := "red"
		if r.URL.Path == "/blue.svg" {
			ink = "blue"
		}
		w.Write([]byte(`<svg width="10" height="10"><rect width="10" height="10" fill="` + ink + `"/></svg>`))
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	page, err := html.ParseAt([]byte(`<style>body{margin:0}div{width:100px;height:50px;background:url(red.svg) left top/10px 10px no-repeat,url(red.svg) right bottom/10px 10px no-repeat,url(blue.svg) center/cover no-repeat}</style><div></div>`), u)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p, err := Prepare(ctx, client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.Layout(300)
	if err != nil {
		t.Fatal(err)
	}
	c, err := raster.Paint(list, list.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 || c.Image.RGBAAt(5, 5).R != 255 || c.Image.RGBAAt(95, 45).R != 255 || c.Image.RGBAAt(50, 25).B != 255 {
		t.Fatal(requests.Load(), list.Commands)
	}
}

func TestFirstLetterBackgroundLoads(t *testing.T) {
	base, _ := url.Parse("https://example.com/")
	page, err := html.ParseAt([]byte(`<!doctype html><style>p::first-letter{background:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='4' height='4'%3E%3Crect width='4' height='4' fill='red'/%3E%3C/svg%3E")}</style><p>Hello`), base)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := PrepareRemote(context.Background(), nil, &page, Display{Width: 400, Height: 300, Density: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Backgrounds) != 1 {
		t.Fatalf("%d backgrounds", len(p.Backgrounds))
	}
	for source, img := range p.Backgrounds {
		if img == nil {
			t.Errorf("%s did not load", source.Src)
		}
	}
}

// Images held in the address load as backgrounds and in img elements, with the
// same checks as any other.
func TestInlineImages(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	const drawing = `<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"><rect width="3" height="2"/></svg>`
	encoded := base64.StdEncoding.EncodeToString(picture.Bytes())
	vector := base64.StdEncoding.EncodeToString([]byte(drawing))
	base, _ := url.Parse("https://example.com/")
	for address, want := range map[string]bool{
		"data:image/png;base64," + encoded:                         true,
		"DATA:image/PNG;BASE64," + url.QueryEscape(encoded):        true,
		"data:image/png;base64," + strings.TrimRight(encoded, "="): true,
		"data:image/png;base64," + encoded[:8] + " " + encoded[8:]: true,
		"data:image/svg+xml;charset=utf-8;base64," + vector:        true,
		"data:image/svg+xml;utf8," + url.PathEscape(drawing):       true,
		"data:image/jpeg;base64," + encoded:                        false,
		"data:text/html;base64," + encoded:                         false,
		"data:image/png;base64,!!!!":                               false,
		"data:image/png;base64," + encoded[:len(encoded)/8*4]:      false,
		"data:image/png": false,
	} {
		page, err := html.ParseAt([]byte(`<!doctype html><p style="background:url('`+address+`')">Hello</p><img src="`+address+`"><img src="`+address+`">`), base)
		if err != nil {
			t.Fatal(err)
		}
		p, _, err := PrepareRemote(context.Background(), nil, &page, Display{Width: 400, Height: 300, Density: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		backgrounds, images := 0, 0
		for _, img := range p.Backgrounds {
			if img != nil && img.Bounds().Dx() == 3 {
				backgrounds++
			}
		}
		for _, img := range p.Images {
			if img != nil && img.Bounds().Dx() == 3 {
				images++
			}
		}
		if want && (backgrounds != 1 || images != 2) || !want && backgrounds+images != 0 {
			t.Errorf("%.60s: %d backgrounds and %d images, want loaded %v", address, backgrounds, images, want)
		}
	}
}

// Text around a shape shows what is in its picture, so only one that the page
// may read gives a float a shape, whatever the address that asked for it.
func TestShapeImageOrigin(t *testing.T) {
	drawing := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="5" height="10"/></svg>`)
	base, _ := url.Parse("https://example.com/")
	for address, test := range map[string]struct {
		final  string
		shaped bool
	}{
		"/a.svg":                      {"https://example.com/a.svg", true},
		"/moved.svg":                  {"https://other.example/a.svg", false},
		"https://other.example/a.svg": {"https://other.example/a.svg", false},
		"data:image/svg+xml," + url.PathEscape(string(drawing)): {"", true},
	} {
		page, err := html.ParseAt([]byte(`<!doctype html><div style="float:left;shape-outside:url('`+address+`')"></div>`), base)
		if err != nil {
			t.Fatal(err)
		}
		from, _ := base.Parse(address)
		final, _ := url.Parse(test.final)
		p, _, err := PrepareRemote(t.Context(), remoteImages{from.Path: {URL: final, MediaType: "image/svg+xml", Body: drawing}}, &page, Display{Width: 400, Height: 300, Density: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(p.Shapes) == 1; got != test.shaped || len(p.Backgrounds) != 1 {
			t.Errorf("%.40s: shape %v, want %v", address, got, test.shaped)
		}
	}
}
