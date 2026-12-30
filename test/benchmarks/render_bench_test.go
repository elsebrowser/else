package benchmarks

import (
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/test/internal/fixture"
)

type renderFixture struct{ name, css, path string }

var renderFixtures = []renderFixture{
	{"article", "", "/"},
	{"sticky", "header,nav{position:sticky;top:0}nav{top:42px}", "/"},
	{"moving", "header,nav{position:sticky;top:0}nav{top:42px;margin-top:960px}", "/"},
	{"fixed", "body{background:linear-gradient(#fff,#cde) fixed}", "/"},
	{"mdn", "", "/en-US/docs/Web/CSS/Reference/Properties/float"},
	{"goblog", "", "/blog/slices-intro"},
}

func (tc renderFixture) serve(t testing.TB) string {
	const article = `<!doctype html><style>
 body{margin:0;background:white;font:18px sans-serif}
 header,nav{height:42px;padding-left:20px;background:#dce9f5}
 section{margin:16px;padding:16px;border-radius:8px;box-shadow:1px 2px 4px #0003}
 `
	const content = `</style><header>Documentation</header><nav>On this page</nav>`
	const paragraph = `<section><b>Rendering a long article</b><p>Each section includes a <a href="/more">link</a> and text across several lines to exercise the glyph cache, tile boundaries and translucent shadows.</p></section>`
	root := filepath.Join(fixture.Dir(t, "sites"), tc.name)
	files := http.FileServer(http.Dir(root))
	page := article + tc.css + content + strings.Repeat(paragraph, 55)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hide ReadFrom, as some sandboxes block the sendfile call it makes.
		w = struct{ http.ResponseWriter }{w}
		if r.URL.Path != tc.path {
			files.ServeHTTP(w, r)
			return
		}
		if tc.path != "/" {
			http.ServeFile(w, r, root+"/index.html")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + tc.path
}

// Keep network, HTML parsing and asset preparation outside the timed loops.
func BenchmarkRender(b *testing.B) {
	for _, tc := range renderFixtures {
		b.Run(tc.name, func(b *testing.B) {
			const width, height = 960, 613
			c := client.New()
			session := session.New(c)
			if err := session.Open(b.Context(), tc.serve(b)); err != nil {
				b.Fatal(err)
			}
			p, err := graphics.PrepareWidth(b.Context(), c, session.Page(), width)
			if err != nil {
				b.Fatal(err)
			}
			p.StickyLayers = true
			list, err := p.LayoutViewport(width, height, 1)
			if err != nil {
				b.Fatal(err)
			}
			if list.Bounds.Dy() < height+2400 || (tc.name == "fixed" || tc.name == "sticky" || tc.name == "moving") && !list.ScrollDependent {
				b.Fatal("incomplete fixture", list.Bounds)
			}
			b.Run("fullCascade", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					style.ComputeViewport(p.Page.DOM, p.Sheets, width, height, nil, p.Fonts)
				}
			})
			b.Run("cascade", func(b *testing.B) {
				prepared := *p
				prepared.ViewportHeight = height
				b.ReportAllocs()
				for b.Loop() {
					prepared.ComputeStyles(width)
				}
			})
			// A changed viewport includes a fresh cascade. Measure repeated
			// layout separately with the matching styles already prepared.
			b.Run("restyleAndLayout", func(b *testing.B) {
				for b.Loop() {
					if _, err := p.LayoutViewport(width, height, 1); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("layout", func(b *testing.B) {
				prepared := *p
				prepared.EnsureViewport(width, height)
				for b.Loop() {
					if _, err := prepared.LayoutViewport(width, height, 1); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("firstPaint", func(b *testing.B) {
				viewport := image.Rect(0, 0, width, height)
				for b.Loop() {
					if _, err := raster.Paint(list, viewport, 1); err != nil {
						b.Fatal(err)
					}
					if list.Fixed != nil {
						if _, err := raster.Paint(list.Fixed, viewport, 1); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
		})
	}
}
