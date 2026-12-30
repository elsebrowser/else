package graphics

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/layout"
)

func preparedFrames(t *testing.T, markup string) *layout.Prepared {
	t.Helper()
	u, _ := url.Parse("https://example.invalid/dir/index.html")
	page, err := html.ParseAt([]byte(markup), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFrameViewport(t *testing.T) {
	p := preparedFrames(t, `<style>body{margin:0}a{color:green}iframe{display:block;width:50%;border:0;margin-left:14px}</style><iframe height=60 srcdoc='<style>body{margin:0}a{color:red}@media(width>150px){a{color:blue}}</style><a href="next">inside</a><div style="position:fixed;bottom:0">foot</div><div style="height:100px"></div><a href="later">outside</a>'>fallback</iframe><div>after</div>`)
	for _, w := range []int{200, 400} {
		l, err := p.Layout(w)
		if err != nil {
			t.Fatal(err)
		}
		box := image.Rect(14, 0, 14+w/2, 60)
		if len(l.Links) != 1 || l.Links[0].URL.Path != "/dir/next" || !l.Links[0].Bounds.In(box) || l.HitTest(l.Links[0].Bounds.Min) == nil {
			t.Fatalf("links %+v", l.Links)
		}
		seen := map[string]bool{}
		for _, c := range l.Commands {
			seen[c.Text] = true
			switch c.Text {
			case "inside":
				want := color.RGBA{R: 255, A: 255}
				if w == 400 {
					want = color.RGBA{B: 255, A: 255}
				}
				if c.Colour != want || c.Clip == nil || *c.Clip != box {
					t.Errorf("child %v %v", c.Colour, c.Clip)
				}
			case "foot":
				if !c.Bounds.In(box) || c.Bounds.Min.Y < 30 {
					t.Errorf("fixed %v", c.Bounds)
				}
			case "after":
				if c.Bounds.Min.Y < 60 {
					t.Error(c.Bounds)
				}
			case "outside", "fallback":
				t.Error(c.Text)
			}
		}
		if !seen["inside"] || !seen["foot"] || !seen["after"] {
			t.Error(seen)
		}
	}
}

func TestInlineFrameAndSandbox(t *testing.T) {
	p := preparedFrames(t, `<iframe sandbox srcdoc='<a href="/x">hello</a>'></iframe><iframe style="display:none" srcdoc="hidden"></iframe>`)
	list, err := p.Layout(700)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Links) != 0 {
		t.Fatal("sandbox link escaped")
	}
	found := false
	for _, cmd := range list.Commands {
		if cmd.Text == "hidden" {
			t.Error("hidden frame")
		}
		if cmd.Text == "hello" && cmd.Clip != nil && cmd.Clip.Size() == image.Pt(300, 150) {
			found = true
		}
	}
	if !found {
		t.Error("missing default inline frame")
	}
}

// A frame's page prefers its element's scheme, and has a canvas of its own only
// when its root element's scheme is not the same.
func TestFrameColorScheme(t *testing.T) {
	const media = `<style>@media (prefers-color-scheme:dark){p{color:rgb(1,2,3)}}</style>`
	for _, tc := range []struct {
		element, page string
		canvas        color.RGBA
		dark          bool // whether the page prefers it
	}{
		{"light", "", color.RGBA{}, false},
		{"dark", "", color.RGBA{255, 255, 255, 255}, true},
		{"light", "<style>:root{color-scheme:dark}</style>", color.RGBA{18, 18, 18, 255}, false},
		{"dark", "<style>:root{color-scheme:dark}</style>", color.RGBA{}, true},
		{"dark", "<style>:root{color-scheme:light dark}</style>", color.RGBA{}, true},
		{"light", "<style>:root{color-scheme:dark;background:rgba(0,128,0,.5)}</style>", color.RGBA{9, 73, 9, 255}, false},
		{"dark", "<style>:root{background:rgba(0,128,0,.5)}</style>", color.RGBA{127, 191, 127, 255}, true},
	} {
		p := preparedFrames(t, `<iframe style="border:none;color-scheme:`+tc.element+`" srcdoc="`+tc.page+media+`<p>text"></iframe>`)
		list, err := p.Layout(600)
		if err != nil {
			t.Fatal(err)
		}
		var canvas color.RGBA
		dark := false
		for _, cmd := range list.Commands[1:] {
			if cmd.Text == "" && cmd.Image == nil && cmd.Colour.A != 0 && cmd.Clip != nil && cmd.Clip.Size() == image.Pt(300, 150) {
				canvas = cmd.Colour
			}
			dark = dark || cmd.Text == "text" && cmd.Colour == color.RGBA{1, 2, 3, 255}
		}
		near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 1 }
		if !near(canvas.R, tc.canvas.R) || !near(canvas.G, tc.canvas.G) || canvas.A != tc.canvas.A || dark != tc.dark {
			t.Errorf("%s %s: canvas %v, want %v, dark %t", tc.element, tc.page, canvas, tc.canvas, dark)
		}
	}
}

func TestRepeatedFrameBudget(t *testing.T) {
	p := preparedFrames(t, strings.Repeat(`<iframe srcdoc="inline"></iframe>`, 20))
	if len(p.Frames) != 8 {
		t.Error(len(p.Frames))
	}
}

func TestFrameStacking(t *testing.T) {
	p := preparedFrames(t, `<style>iframe,a{position:absolute;top:0;left:0}iframe{z-index:2;border:none}a{z-index:1}</style><iframe srcdoc='<style>body{margin:0}</style><a href="/child">child</a><div style="position:absolute;top:0;background:red;width:10px;height:10px"></div>'></iframe><a href="/parent">parent</a>`)
	list, err := p.Layout(600)
	if err != nil {
		t.Fatal(err)
	}
	if hit := list.HitTest(image.Pt(3, 3)); hit == nil || hit.URL.Path != "/child" {
		t.Errorf("wrong target %+v", hit)
	}
	last := list.Commands[len(list.Commands)-1]
	if last.Colour != (color.RGBA{R: 255, A: 255}) {
		t.Errorf("expected red overlay, got %v", last.Colour)
	}
}

func TestInlineFramePreparationOrder(t *testing.T) {
	paths := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		if r.URL.Path == "/frame" {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<img src="/third">`)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		io.WriteString(w, `<svg width="10" height="10"/>`)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	page, err := html.ParseAt([]byte(`<iframe srcdoc='<img src="/first">'></iframe>
 <iframe srcdoc='<img src="/second">'></iframe>
 <iframe src="/frame"></iframe>
 <iframe sandbox srcdoc='<img src="/forbidden">'></iframe>`), base)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := Prepare(t.Context(), client.New(), &page)
	if err != nil || len(prepared.Frames) != 4 {
		t.Fatal("frame preparation", err)
	}
	if len(paths) != 4 {
		t.Fatalf("got %d requests", len(paths))
	}
	for _, want := range []string{"/first", "/second", "/frame", "/third"} {
		if got := <-paths; got != want {
			t.Fatalf("request %s, want %s", got, want)
		}
	}
}

func TestDataFrameVerticalFloats(t *testing.T) {
	p := preparedFrames(t, `<style>body{margin:0}iframe{display:block;border:0;width:100px;height:50px}
 @media(min-width:300px){iframe{height:100px}}</style>
 <iframe src="data:text/html,%3C!doctype html%3E<body style='margin:0'><div style='writing-mode:vertical-rl;width:100px'><div style='float:left;width:100px;height:50px;background:green'></div><div style='float:left;width:100px;height:50px;background:blue'></div></div><a href='https://example.invalid/'>link</a>"></iframe>`)
	for _, w := range []int{200, 400, 200} {
		list, err := p.Layout(w)
		if err != nil {
			t.Fatal(err)
		}
		var green, blue bool
		for _, cmd := range list.Commands {
			if cmd.Colour == (color.RGBA{G: 128, A: 255}) && cmd.Bounds == image.Rect(0, 0, 100, 50) {
				green = true
			}
			if cmd.Colour == (color.RGBA{B: 255, A: 255}) && cmd.Bounds == image.Rect(0, 50, 100, 100) {
				blue = true
			}
		}
		if !green || blue != (w == 400) {
			t.Errorf("viewport %d green %t blue %t", w, green, blue)
		}
	}
}

func TestDataFrameIsolation(t *testing.T) {
	p := preparedFrames(t, `<iframe src="data:text/html,<a href='https://example.invalid/link'>inside</a>"></iframe>
 <iframe srcdoc="preferred" src="data:text/html,ignored"></iframe>
 <iframe src="data:text/plain,plain"></iframe>`)
	list, err := p.Layout(1000)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, cmd := range list.Commands {
		seen[cmd.Text] = true
	}
	if len(list.Links) != 0 || !seen["inside"] || !seen["preferred"] || seen["ignored"] || seen["plain"] {
		t.Fatalf("links %v, text %v", list.Links, seen)
	}
}

func TestChallengeFrameDisplay(t *testing.T) {
	u, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<iframe src="https://challenges.cloudflare.com/verify"></iframe><iframe src="https://other.example.org/"></iframe>`), u)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New()
	var requests int
	c.WrapTransport = func(kind string, _ http.RoundTripper) http.RoundTripper {
		return frameTransport(func(req *http.Request) (*http.Response, error) {
			requests++
			if kind != "Frame" || req.URL.Host != "challenges.cloudflare.com" {
				t.Errorf("unexpected request %s %s", kind, req.URL)
			}
			body := `<a href="/continue">verify</a><img src="https://example.org/private">`
			return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
		})
	}
	prepared, err := Prepare(t.Context(), c, &p)
	if err != nil {
		t.Fatal(err)
	}
	list, err := prepared.Layout(800)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, command := range list.Commands {
		seen = seen || command.Text == "verify"
	}
	if !seen || len(list.Links) != 0 || requests != 1 {
		t.Fatalf("seen %v, links %v, requests %d", seen, list.Links, requests)
	}
}

type frameTransport func(*http.Request) (*http.Response, error)

func (f frameTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestIsolatedFrameAssets(t *testing.T) {
	page, _ := url.Parse("https://reader.example/")
	p, err := html.ParseAt([]byte(`<iframe src="https://widgets.example/slider"></iframe>`), page)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New()
	c.ChallengeHosts = []string{"widgets.example", "assets.example"}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pngData := buf.Bytes()
	got := map[string]int{}
	c.WrapTransport = func(kind string, _ http.RoundTripper) http.RoundTripper {
		return frameTransport(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
				t.Error("unexpected credentials")
			}
			key := kind + " " + req.URL.Host + req.URL.Path
			got[key]++
			var body, media string
			switch key {
			case "Frame widgets.example/slider":
				media = "text/html"
				body = `<link rel="stylesheet" href="https://assets.example/style.css"><p>hidden</p><b>shown</b><img src="https://assets.example/icon.png"><img src="https://reader.example/private">`
			case "Stylesheet assets.example/style.css":
				media = "text/css"
				body = "p {display:none}"
			case "Image assets.example/icon.png":
				media = "image/png"
				body = string(pngData)
			default:
				t.Error("unexpected request", key)
			}
			return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": {media}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
		})
	}
	prepared, err := Prepare(t.Context(), c, &p)
	if err != nil {
		t.Fatal(err)
	}
	list, err := prepared.Layout(800)
	if err != nil {
		t.Fatal(err)
	}
	visible := false
	for _, item := range list.Commands {
		if item.Text == "hidden" {
			t.Error("frame stylesheet did not apply")
		}
		visible = visible || item.Text == "shown"
	}
	if !visible || got["Image assets.example/icon.png"] != 1 || got["Stylesheet assets.example/style.css"] != 1 {
		t.Fatalf("visible=%t requests=%v", visible, got)
	}
}
