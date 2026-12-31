package graphics

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/webfont"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Both fixtures have 500-unit advances at 1000 units/em. Their GSUB calt
// rule (sub a b' by wide) doubles the advance of b after a.
func TestIgnoreContextualSubstitution(t *testing.T) {
	for _, ext := range []string{"ttf", "woff2"} {
		t.Run(ext, func(t *testing.T) {
			data, err := os.ReadFile("testdata/context." + ext)
			if err != nil {
				t.Fatal(err)
			}
			remaining := maxPageFontBytes
			web := webfont.Parse(&content.Document{MediaType: "font/" + ext, Body: data}, &remaining)
			if web == nil {
				t.Fatal("font containing GSUB rejected")
			}
			faces := typography.Faces{}
			defer faces.Close()
			style := typography.Style{Size: 20, Web: web}
			text, width := faces.Measure(style, "ab")
			if text != "ab" || width != fixed.I(20) {
				t.Fatalf("measured %q at %v, want ab at 20px", text, width)
			}
			// Painting the run must match painting each glyph independently.
			face := faces.Face(style)
			run, separate := raster.New(32, 20), raster.New(32, 20)
			run.Text(0, 16, text, face, color.Black)
			separate.Text(0, 16, "a", face, color.Black)
			separate.Text(10, 16, "b", face, color.Black)
			if !bytes.Equal(run.Image.Pix, separate.Image.Pix) {
				t.Fatal("context changed the painted glyphs")
			}
		})
	}
}

func TestPageFontBudget(t *testing.T) {
	woff := content.Document{MediaType: "font/woff2", Body: raleway(t)}
	mono := content.Document{MediaType: "font/ttf", Body: gomono.TTF}
	remaining := maxPageFontBytes
	if webfont.Parse(&woff, &remaining) == nil || remaining >= maxPageFontBytes {
		t.Fatal("WOFF2 not charged")
	}
	remaining = len(mono.Body)
	if webfont.Parse(&mono, &remaining) == nil || remaining != 0 {
		t.Fatal("font at limit rejected")
	}
	if webfont.Parse(&woff, &remaining) != nil || webfont.Parse(&mono, &remaining) != nil || remaining != 0 {
		t.Fatal("page font budget exceeded")
	}
}

// Both sources declare a TrueType font. Only real font data should supply
// a face, whether the sheet embeds it or the server provides it.
func TestFontSourceTypes(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		body []byte
		want bool
	}{
		{"TrueType", gomono.TTF, true},
		{"JavaScript", []byte("const value = 1;"), false},
		{"PNG", picture.Bytes(), false},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"><rect width="3" height="2"/></svg>`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fetched atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fetched.Store(true)
				w.Header().Set("Content-Type", "font/ttf")
				w.Write(tc.body)
			}))
			defer srv.Close()
			u, _ := url.Parse(srv.URL)
			for _, src := range []string{"/face.ttf", "data:font/ttf;base64," + base64.StdEncoding.EncodeToString(tc.body)} {
				fetched.Store(false)
				doc, err := html.ParseAt([]byte(`<style>@font-face{font-family:Example;src:url(`+src+`)}body{font:20px Example,sans-serif}</style>Test`), u)
				if err != nil {
					t.Fatal(err)
				}
				page, err := PrepareWidth(t.Context(), client.New(), &doc, 400)
				if err != nil {
					t.Fatal(err)
				}
				network := src == "/face.ttf"
				if fetched.Load() != network {
					t.Fatalf("network source %t, fetched %t", network, fetched.Load())
				}
				var found bool
				for key, faces := range page.Fonts {
					if key.Family == "example" && len(faces) > 0 {
						found = true
					}
				}
				if found != tc.want {
					t.Errorf("network source %t: author face %t, want %t", network, found, tc.want)
				}
			}
		})
	}
}

func TestTrustedFontsOnly(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(gomono.TTF)
	}))
	defer server.Close()
	data := "data:font/ttf;base64," + base64.StdEncoding.EncodeToString(gomono.TTF)
	for _, tc := range []struct {
		page, src         string
		trusted, wantFace bool
	}{
		{server.URL, data, false, true},
		{server.URL, data, true, false},
		{"else:settings", data, false, false},
		{"else:settings", data, true, false},
		{server.URL, "/web.ttf", true, false},
		{server.URL, "/web.ttf", false, true},
	} {
		u, _ := url.Parse(tc.page)
		doc, err := html.ParseAt([]byte(`<link rel=preload as=font crossorigin href="/web.ttf"><style>@font-face{font-family:Example;src:url(`+tc.src+`)}body{font:20px Example,sans-serif}</style>iiii`), u)
		if err != nil {
			t.Fatal(err)
		}
		c := client.New()
		c.TrustedFontsOnly = tc.trusted
		p, err := PrepareWidth(t.Context(), c, &doc, 400)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for key, faces := range p.Fonts {
			if key.Family == "example" && len(faces) > 0 {
				found = true
			}
		}
		if found != tc.wantFace {
			t.Errorf("%s trusted=%v: author face=%v, want %v", tc.page, tc.trusted, found, tc.wantFace)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("got %d requests, want only the ordinary page request", hits.Load())
	}
}

func TestWebFont(t *testing.T) {
	oversized := raleway(t)
	binary.BigEndian.PutUint32(oversized[16:], uint32(webfont.MaxDecodedBytes+1))
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/css":
			http.Redirect(w, r, "/assets/main.css", 302)
		case "/assets/main.css":
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, `@font-face{font-family:"Field Mono";src:url(skip.eot) format("embedded-opentype"),url(large.woff2),url(bad.ttf),url("Face.ttf") format("truetype")}
 @font-face{font-family:Unused;src:url(unused.ttf)}
 body{font:20px/1.5 "Field Mono",sans-serif}`)
		case "/assets/large.woff2":
			w.Header().Set("Content-Type", "font/woff2")
			w.Write(oversized)
		case "/assets/bad.ttf":
			w.Header().Set("Content-Type", "font/ttf")
			io.WriteString(w, "broken")
		case "/assets/Face.ttf":
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(gomono.TTF)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<link rel="stylesheet" href="/css"><a href="/next">iiiiii</a>`), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := Prepare(context.Background(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{800, 390} {
		l, err := ready.Layout(w)
		if err != nil {
			t.Fatal(err)
		}
		if len(ready.Fonts[style.FontKey{Family: "field mono"}]) != 1 || len(ready.Fonts[style.FontKey{Family: "unused"}]) != 0 || len(l.Links) != 1 || l.Links[0].Bounds.Dx() < 65 {
			t.Fatal(ready.Fonts, l.Links)
		}
		a, err := raster.Paint(l, l.Bounds, 2)
		if err != nil {
			t.Fatal(err)
		}
		for j := range l.Commands {
			if f := l.Commands[j].Style; f != nil {
				s := *f
				s.Web = nil
				l.Commands[j].Style = &s
			}
		}
		b, err := raster.Paint(l, l.Bounds, 2)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(a.Image.Pix, b.Image.Pix) {
			t.Fatal("paint ignored web face")
		}
	}
	if hits.Load() != 5 {
		t.Fatal(hits.Load())
	}
}

func TestVariableWOFF2(t *testing.T) {
	data := raleway(t)
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/face.woff2" || !strings.Contains(r.Header.Get("Accept"), "font/woff2") {
			t.Errorf("unexpected font request: %s %v", r.URL.Path, r.Header)
		}
		w.Header().Set("Content-Type", "font/woff2")
		w.Write(data)
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<style>
 @font-face{font-family:"RemoteRaleway";font-weight:300 700;src:url("/face.woff2") format("woff2"),url(fallback.ttf)}
 body{margin:0;font:30px/1.5 RemoteRaleway,sans-serif}
 div{font-weight:300}
 </style><div>Hamburg</div><div style="font-weight:550">Hamburg</div><div style="font-weight:900">Hamburg</div><div style='font-variation-settings:"wght" 700'>Hamburg</div>`), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := Prepare(context.Background(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{390, 1280} {
		l, err := ready.Layout(width)
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Commands) != 5 {
			t.Fatal(len(l.Commands))
		}
		for i, want := range []int{300, 550, 700, 300} {
			s := l.Commands[i+1].Style
			if s.Web == nil || s.WebWeight != want {
				t.Fatalf("run %d: %+v", i, s)
			}
		}
		if l.Commands[1].Bounds.Dx() == l.Commands[3].Bounds.Dx() {
			t.Error("weight did not affect advances")
		}
		for _, scale := range []int{1, 2} {
			var rows [][]byte
			for _, cmd := range l.Commands[1:] {
				region := cmd.Bounds
				region.Max.X = width
				canvas, err := raster.Paint(l, region, scale)
				if err != nil {
					t.Fatal(err)
				}
				rows = append(rows, canvas.Image.Pix)
			}
			if bytes.Equal(rows[0], rows[1]) || bytes.Equal(rows[1], rows[2]) || !bytes.Equal(rows[2], rows[3]) {
				t.Fatal("weight or explicit wght override ignored", scale)
			}
		}
	}
	if hits.Load() != 1 {
		t.Fatal(hits.Load())
	}
}

// The Mac's fonts put underlines where Chrome does: whole pixels below the
// baseline for text-underline-position under and from-font.
func TestUnderlinePositions(t *testing.T) {
	load := func(name string) *typography.WebFont {
		switch name {
		case "system-ui":
			return typography.SystemFont(name, false)
		case "Helvetica", "Menlo":
			for _, face := range (style.FontKey{Family: strings.ToLower(name)}).SystemFace() {
				if face.Min == 400 {
					return face.Font
				}
			}
			return nil
		}
		data, err := os.ReadFile("/System/Library/Fonts/Supplemental/" + name + ".ttf")
		if err != nil {
			return nil
		}
		f, err := opentype.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		return typography.NewStaticFont(f, data, 0)
	}
	for _, tc := range []struct {
		font            string
		size            float64
		under, fromFont int
	}{
		{"Arial", 14, 4, 1}, {"Arial", 16, 4, 2}, {"Arial", 20, 5, 2}, {"Arial", 30, 7, 3},
		{"Georgia", 14, 4, 1}, {"Georgia", 16, 4, 1}, {"Georgia", 20, 5, 2}, {"Georgia", 30, 7, 3},
		{"Verdana", 24, 6, 2}, {"Menlo", 24, 6, 2}, {"Helvetica", 24, 5, 2}, {"system-ui", 24, 5, 4},
	} {
		web := load(tc.font)
		if web == nil {
			t.Skip(tc.font, "is not installed")
		}
		s, f := typography.Style{Web: web, Size: tc.size}, typography.Faces{}
		below, _ := f.UnderlinePosition(s)
		if under, fromFont := int(math.Floor(f.EmDescent(s)))+1, int(math.Round(below)); under != tc.under || fromFont != tc.fromFont {
			t.Errorf("%s at %vpx: under %d and from-font %d, want %d and %d", tc.font, tc.size, under, fromFont, tc.under, tc.fromFont)
		}
	}
}

func TestUsedWeightsBeforeSubstitutes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/regular.ttf" && r.URL.Path != "/symbols.ttf" {
			t.Errorf("unused weight requested %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(gomono.TTF)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	var markup strings.Builder
	markup.WriteString("<style>")
	for _, weight := range []string{"100", "200", "300", "500", "600", "700", "800", "900", "400"} {
		name := weight
		if weight == "400" {
			name = "regular"
		}
		markup.WriteString("@font-face{font-family:BodyFace;font-weight:" + weight + ";src:url(/" + name + ".ttf)}")
	}
	markup.WriteString(`@font-face{font-family:Symbols;src:url(/symbols.ttf)}html{font-family:go}body{font-family:BodyFace,go}span{font-family:Symbols,go}</style>Text<span>Icon</span>`)
	p, err := html.ParseAt([]byte(markup.String()), u)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := Prepare(t.Context(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	if len(ready.Fonts) != 2 {
		t.Fatal(ready.Fonts)
	}
}

func TestFallbackDownloadsByCSSWeight(t *testing.T) {
	for _, broken := range []bool{false, true} {
		var light, bold, heavy, unused atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/300":
				light.Add(1)
			case "/700":
				bold.Add(1)
			case "/900":
				heavy.Add(1)
				if broken {
					http.NotFound(w, r)
					return
				}
			default:
				unused.Add(1)
			}
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(gomono.TTF)
		}))
		origin, _ := url.Parse(srv.URL)
		page, err := html.ParseAt([]byte(`<style>
		@font-face{font-family:X;src:url(/300);font-weight:300}
		@font-face{font-family:X;src:url(/700);font-weight:700}
		@font-face{font-family:X;src:url(/900);font-weight:900}
		@font-face{font-family:Y;src:url(/unused)}
		body{font-family:X;font-weight:800}</style>Text`), origin)
		if err != nil {
			t.Fatal(err)
		}
		prep, err := Prepare(t.Context(), client.New(), &page)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if light.Load() != 0 || heavy.Load() != 1 || (bold.Load() == 1) != broken || unused.Load() != 0 {
			t.Fatalf("broken %v: light %d bold %d heavy %d unused %d", broken, light.Load(), bold.Load(), heavy.Load(), unused.Load())
		}
		for n, c := range prep.Styles {
			if n.Data == "body" && (c.Web == nil || c.WebWeight != map[bool]int{false: 900, true: 700}[broken]) {
				t.Fatal(c.WebWeight)
			}
		}
	}
}

// A weight split by unicode-range needs all of its files when it stands in
// for one that the page lacks.
func TestFallbackLoadsEveryRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/far" {
			t.Error("requested a weight further away")
		}
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(gomono.TTF)
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	page, err := html.ParseAt([]byte(`<style>
	@font-face{font-family:X;src:url(/extended);font-weight:400;unicode-range:U+100-24F}
	@font-face{font-family:X;src:url(/latin);font-weight:400;unicode-range:U+0-FF}
	@font-face{font-family:X;src:url(/far);font-weight:300;unicode-range:U+0-FF}
	body{font-family:X;font-weight:500}</style>Text`), origin)
	if err != nil {
		t.Fatal(err)
	}
	prep, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range prep.Styles {
		if n.Data == "body" && (c.Web == nil || c.WebWeight != 400) {
			t.Fatalf("font %v weight %d", c.Web, c.WebWeight)
		}
	}
}

func TestRejectBogusFonts(t *testing.T) {
	be := binary.BigEndian
	parse := func(media string, data []byte) bool {
		remaining := maxPageFontBytes
		return webfont.Parse(&content.Document{MediaType: media, Body: data}, &remaining) != nil
	}
	edit := func(data []byte, change func([]byte)) []byte {
		data = bytes.Clone(data)
		change(data)
		return data
	}
	// Find a table record in a raw font's directory.
	record := func(data []byte, tag string) []byte {
		for i := range int(be.Uint16(data[4:])) {
			if r := data[12+16*i:]; string(r[:4]) == tag {
				return r
			}
		}
		t.Fatalf("no %s table", tag)
		return nil
	}
	if !parse("font/ttf", gomono.TTF) {
		t.Fatal("valid font rejected")
	}
	raw := map[string][]byte{
		"empty":           nil,
		"signature only":  gomono.TTF[:4],
		"directory only":  gomono.TTF[:12+16*int(be.Uint16(gomono.TTF[4:]))],
		"truncated":       gomono.TTF[:len(gomono.TTF)/2],
		"not a font":      bytes.Repeat([]byte("<html>"), 100),
		"collection":      edit(gomono.TTF, func(d []byte) { copy(d, "ttcf") }),
		"no tables":       edit(gomono.TTF, func(d []byte) { be.PutUint16(d[4:], 0) }),
		"table past end":  edit(gomono.TTF, func(d []byte) { be.PutUint32(record(d, "glyf")[12:], uint32(len(d))) }),
		"table in header": edit(gomono.TTF, func(d []byte) { be.PutUint32(record(d, "glyf")[8:], 4) }),
		"repeated table":  edit(gomono.TTF, func(d []byte) { copy(record(d, "prep"), "glyf") }),
		"missing cmap":    edit(gomono.TTF, func(d []byte) { copy(record(d, "cmap"), "xxxx") }),
		"bad head magic":  edit(gomono.TTF, func(d []byte) { be.PutUint32(d[be.Uint32(record(d, "head")[8:])+12:], 0) }),
		"zero em":         edit(gomono.TTF, func(d []byte) { be.PutUint16(d[be.Uint32(record(d, "head")[8:])+18:], 0) }),
		"no glyphs":       edit(gomono.TTF, func(d []byte) { be.PutUint16(d[be.Uint32(record(d, "maxp")[8:])+4:], 0) }),
	}
	for name, data := range raw {
		if parse("font/ttf", data) {
			t.Errorf("accepted raw font: %s", name)
		}
	}
	woff := raleway(t)
	if !parse("font/woff2", woff) {
		t.Fatal("valid WOFF2 rejected")
	}
	compressed := map[string][]byte{
		"truncated":     woff[:len(woff)-8],
		"trailing data": append(bytes.Clone(woff), 0, 0, 0, 0),
		"wrong length":  edit(woff, func(d []byte) { be.PutUint32(d[8:], uint32(len(d)+4)) }),
		"stray private": edit(woff, func(d []byte) { be.PutUint32(d[40:], 64) }),
		"corrupt data":  edit(woff, func(d []byte) { clear(d[len(d)/2 : len(d)/2+64]) }),
		"raw as WOFF2":  gomono.TTF,
	}
	for name, data := range compressed {
		if parse("font/woff2", data) {
			t.Errorf("accepted WOFF2 font: %s", name)
		}
	}
}

// The font of a ::first-line is loaded even when nothing else on the page asks
// for its style, from an upright face if there is no italic one.
func TestFirstLineFontLoads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(gomono.TTF)
	}))
	defer srv.Close()
	origin, _ := url.Parse(srv.URL)
	page, err := html.ParseAt([]byte(`<style>
		@font-face{font-family:X;src:url(/x)}
		@font-face{font-family:Y;src:url(/y)}
		p{font-family:X}p::first-line{font-style:italic}
		div::first-line{font-family:Y}</style><p>a<br>b</p><div>a<br>b</div>`), origin)
	if err != nil {
		t.Fatal(err)
	}
	prep, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for n, c := range prep.Styles {
		if n.Data == "p" || n.Data == "div" {
			seen++
			if c.FirstLine == nil || c.FirstLine.Web == nil || c.FirstLine.Web.System {
				t.Errorf("the first line of the %s has no web font", n.Data)
			}
		}
	}
	if seen != 2 {
		t.Errorf("saw %d blocks", seen)
	}
}

func TestPreferBundledInter(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	for _, weight := range []string{"400", "500"} {
		p, err := html.ParseAt([]byte(`<style>
			@font-face{font-family:Inter;src:url(/face);font-weight:`+weight+`;font-display:swap}
			p{font-family:Missing,"InTeR",sans-serif;font-weight:400}
			</style><p>Hamburg</p>`), origin)
		if err != nil {
			t.Fatal(err)
		}
		r := fontLoader{remoteImages{"/face": {MediaType: "font/ttf", Body: gomono.TTF}}}
		var session Session
		page, finish, err := session.prepare(t.Context(), r, &p, Display{Width: 800, Density: 1}, true, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		face := func() *typography.WebFont {
			for node, c := range page.Styles {
				if node.Data == "p" {
					return c.Web
				}
			}
			return nil
		}
		initial := face()
		if initial == nil || len(initial.Axes) == 0 {
			t.Fatal("missing bundled Inter", weight)
		}
		if finish != nil {
			finish(t.Context())
		}
		if face() != initial {
			t.Errorf("download replaced bundled Inter at %s", weight)
		}
	}
}

func TestBundledFontRequests(t *testing.T) {
	for _, tc := range []struct {
		style, text string
		want        int32
	}{
		{"normal", "Hamburg", 0},
		{"normal", "Привет", 0},
		{"italic", "Hamburg", 0},
		{"italic", "Привет", 0},
		{"oblique", "Hamburg", 1},
	} {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(gomono.TTF)
		}))
		origin, _ := url.Parse(server.URL)
		p, err := html.ParseAt([]byte(`<link rel=preload as=font href="/face" crossorigin>
		<style>@font-face{font-family:Inter;src:url(/face);font-style:`+tc.style+`;}
		body{font-family:Inter;font-style:`+tc.style+`}</style>`+tc.text), origin)
		if err != nil {
			t.Fatal(err)
		}
		_, finish, updates, err := PrepareStaged(t.Context(), client.New(), &p, Display{Width: 390, Height: 844, Density: 1}, true)
		if err != nil {
			t.Fatal(err)
		}
		if finish != nil {
			finish(t.Context())
		}
		updates.CloseIdle()
		server.Close()
		if hits.Load() != tc.want {
			t.Errorf("%s %s: %d requests", tc.style, tc.text, hits.Load())
		}
	}
}

func TestBundledFaceAliases(t *testing.T) {
	for _, tc := range []struct {
		family, src, kind string
		weight            int
		remote            bool
	}{
		{"Source Code Pro", "url(/face)", "italic", 400, false},
		{"SourceCodePro", "url(/face)", "normal", 500, false},
		{"Source Sans 3", "url(/face)", "normal", 200, false},
		{"Source Sans Pro", "url(/face)", "normal", 600, false},
		{"Source Sans Pro Web", "url(/face)", "italic", 700, false},
		{"SourceSansProRegular", "url(/face)", "normal", 400, false},
		{"SourceSansProBold", "url(/face)", "normal", 700, false},
		{"SourceSansProItalic", "url(/face)", "italic", 400, false},
		{"InterVariable", "url(/face)", "italic", 600, false},
		{"Oswald", "url(/face)", "normal", 200, false},
		{"Oswald", "url(/face)", "normal", 700, false},
		{"Bebas Neue", "url(/face)", "normal", 400, false},
		{"Abril Fatface", "url(/face)", "normal", 400, false},
		{"Roboto", "url(/face)", "normal", 400, false},
		{"Roboto", "url(/face)", "italic", 900, false},
		{"Lora", "url(/face)", "italic", 600, false},
		{"LibreBaskerville", "url(/face)", "normal", 700, false},
		{"Libre Baskerville", "url(/face)", "italic", 400, false},
		{"Open Sans", "url(/face)", "normal", 400, false},
		{"OpenSans", "url(/face)", "italic", 600, false},
		{"Open Sans Web", "url(/face)", "normal", 700, false},
		{"Brand", `local("Open Sans"),url(/face)`, "normal", 400, false},
		{"Brand", `local("OpenSans-Bold")`, "normal", 700, false},
		{"Brand", `local("Missing"), local("Open Sans"), url(/face)`, "italic", 600, false},
		{"Brand", `url(/face), local("Open Sans")`, "normal", 400, true},
		{"Open Sans", "url(/face)", "normal", 900, true},
		{"Open Sans Condensed", "url(/face)", "normal", 400, true},
		{"plexMono", "url(/face)", "normal", 400, true},
	} {
		t.Run(tc.family+" "+tc.kind, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "font/ttf")
				w.Write(gomono.TTF)
			}))
			defer server.Close()
			u, _ := url.Parse(server.URL)
			p, err := html.ParseAt([]byte(fmt.Sprintf(`<link rel=preload as=font href=/face crossorigin>
   <style>@font-face{font-family:"%[1]s";src:%[2]s;font-style:%[3]s;font-weight:%[4]d}
   p{font-family:"%[1]s";font-style:%[3]s;font-weight:%[4]d}</style><p>Hello 日本語</p>`, tc.family, tc.src, tc.kind, tc.weight)), u)
			if err != nil {
				t.Fatal(err)
			}
			page, err := Prepare(t.Context(), client.New(), &p)
			if err != nil {
				t.Fatal(err)
			}
			if (hits.Load() != 0) != tc.remote {
				t.Fatal("requests", hits.Load(), tc)
			}
			if tc.remote {
				return
			}
			family := strings.ToLower(tc.family)
			switch family {
			case "sourcecodepro":
				family = "source code pro"
			case "source sans pro", "source sans pro web", "sourcesansproregular", "sourcesansprobold", "sourcesansproitalic":
				family = "source sans 3"
			case "intervariable":
				family = "inter"
			case "librebaskerville":
				family = "libre baskerville"
			case "opensans", "open sans web", "brand":
				family = "open sans"
			}
			expected := (style.FontKey{Family: family, Italic: tc.kind == "italic"}).Bundled()[0]
			for n, c := range page.Styles {
				if n.Data == "p" {
					if c.Web != expected.Font || c.Slant || c.WebWeight != tc.weight {
						t.Fatal("wrong face or weight", c.WebWeight, c.Slant, tc)
					}
					return
				}
			}
			t.Fatal("missing paragraph")
		})
	}
}

func TestHelveticaNeueAlias(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(gomono.TTF)
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	p, err := html.ParseAt([]byte(`<style>@font-face{font-family:HelveticaNeue;src:url(/face)}p{font-family:HelveticaNeue}</style><p>Hello</p>`), u)
	if err != nil {
		t.Fatal(err)
	}
	page, err := Prepare(t.Context(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	for _, face := range (style.FontKey{Family: "helvetica neue"}).SystemFace() {
		if face.Min != 400 {
			continue
		}
		for _, got := range page.Fonts[style.FontKey{Family: "helveticaneue"}] {
			if got.Author() && got.Font == face.Font && hits.Load() == 0 {
				return
			}
		}
		t.Fatal("installed regular face not selected", hits.Load())
	}
	if hits.Load() != 1 {
		t.Fatal("missing download for unavailable family", hits.Load())
	}
}
