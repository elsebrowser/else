package sites

import (
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/test/internal/fixture"

	"golang.org/x/net/html"
)

// Each capture is a separate loopback origin. The resource loader rejects
// external URLs, including absolute references in the original stylesheets.
func TestRendersDeveloperSites(t *testing.T) {
	for _, site := range []struct {
		name, path, link string
		sheets           int
	}{
		{"mdn", "/en-US/docs/Web/CSS/Reference/Properties/float", "/en-US/docs/Web/CSS/Reference/Properties/clear", 18},
		{"rustdoc", "/book/ch01-02-hello-world.html", "/book/ch20-05-macros.html", 11},
		{"rust", "/", "/what/cli", 4},
		{"goblog", "/blog/slices-intro", "/doc/go_spec.html", 1},
		{"sqlite", "/", "/cli.html", 1},
		{"python", "/3/", "/3/tutorial/index.html", 4},
		{"zig", "/learn/", "/learn/build-system/", 3},
	} {
		t.Run(site.name, func(t *testing.T) {
			root := filepath.Join(fixture.Dir(t, "sites"), site.name)
			files := http.FileServer(http.Dir(root))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Hide ReadFrom, as some sandboxes block the sendfile call it makes.
				w = struct{ http.ResponseWriter }{w}
				if r.URL.Path == site.path && !strings.HasSuffix(site.path, "/") {
					http.ServeFile(w, r, filepath.Join(root, "index.html"))
					return
				}
				files.ServeHTTP(w, r)
			}))
			defer server.Close()
			c := client.New()
			c.OnResponse = func(resp *http.Response) {
				if resp.Request.URL.Host != server.Listener.Addr().String() {
					t.Errorf("unexpected fixture origin %s", resp.Request.URL.Host)
				}
				// The captures leave out optional web fonts and the icons that MDN's shadow roots use as masks.
				if resp.StatusCode == http.StatusNotFound && (strings.HasSuffix(resp.Request.URL.Path, ".woff2") || strings.HasSuffix(resp.Request.URL.Path, ".woff") || strings.HasPrefix(resp.Request.URL.Path, "/static/ssr/")) {
					return
				}
				if resp.StatusCode != http.StatusOK {
					t.Error(resp.Status, resp.Request.URL.Path)
				}
			}
			b := session.New(c)
			if err := b.Open(t.Context(), server.URL+site.path); err != nil {
				t.Fatal(err)
			}
			for _, width := range []int{390, 1280} {
				t.Run(fmt.Sprint(width), func(t *testing.T) {
					p, err := graphics.PrepareWidth(t.Context(), c, b.Page(), width)
					if err != nil {
						t.Fatal(err)
					}
					l, err := p.Layout(width)
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("sheets=%d images=%d backgrounds=%d links=%d size=%v", len(p.Sheets), len(p.Images), len(p.Backgrounds), len(l.Links), l.Bounds)
					if len(p.Sheets) != site.sheets || l.Bounds.Dx() != width || l.Bounds.Dy() < 300 {
						t.Error("incomplete page")
					}
					switch site.name {
					case "mdn":
						var heading, side image.Rectangle
						separators := 0
						for _, cmd := range l.Commands {
							if cmd.Text == "property" && heading.Empty() {
								heading = cmd.Bounds
							}
							if cmd.Text == "Modules" && side.Empty() {
								side = cmd.Bounds
							}
							if cmd.Node != nil && cmd.Node.Data == "::after" && len(cmd.Mask) == 1 && cmd.Mask[0].Content.Image != nil && cmd.Bounds.Min.Y < 195 {
								separators++
							}
						}
						// Narrow pages show only the last two breadcrumbs.
						if heading.Empty() || width == 390 && separators != 1 || width == 1280 && separators < 4 || width == 1280 && (side.Empty() || side.Max.X >= heading.Min.X || side.Min.Y > 480) {
							t.Errorf("MDN layout header %v sidebar %v separators %d", heading, side, separators)
						}
						for _, link := range l.Links {
							if link.URL.Path == "/en-US/docs/Web/CSS/Guides/Anchor_positioning/Try_options_hiding" {
								t.Error("collapsed sidebar exposes a hidden link")
							}
						}
					case "rustdoc":
						var heading, listing bool
						for _, cmd := range l.Commands {
							if cmd.Text == "World!" && cmd.Style.Bold && cmd.Colour == (color.RGBA{A: 255}) {
								heading = true
							}
							if strings.HasPrefix(cmd.Text, "    println!") && cmd.Style.Mono && cmd.Style.Size == 14 && cmd.Bounds.Overlaps(l.Bounds) {
								listing = true
							}
						}
						if !heading || !listing {
							t.Errorf("Rust Book black heading %t, indented 14px listing %t", heading, listing)
						}
					case "rust":
						var performance, reliability image.Rectangle
						for _, cmd := range l.Commands {
							switch cmd.Text {
							case "Performance":
								performance = cmd.Bounds
							case "Reliability":
								reliability = cmd.Bounds
							}
						}
						if performance.Empty() || reliability.Empty() || (width == 390 && reliability.Min.Y <= performance.Max.Y) || (width == 1280 && (reliability.Min.Y != performance.Min.Y || reliability.Min.X <= performance.Max.X)) {
							t.Errorf("unexpected Rust feature layout %v %v", performance, reliability)
						}
					case "goblog":
						if width == 390 {
							var id, limit int
							for _, cmd := range l.Commands {
								if cmd.Scroller != nil && cmd.Node.Data == "pre" {
									id, limit = cmd.Scroller.ID, cmd.Scroller.Max.X
									break
								}
							}
							if limit == 0 {
								t.Fatal("expected overflowing mobile code sample")
							}
							p.Scrolled = map[int]image.Point{id: {X: limit}}
							scrolled, err := p.Layout(width)
							if err != nil {
								t.Fatal(err)
							}
							moved := false
							for _, cmd := range scrolled.Commands {
								if cmd.Scroller != nil && cmd.Scroller.ID == id && cmd.Scroller.Offset.X == limit {
									moved = true
								}
							}
							if !moved {
								t.Error("could not scroll code to the right edge")
							}
						}
						diagrams := 0
						for _, ref := range p.Page.Images {
							if !strings.HasPrefix(ref.Src, "slices-intro/") {
								continue
							}
							for _, cmd := range l.Commands {
								if cmd.Node == ref.Node && cmd.Image != nil && !cmd.Bounds.Empty() && cmd.Bounds.In(l.Bounds) {
									diagrams++
									break
								}
							}
						}
						if diagrams != 5 {
							t.Errorf("got %d visible slice diagrams, want 5", diagrams)
						}
					case "sqlite":
						var home, search, sidebar, article image.Rectangle
						for _, cmd := range l.Commands {
							switch cmd.Text {
							case "Common":
								sidebar = cmd.Bounds
							case "C-language", "C-":
								article = cmd.Bounds
							case "Home":
								home = cmd.Bounds
							case "Search":
								if search.Empty() {
									search = cmd.Bounds
								}
							}
						}
						if width == 1280 && (sidebar.Min.X < width/2 || article.Empty() || article.Max.X > sidebar.Min.X || article.Min.Y > sidebar.Max.Y) {
							t.Errorf("expected article %v next to sidebar %v", article, sidebar)
						}
						if len(p.Images) != 1 || home.Empty() || search.Empty() || home.Min.Y != search.Min.Y || search.Min.X < width*2/3 {
							t.Errorf("SQLite logo or menu layout missing, Home %v Search %v", home, search)
						}
					case "python":
						if len(p.Images) < 2 {
							t.Error("missing Python logo or header icon")
						}
						if width == 1280 {
							var theme, auto int
							for _, cmd := range l.Commands {
								if cmd.Text == "Theme" {
									theme = cmd.Dot.Y.Round()
								}
								if cmd.Text == "Auto" {
									auto = cmd.Dot.Y.Round()
									break
								}
							}
							if theme == 0 || theme != auto {
								t.Errorf("theme label and selector baselines differ, %d and %d", theme, auto)
							}
						}
					case "zig":
						logo, menu := false, false
						var back, home int
						for _, cmd := range l.Commands {
							if cmd.Text == "Back" {
								back = cmd.Dot.Y.Round()
							}
							if cmd.Text == "Home" {
								home = cmd.Dot.Y.Round()
							}
							if cmd.Image != nil && cmd.Node != nil && cmd.Node.Data == "svg" && cmd.Bounds.Min.X > width*3/4 && cmd.Bounds.Max.X <= width && cmd.Bounds.Min.Y < 160 {
								menu = true
							}
							if cmd.Image != nil && cmd.ImageSize == image.Pt(257, 90) {
								logo = true
							}
						}
						if back == 0 || back != home {
							t.Errorf("Back to Home split across lines, %d and %d", back, home)
						}
						if menu != (width == 390) {
							t.Error("unexpected mobile menu visibility or placement")
						}
						if !logo {
							t.Error("missing or incorrectly sized Zig wordmark")
						}
					}
					hit := false
					for _, a := range l.Links {
						if a.URL.Path != site.link {
							continue
						}
						pt := a.Bounds.Min.Add(a.Bounds.Size().Div(2))
						if h := l.HitTest(pt); pt.In(l.Bounds) && h != nil && h.URL.Path == site.link {
							hit = true
						}
					}
					if !hit {
						t.Error("missing or obscured link", site.link)
					}
					frame, err := raster.Paint(l, l.Bounds, 1)
					if err != nil {
						t.Fatal(err)
					}
					if !frame.Image.Opaque() {
						t.Error("transparent document")
					}
					if *fixture.WriteRenders {
						fixture.Save(t, fmt.Sprintf("%s-%d.png", site.name, width), frame)
					}
				})
			}
			if site.name == "rustdoc" || site.name == "mdn" {
				t.Run("frame", func(t *testing.T) {
					setFrameExample(t, b.Page().DOM, site.name)
					widths := []int{1280}
					if site.name == "mdn" {
						widths = []int{390, 1280}
					}
					for _, width := range widths {
						p, err := graphics.PrepareWidth(t.Context(), c, b.Page(), width)
						if err != nil {
							t.Fatal(err)
						}
						if len(p.Frames) != 1 {
							t.Fatalf("got %d frames", len(p.Frames))
						}
						list, err := p.Layout(width)
						if err != nil {
							t.Fatal(err)
						}
						var visible bool
						for _, cmd := range list.Commands {
							if p.Frames[cmd.Node] != nil && cmd.Clip != nil && cmd.Bounds.Overlaps(cmd.Clip.Intersect(list.Bounds)) && (cmd.Text == "Lorem" || cmd.Text == "Installation") {
								visible = true
								t.Logf("frame %s %v", cmd.Text, *cmd.Clip)
							}
						}
						if !visible {
							t.Errorf("no visible frame at %d", width)
						}
						if site.name == "rustdoc" {
							found := false
							for _, a := range list.Links {
								if a.URL.Path == "/book/ch01-01-installation.html" && a.Bounds.In(list.Bounds) && list.HitTest(a.Bounds.Min) != nil {
									found = true
								}
							}
							if !found {
								t.Error("no chapter link")
							}
						}
						if *fixture.WriteRenders {
							canvas, err := raster.Paint(list, list.Bounds, 1)
							if err != nil {
								t.Fatal(err)
							}
							fixture.Save(t, fmt.Sprintf("%s-frame-%d.png", site.name, width), canvas)
						}
					}
				})
			}

		})
	}
}

// Simulate the open sidebar and the populated live sample independently
// of the untouched static captures. No site-specific behaviour in layout.
func setFrameExample(t *testing.T, root *html.Node, site string) {
	t.Helper()
	var markup, css string
	for n := range root.Descendants() {
		id, _ := state.Attr(n, "id")
		if site == "rustdoc" && id == "mdbook-sidebar-toggle-anchor" {
			n.Attr = append(n.Attr, html.Attribute{Key: "checked"})
			return
		}
		class, _ := state.Attr(n, "class")
		if site == "mdn" && n.Data == "pre" && strings.Contains(class, "live-sample---how_floated_elements_are_positioned") {
			var text strings.Builder
			for child := range n.Descendants() {
				if child.Type == html.TextNode {
					text.WriteString(child.Data)
				}
			}
			if strings.Contains(class, "brush: html") {
				markup = text.String()
			} else if strings.Contains(class, "brush: css") {
				css = text.String()
			}
		}
		if site == "mdn" && id == "frame_how_floated_elements_are_positioned" && markup != "" && css != "" {
			n.Attr = append(n.Attr, html.Attribute{Key: "srcdoc", Val: "<style>" + css + "</style>" + markup})
			return
		}
	}
	t.Fatal("missing frame example")
}
