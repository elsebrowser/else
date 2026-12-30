package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

func TestStartupStylesAfterManyScripts(t *testing.T) {
	var wire bytes.Buffer
	l := remoteLoader{serial: 1, pipe: rendererpipe.Pipe{In: &wire, Out: &wire}}
	var queue []resource.Transfer
	for i := range rendererpipe.MaxChecks {
		u, _ := url.Parse(fmt.Sprintf("https://example.org/%d.js", i))
		queue = append(queue, resource.Transfer{Kind: resource.Module, URL: u})
	}
	sheet, _ := url.Parse("https://example.org/page.css")
	queue = append(queue, resource.Transfer{Kind: resource.Sheet, URL: sheet})
	l.Prefetch(t.Context(), queue)
	m, _, err := l.pipe.Receive(rendererpipe.MaxHeader, 0)
	if err != nil || m.Type != "startup" || len(m.Checks) != len(queue) || m.Checks[len(queue)-1] != rendererpipe.AssetKey(sheet, resource.Sheet) {
		t.Fatalf("startup batch %q with %d entries, want %d: %v", m.Type, len(m.Checks), len(queue), err)
	}
}

func TestSupervisedSiteParity(t *testing.T) {
	for _, site := range []struct{ name, path string }{
		{"mdn", "/en-US/docs/Web/CSS/Reference/Properties/float"},
		{"rustdoc", "/book/ch01-02-hello-world.html"}, {"rust", "/"},
		{"goblog", "/blog/slices-intro"}, {"sqlite", "/"}, {"python", "/3/"}, {"zig", "/learn/"},
	} {
		t.Run(site.name, func(t *testing.T) {
			root := filepath.Join("../../testdata/fixtures/sites", site.name)
			if _, err := os.Stat(root); err != nil {
				t.Skip("no " + root)
			}
			files := http.FileServer(http.Dir(root))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Hide ReadFrom, as some sandboxes block the sendfile call it makes.
				w = struct{ http.ResponseWriter }{w}
				if r.URL.Path == site.path && !strings.HasSuffix(site.path, "/") {
					http.ServeFile(w, r, filepath.Join(root, "index.html"))
					return
				}
				files.ServeHTTP(w, r)
			}))
			defer srv.Close()
			for _, width := range []int{390, 1280} {
				render := func(schedule string, peer func() (*exec.Cmd, error)) map[int64][]byte {
					t.Helper()
					var input, output bytes.Buffer
					enc := json.NewEncoder(&input)
					r := request{Type: "layout", RequestID: 1, Scheduling: schedule, Native: true, Generation: 1, URL: srv.URL + site.path, Width: width, Viewport: 480, Scale: 1}
					enc.Encode(r)
					columns := (width + 511) / 512
					for col := range columns {
						enc.Encode(request{Type: "tile", RequestID: int64(col + 2), LayoutID: 1, Column: col, Scale: 1, TileSize: 512})
					}
					r.Type, r.RequestID = "load", int64(columns+2)
					enc.Encode(r)
					if err := service.Serve(t.Context(), &input, &output, peer); err != nil {
						t.Fatal(err)
					}
					rd := bufio.NewReader(&output)
					layout, _ := readFrame(t, rd)
					if layout.Type != "layout" || layout.Scheduling != schedule {
						t.Fatalf("width %d: %+v", width, layout)
					}
					pixels := make(map[int64][]byte)
					for range columns {
						h, data := readFrame(t, rd)
						if h.Type != "tile" || len(data) == 0 || pixels[h.RequestID] != nil {
							t.Fatalf("width %d: %+v", width, h)
						}
						pixels[h.RequestID] = data
					}
					h, data := readFrame(t, rd)
					if h.Type != "rgba" || h.DocumentHeight != layout.DocumentHeight {
						t.Fatalf("width %d: %+v", width, h)
					}
					pixels[0] = data
					return pixels
				}
				baseline := render("", localPeer)
				parallel := render(ipc.ConcurrentTiles, fixturePeer)
				for id, want := range baseline {
					if !bytes.Equal(want, parallel[id]) {
						t.Errorf("width %d: pixels differ for frame %d", width, id)
					}
				}
			}
		})
	}
}

func TestSupervisedFrameParity(t *testing.T) {
	const input = `{"type":"layout","generation":1,"url":"about:welcome","requestID":1,"width":480,"scale":1,"viewport":300,"zoom":1,"fixedLayers":true,"geometry":"binary-v2"}
{"type":"tile","layoutID":1,"requestID":2,"tileSize":512,"row":0,"column":0,"scale":1}
{"type":"source","generation":1}
{"type":"dom","generation":1}
{"type":"boxes","generation":1}
{"type":"load","generation":1,"width":480,"scale":1,"viewport":300}
`
	var baseline, supervised bytes.Buffer
	if err := service.Serve(t.Context(), strings.NewReader(input), &baseline, localPeer); err != nil {
		t.Fatal(err)
	}
	scheduled := strings.Replace(input, `"type":"layout"`, `"type":"layout","scheduling":"concurrent-v1"`, 1)
	if err := service.Serve(t.Context(), strings.NewReader(scheduled), &supervised, fixturePeer); err != nil {
		t.Fatal(err)
	}
	a, b := bufio.NewReader(&baseline), bufio.NewReader(&supervised)
	for _, want := range []string{"layout", "tile", "source", "dom", "boxes", "rgba"} {
		x, p := readFrame(t, a)
		y, q := readFrame(t, b)
		if x.Type != want || y.Type != want || !bytes.Equal(p, q) || x.Width != y.Width || x.Height != y.Height || x.URL != y.URL || x.Title != y.Title {
			t.Fatalf("%s: fixture %s (%d), supervised %s (%d): %s", want, x.Type, len(p), y.Type, len(q), y.Text)
		}
	}
}

// A second layout of a page has its new width, and the whole of a block link
// is a target.
func TestSupervisedRelayout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><body style="margin:0"><a href=/next style="display:block;padding:10px">Next</a><input>`)
	}))
	defer srv.Close()
	var input, output bytes.Buffer
	r := request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL, Width: 400, Viewport: 300, Scale: 1, Zoom: 1.5, Native: true, FixedLayers: true}
	enc := json.NewEncoder(&input)
	enc.Encode(r)
	r.RequestID, r.Width = 2, 300
	enc.Encode(r)
	if err := service.Serve(t.Context(), &input, &output, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&output)
	for _, width := range []int{400, 300} {
		h, _ := readFrame(t, rd)
		if len(h.Links) != 1 || len(h.Controls) != 1 || h.Controls[0].Bounds.Empty() {
			t.Fatalf("%+v", h)
		}
		if h.Links[0].Bounds.Dx() != width {
			t.Errorf("link covers %v of %d", h.Links[0].Bounds, width)
		}
	}
}

// A picture or video can arrive as a size alone.
func TestSupervisedSize(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/large.png")
	for _, kind := range []resource.ResourceKind{resource.Image, resource.VideoSize} {
		var requests, replies bytes.Buffer
		peer := rendererpipe.Pipe{In: &requests, Out: &replies}
		l := remoteLoader{serial: 1, pipe: rendererpipe.Pipe{In: &replies, Out: &requests}}
		if err := peer.Send(rendererpipe.Message{Type: "resource", Serial: 1, URL: u.String(), Media: "image/png", Width: 9000, Height: 20}, nil); err != nil {
			t.Fatal(err)
		}
		if doc := l.Load(t.Context(), u, kind); doc == nil || doc.Size != image.Pt(9000, 20) || l.err != nil {
			t.Fatal(kind, doc, l.err)
		}
	}
}

func TestSupervisedPixelBounds(t *testing.T) {
	for _, tc := range []struct{ width, height, n int }{{1, 1, 3}, {2, 1, 8}, {0, 1, 0}, {8193, 1, 4}} {
		var replies bytes.Buffer
		peer := rendererpipe.Pipe{Out: &replies}
		u, _ := url.Parse("https://example.invalid/still")
		err := peer.Send(rendererpipe.Message{Type: "resource", Serial: 1, Media: "image/avif", URL: u.String(), Width: tc.width, Height: tc.height}, make([]byte, tc.n))
		if err != nil {
			t.Fatal(err)
		}
		l := remoteLoader{serial: 1, formats: []string{"image/avif"}, pipe: rendererpipe.Pipe{In: &replies, Out: io.Discard}}
		prev := content.NativeImages
		content.NativeImages = &l
		doc := l.LoadImage(t.Context(), u, 1)
		content.NativeImages = prev
		if doc != nil || l.err == nil {
			t.Fatalf("accepted malformed or over-budget pixels: %+v", tc)
		}
	}
}

func TestSupervisedCosmeticRules(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		var e engine
		m := rendererpipe.Message{
			URL: "https://example.org/", Media: "text/html",
			Request: &request{Width: 400, Viewport: 300, Scale: 1, Zoom: 1, DisableDomainBlocking: disabled},
		}
		if err := e.bind(m, []byte(`<div class="ad-slot">ad</div><p>story</p>`), &remoteLoader{}); err != nil {
			t.Fatal(err)
		}
		if hidden := len(e.prepared.HiddenAds); disabled && hidden != 0 || !disabled && hidden != 1 {
			t.Fatalf("blocking disabled=%v, hidden=%d", disabled, hidden)
		}
	}
}

func TestScriptPolicyDiagnostic(t *testing.T) {
	var wire bytes.Buffer
	l := remoteLoader{serial: 1, pipe: rendererpipe.Pipe{In: &wire, Out: io.Discard}}
	reply := rendererpipe.Message{Type: "resource", Serial: 1, Note: "cross-site policy (see Settings → Cross-site requests or Additional rules)"}
	if err := (&rendererpipe.Pipe{Out: &wire}).Send(reply, nil); err != nil {
		t.Fatal(err)
	}
	m := rendererpipe.Message{Request: &request{Width: 390, Scale: 1, DisableDomainBlocking: true}, Media: "text/html", URL: "https://www.reuters.com/", ScriptAgent: "test"}
	const target = "https://other.example/c.js"
	if err := new(engine).bind(m, []byte(`<script src="`+target+`"></script>`), &l); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(l.note, "Script blocked by "+reply.Note+": "+target) {
		t.Error(l.note)
	}
}
