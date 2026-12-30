package graphics_test

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/gomono"

	browsing "github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/typography"
)

func stagedPage(t *testing.T, session *graphics.Session, address string, width int) (*layout.Prepared, graphics.Finish, *graphics.PageResources) {
	t.Helper()
	c := client.New()
	b := browsing.New(c)
	if err := b.Open(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	p, finish, updates, err := session.PrepareStaged(t.Context(), c, b.Page(), graphics.Display{Width: width, Density: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(updates.CloseIdle)
	return p, finish, updates
}

func TestLateResources(t *testing.T) {
	for _, kind := range []string{"font", "image", "missing"} {
		t.Run(kind, func(t *testing.T) {
			var pages, assets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/" {
					pages.Add(1)
					w.Header().Set("Content-Type", "text/html")
					if kind == "font" {
						io.WriteString(w, `<style>@font-face{font-family:Late;src:url('/asset');font-display:swap} p{font-family:Late}</style><p>iiiiiiiiiiiiii</p>`)
					} else {
						io.WriteString(w, `<img src="/asset" loading="lazy"><p>Caption</p>`)
					}
					return
				}
				assets.Add(1)
				switch kind {
				case "font":
					w.Header().Set("Content-Type", "font/ttf")
					w.Write(gomono.TTF)
				case "image":
					w.Header().Set("Content-Type", "image/svg+xml")
					io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="110" height="220"><rect width="110" height="220" fill="red"/></svg>`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			p, finish, _ := stagedPage(t, new(graphics.Session), srv.URL, 480)
			before, err := p.Layout(480)
			if err != nil || finish == nil || assets.Load() != 0 {
				t.Fatal("first layout", err)
			}
			finish(t.Context())
			after, err := p.Layout(480)
			if err != nil || pages.Load() != 1 || assets.Load() != 1 {
				t.Fatal("resource replay", err)
			}
			if kind == "image" && before.Bounds == after.Bounds {
				t.Fatal("unchanged image geometry")
			}
			if kind == "font" && before.Commands[1].Bounds == after.Commands[1].Bounds {
				t.Fatal("unchanged font metrics")
			}
		})
	}
}

func TestStagedConnections(t *testing.T) {
	for _, action := range []string{"finish", "abandon"} {
		t.Run(action, func(t *testing.T) {
			sockets := make(chan string, 3)
			closed := make(chan string, 6)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					io.WriteString(w, `<img src="/first"><img loading="lazy" src="/later">`)
				case "/next":
					w.Header().Set("Content-Type", "text/html")
					io.WriteString(w, "<p>Next</p>")
				default:
					sockets <- r.RemoteAddr
					w.Header().Set("Content-Type", "image/svg+xml")
					io.WriteString(w, `<svg width="10" height="10"/>`)
				}
			}))
			srv.Config.ConnState = func(c net.Conn, s http.ConnState) {
				if s == http.StateClosed {
					closed <- c.RemoteAddr().String()
				}
			}
			srv.Start()
			defer srv.Close()
			_, finish, updates := stagedPage(t, new(graphics.Session), srv.URL, 390)
			if finish == nil || len(sockets) != 1 {
				t.Fatal("first stage")
			}
			first := <-sockets
			if action == "finish" {
				finish(t.Context())
				if len(sockets) != 1 || <-sockets != first {
					t.Fatal("second stage did not reuse connection")
				}
			} else {
				updates.CloseIdle()
			}
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			for {
				select {
				case addr := <-closed:
					if addr == first {
						return
					}
				case <-timer.C:
					t.Fatal("idle image connection remained open")
				}
			}
		})
	}
}

func TestDecodedFontsAcrossNavigations(t *testing.T) {
	data, err := os.ReadFile("testdata/raleway-latin.woff2")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/face" {
			w.Header().Set("Cache-Control", "no-cache")
			if hits.Add(1) == 3 {
				w.Header().Set("Content-Type", "font/ttf")
				w.Write(gomono.TTF)
				return
			}
			w.Header().Set("Content-Type", "font/woff2")
			w.Write(data)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>@font-face{font-family:Example;src:url(/face);font-weight:300 700}p{font-family:Example;font-weight:500}</style><p>Visible text</p>`)
	}))
	defer srv.Close()
	session := new(graphics.Session)

	render := func(i int) (*typography.WebFont, []byte) {
		t.Helper()
		p, finish, _ := stagedPage(t, session, srv.URL+"/"+strconv.Itoa(i), 390)
		if finish != nil {
			finish(t.Context())
		}
		list, err := p.Layout(390)
		if err != nil {
			t.Fatal(err)
		}
		var face *typography.WebFont
		for _, cmd := range list.Commands {
			if cmd.Style != nil && cmd.Style.Web != nil {
				face = cmd.Style.Web
				break
			}
		}
		if face == nil {
			t.Fatal("missing web font")
		}
		canvas, err := raster.Paint(list, list.Bounds, 1)
		if err != nil {
			t.Fatal(err)
		}
		return face, canvas.Image.Pix
	}
	a, pixels := render(1)
	b, again := render(2)
	if a != b || !bytes.Equal(pixels, again) {
		t.Fatal("repeat navigation did not reuse font or changed pixels")
	}
	if c, _ := render(3); c == a || c.Source == nil {
		t.Fatal("changed response reused old face")
	}
	session.ClearFonts()
	if d, _ := render(4); d == a || hits.Load() != 4 {
		t.Fatal("clear cache or request validation failed", hits.Load())
	}
}
