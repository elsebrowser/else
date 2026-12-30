package graphics

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"

	"golang.org/x/image/font/gofont/gomono"
)

func TestProgressiveFont(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "font/ttf")
		if r.URL.Path == "/broken" {
			io.WriteString(w, "invalid")
			return
		}
		w.Write(gomono.TTF)
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	for _, path := range []string{"/face", "/broken"} {
		base := hits.Load()
		p, err := html.ParseAt([]byte(`<style>@font-face{font-family:Test;src:url(`+path+`);font-display:block}p{font:24px Test,go;font-family:Test,go;font-size:24px}</style><p>Visible text</p>`), origin)
		if err != nil {
			t.Fatal(err)
		}
		d := Display{Width: 390, Height: 613, Density: 2, OnDemand: true}
		prep, finish, updates, err := PrepareStaged(t.Context(), client.New(), &p, d, true)
		if err != nil {
			t.Fatal(err)
		}
		defer updates.CloseIdle()
		if finish == nil || hits.Load() != base {
			t.Fatalf("font blocked preview, hits %d", hits.Load())
		}
		hasWeb := func() bool {
			l, err := prep.LayoutViewport(d.Width, d.Height, 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range l.Commands {
				if c.Text != "" {
					return c.Style.Web != nil
				}
			}
			t.Fatal("no visible text")
			return false
		}
		if hasWeb() {
			t.Fatal("missing fallback")
		}
		want := path == "/face"
		if finish(t.Context()) != want || hasWeb() != want || hits.Load() != base+1 {
			t.Fatal("incorrect font swap", path)
		}
	}
}
