package graphics

import (
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestGeneratedMask(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 2L8 6L3 10"/></svg>`))
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	page, err := html.ParseAt([]byte(`<style>nav,div{display:flex}nav{--ink:red} :is(nav div):not(:last-child):after{content:"";width:12px;height:12px;mask-image:url(/icon.svg);background-color:var(--ink)}</style><nav><div>A</div><div>B</div></nav>`), u)
	if err != nil {
		t.Fatal(err)
	}
	l := imageLayout(t, &page)
	c, err := raster.Paint(l, l.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	icons := 0
	for _, cmd := range l.Commands {
		if cmd.Mask == nil {
			continue
		}
		icons++
		at := cmd.Bounds.Min
		on, off := c.Image.RGBAAt(at.X+7, at.Y+6), c.Image.RGBAAt(at.X+1, at.Y+6)
		if cmd.Bounds.Dx() != 12 || on.R != 255 || on.G > 128 || off != (color.RGBA{255, 255, 255, 255}) {
			t.Error("wrong mask", cmd.Bounds, on, off)
		}
	}
	if icons != 1 {
		t.Error("separator count", icons)
	}
}

func TestElementMask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/menu.svg" {
			t.Error(r.URL)
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg width="16" height="16"><path d="M0 0H8V16H0Z"/></svg>`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	page, err := html.ParseAt([]byte(`<style>
 span{display:inline-block;width:16px;height:16px}
 .menu{mask-image:url(/menu.svg);background:red}
 @supports (mask-image:none){
 .search{background-color:blue;mask-image:url('data:image/svg+xml;utf8,<svg width="16" height="16"><path fill="%23000" d="M0 0H8V16H0Z"/></svg>')}
 }
 </style><span class="menu"></span><span class="search"></span>`), u)
	if err != nil {
		t.Fatal(err)
	}
	l := imageLayout(t, &page)
	c, err := raster.Paint(l, l.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []color.RGBA{{255, 0, 0, 255}, {0, 0, 255, 255}}
	for _, cmd := range l.Commands {
		if cmd.Mask == nil {
			continue
		}
		if len(want) == 0 {
			t.Fatal("too many masks")
		}
		at := cmd.Bounds.Min
		if on, off := c.Image.RGBAAt(at.X+2, at.Y+8), c.Image.RGBAAt(at.X+12, at.Y+8); on != want[0] || off != (color.RGBA{255, 255, 255, 255}) {
			t.Error(on, off, want[0])
		}
		want = want[1:]
	}
	if len(want) != 0 {
		t.Error("masks missing", len(want))
	}
}
