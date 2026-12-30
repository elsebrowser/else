package graphics

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"golang.org/x/image/font/gofont/gomono"
)

func TestDecodedFontCache(t *testing.T) {
	var s Session
	for _, doc := range []*content.Document{{MediaType: "font/woff2", Body: raleway(t)}, {MediaType: "font/ttf", Body: gomono.TTF}} {
		s.ClearFonts()
		remaining := maxPageFontBytes
		a := s.font("a", doc, &remaining)
		cost := maxPageFontBytes - remaining
		if a == nil || cost <= 0 || s.bytes != cost {
			t.Fatal("miss", cost)
		}
		remaining = maxPageFontBytes
		if s.font("a", doc, &remaining) != a || remaining != maxPageFontBytes-cost {
			t.Fatal("incorrect cache hit or charge")
		}
		remaining = cost - 1
		if s.font("a", doc, &remaining) != nil || remaining != cost-1 {
			t.Fatal("budget bypass")
		}
		remaining = maxPageFontBytes
		if b := s.font("b", doc, &remaining); b == nil || b == a {
			t.Fatal("origin isolation")
		}
		bad := &content.Document{MediaType: doc.MediaType, Body: []byte("invalid")}
		if s.font("a", bad, &remaining) != nil || len(s.fonts) != 2 {
			t.Fatal("invalid data cached")
		}
		s.ClearFonts()
		if len(s.fonts) != 0 || s.bytes != 0 || s.font("a", doc, &remaining) == a {
			t.Fatal("clear")
		}
	}
}

func TestDecodedFontEviction(t *testing.T) {
	for _, size := range []int{len(gomono.TTF), maxCachedFontBytes / 2} {
		var s Session
		doc := &content.Document{MediaType: "font/ttf", Body: append(bytes.Clone(gomono.TTF), make([]byte, size-len(gomono.TTF))...)}
		capacity := min(maxCachedFonts, maxCachedFontBytes/size)
		for i := range capacity {
			remaining := maxPageFontBytes
			if s.font(fmt.Sprint(i), doc, &remaining) == nil {
				t.Fatal("decode failed")
			}
		}
		remaining := maxPageFontBytes
		first := s.fonts[0].face
		if s.font("0", doc, &remaining) != first {
			t.Fatal("cache miss")
		}
		if s.font("extra", doc, &remaining) == nil || len(s.fonts) != capacity || s.bytes != capacity*size {
			t.Fatal("limit", len(s.fonts), s.bytes)
		}
		for _, v := range s.fonts {
			if v.origin == "1" {
				t.Fatal("oldest entry retained")
			}
		}
		if s.fonts[capacity-2].face != first {
			t.Fatal("recent entry lost")
		}
	}
}

func BenchmarkDecodedWOFF2(b *testing.B) {
	doc := &content.Document{MediaType: "font/woff2", Body: raleway(b)}
	for _, name := range []string{"cold", "reuse"} {
		b.Run(name, func(b *testing.B) {
			var s Session
			remaining := maxPageFontBytes
			if s.font("page", doc, &remaining) == nil {
				b.Fatal("invalid fixture")
			}
			b.ReportAllocs()
			for b.Loop() {
				if name == "cold" {
					s.ClearFonts()
				}
				remaining = maxPageFontBytes
				if s.font("page", doc, &remaining) == nil {
					b.Fatal("decode failed")
				}
			}
		})
	}
}

type fontLoader struct{ remoteImages }

func (r fontLoader) Load(_ context.Context, u *url.URL, kind resource.ResourceKind) *content.Document {
	if kind == resource.Font {
		return r.remoteImages[u.Path]
	}
	return nil
}

func TestWarmFonts(t *testing.T) {
	second, err := os.ReadFile("testdata/context.woff2")
	if err != nil {
		t.Fatal(err)
	}
	first := raleway(t)
	r := fontLoader{remoteImages{
		"/one":   {MediaType: "font/woff2", Body: first},
		"/alias": {MediaType: "font/woff2", Body: bytes.Clone(first)},
		"/two":   {MediaType: "font/woff2", Body: second},
	}}
	var batch resourceBatch
	for _, path := range []string{"/one", "/alias", "/two"} {
		batch = append(batch, task{kind: resource.Font, u: &url.URL{Path: path}})
	}
	s := new(Session)
	b := decodeBudget{origin: "page", fonts: maxPageFontBytes, session: s}
	b.warmFonts(t.Context(), r, batch)
	if len(s.fonts) != 2 || b.fonts != maxPageFontBytes || s.bytes != s.fonts[0].size+s.fonts[1].size {
		t.Fatal("wrong cache contents or premature charge")
	}
	a, z := s.fonts[0], s.fonts[1]
	small := a.size - 1
	if s.font(b.origin, r.remoteImages["/one"], &small) != nil || small != a.size-1 {
		t.Fatal("warm entry bypassed the page limit")
	}
	if s.font(b.origin, r.remoteImages["/alias"], &b.fonts) != a.face || s.font(b.origin, r.remoteImages["/two"], &b.fonts) != z.face || b.fonts != maxPageFontBytes-s.bytes {
		t.Fatal("cached faces or charges out of order")
	}
	s.ClearFonts()
	b.fonts = 1
	b.warmFonts(t.Context(), r, batch)
	if len(s.fonts) > 0 {
		t.Fatal("over-budget font decoded")
	}
	b.fonts = maxPageFontBytes
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.warmFonts(ctx, r, batch)
	if len(s.fonts) > 0 {
		t.Fatal("cancelled batch decoded")
	}
}

func TestWarmFontFallback(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	p, err := html.ParseAt([]byte(`<style>
	@font-face{font-family:Test;src:url(/first);font-weight:300 400}
	@font-face{font-family:Test;src:url(/broken),url(/fallback)}
	p{font-family:Test}</style><p>Sample</p>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	r := fontLoader{remoteImages{
		"/first":    {MediaType: "font/woff2", Body: raleway(t)},
		"/broken":   {MediaType: "font/woff2", Body: []byte("broken")},
		"/fallback": {MediaType: "font/ttf", Body: gomono.TTF},
	}}
	var s Session
	page, _, err := s.PrepareRemote(t.Context(), r, &p, Display{Width: 800, Density: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	faces := page.Fonts[style.FontKey{Family: "test"}]
	if len(faces) != 2 || len(faces[0].Font.Axes) == 0 || len(faces[1].Font.Axes) != 0 {
		t.Fatal("fallback or CSS order lost")
	}
	for n, c := range page.Styles {
		if n.Data == "p" {
			if c.Web != faces[1].Font {
				t.Fatal("later rule did not win")
			}
			return
		}
	}
	t.Fatal("missing paragraph")
}
