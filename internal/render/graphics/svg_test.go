package graphics

import (
	"context"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/render/svg"
)

func TestInlineSVGBudget(t *testing.T) {
	var svg svgBuffer
	if n, err := svg.Write(make([]byte, content.MaxSVGBytes)); err != nil || n != content.MaxSVGBytes {
		t.Fatal(n, err)
	}
	if n, err := svg.Write([]byte("x")); err == nil || n != 0 || svg.data.Len() != content.MaxSVGBytes {
		t.Fatal("inline SVG exceeded budget")
	}
}

func TestSVGResource(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg viewBox="0 0 50 30"><path d="M0 0 C10 30 40 30 50 0 Z" fill="blue"/></svg>`))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<a href="/"><img src="/icon.svg" width="100"></a>`), u)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := Prepare(context.Background(), client.New(), &p)
	if err != nil {
		t.Fatal(err)
	}
	l, err := prepared.Layout(320)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Links) != 1 || l.Links[0].Bounds.Size() != image.Pt(100, 60) || l.Commands[1].Image == nil {
		t.Fatal(l)
	}
}

// Reduced from the go.dev logo cards. CSS overrides the HTML dimensions,
// and the limits can change after the same prepared page is resized.
func TestSVGLogoSizing(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		var size string
		switch r.URL.Path {
		case "/square":
			size = `viewBox="0 0 48.1 48"`
		case "/medium":
			size = `viewBox="0 0 68.6 48"`
		case "/wide":
			size = `viewBox="0 0 134 48"`
		case "/fractional":
			size = `viewBox="0 0 108.2 48"`
		case "/fixed":
			size = `width="56" height="49" viewBox="0 0 56 49"`
		default:
			t.Error(r.URL.Path)
			return
		}
		w.Write([]byte(`<svg ` + size + `><rect width="48" height="48" fill="red"/></svg>`))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, err := html.ParseAt([]byte(`<style>
 body{margin:0}
 a{display:flex;flex-direction:column;width:180px;height:96px}
 img{margin:auto;max-width:150px;max-height:64px;width:auto;height:auto}
 @media (max-width:608px){a{width:96px}img{max-width:100%;max-height:32px}}
 </style>
 <a href="/a"><img width="30%" height="48" src="/square"></a>
 <a href="/b"><img width="30%" height="48" src="/medium"></a>
 <a href="/c"><img width="30%" height="48" src="/wide"></a>
 <a href="/d"><img width="30%" height="48" src="/fractional"></a>
 <a href="/e"><img width="30%" height="48" src="/fixed"></a>`), u)
	if err != nil {
		t.Fatal(err)
	}
	prep, err := PrepareWidth(t.Context(), client.New(), &p, 390)
	if err != nil {
		t.Fatal(err)
	}
	desktop := []image.Point{{64, 64}, {91, 64}, {150, 54}, {144, 64}, {56, 49}}
	for _, tc := range []struct {
		width int
		sizes []image.Point
	}{
		{390, []image.Point{{32, 32}, {46, 32}, {89, 32}, {72, 32}, {37, 32}}},
		{1280, desktop}, {1385, desktop},
	} {
		list, err := prep.Layout(tc.width)
		if err != nil {
			t.Fatal(err)
		}
		var sizes []image.Point
		for _, cmd := range list.Commands {
			if cmd.Image != nil {
				sizes = append(sizes, cmd.Bounds.Size())
			}
		}
		if len(sizes) != len(tc.sizes) {
			t.Fatal(sizes)
		}
		for i, want := range tc.sizes {
			// Edges are rounded by themselves, so a width can be one off.
			if got := sizes[i]; got.Y != want.Y || got.X < want.X-1 || got.X > want.X+1 {
				t.Errorf("width %d logo %d: %v want %v", tc.width, i, got, want)
			}
		}
	}
	if requests.Load() != 5 {
		t.Errorf("got %d requests after resize", requests.Load())
	}
}

func TestInlineSVGCurrentColor(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<style>body{margin:0;color:#123456;font-size:20px}svg{width:2em;height:2em}</style>
	<svg viewBox="0 0 20 20"><g fill="currentColor"><rect width="10" height="20"/><rect x="10" width="10" height="20" color="red" fill="currentColor"/></g></svg>`), u)
	if err != nil {
		t.Fatal(err)
	}
	l := imageLayout(t, &page)
	if len(l.Commands) != 2 || l.Commands[1].Image == nil || l.Commands[1].Bounds.Size() != image.Pt(40, 40) {
		t.Fatalf("expected one 40px icon, got %d commands", len(l.Commands))
	}
	img := l.Commands[1].Image
	for x, want := range map[int]color.RGBA{5: {0x12, 0x34, 0x56, 255}, 15: {255, 0, 0, 255}} {
		if got := img.At(x*img.Bounds().Dx()/20, 10); got != want {
			t.Errorf("x=%d got %v want %v", x, got, want)
		}
	}
}

func TestInlineSVGCustomPaint(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<style>nav{--ink:#123456;--icon:var(--ink)}svg{width:120px}</style>
 <nav><svg viewBox="0 0 30 10" fill="var(--icon)">
 <path d="M0 0H10V10H0Z"/>
 <rect x="10" width="10" height="10" fill="var(--missing,red)"/>
 <path d="M25 0V10" fill="none" stroke="var(--ink)" stroke-width="2"/>
 <defs><linearGradient id="g"><stop stop-color="var(--ink)"/><stop offset="1" style="stop-color:var(--ink)"/></linearGradient></defs>
 <rect x="16" width="4" height="10" fill="url(#g)"/>
 </svg></nav>`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Images) != 1 {
		t.Fatalf("got %d inline images", len(p.Images))
	}
	for _, img := range p.Images {
		ink := color.RGBA{0x12, 0x34, 0x56, 255}
		for x, want := range map[int]color.RGBA{20: ink, 60: {255, 0, 0, 255}, 72: ink, 100: ink} {
			if got := img.At(x, 20); got != want {
				t.Errorf("x=%d got %v want %v", x, got, want)
			}
		}
	}
}

func TestInlineSVGViewportWithoutViewBox(t *testing.T) {
	for _, tc := range []struct {
		attr string
		size int
	}{
		{"", 20}, {`viewBox="0 0 20 20"`, 100},
	} {
		page, err := html.ParseAt([]byte(`<style>body{margin:0}svg{width:100px;height:100px}</style>
 <svg width="20" height="20" `+tc.attr+`><rect width="20" height="20" fill="red"/></svg>`), nil)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Prepare(t.Context(), client.New(), &page)
		if err != nil {
			t.Fatal(err)
		}
		list, err := p.Layout(300)
		if err != nil {
			t.Fatal(err)
		}
		c, err := raster.Paint(list, image.Rect(0, 0, 110, 100), 1)
		if err != nil {
			t.Fatal(err)
		}
		// The drawing has its own size unless a viewBox scales it to the box.
		for x := 5; x < 110; x += 10 {
			if red := c.Image.RGBAAt(x, x*99/110).G == 0; red != (x < tc.size) {
				t.Errorf("%s: at %d, red is %v", tc.attr, x, red)
			}
		}
		if list.Bounds.Dy() < 100 {
			t.Fatal(tc.attr, list.Bounds)
		}
	}
}

func TestHostFill(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>svg{color:red} g{fill:currentColor} .blue{fill:blue}</style><svg width="20" height="10"><g><rect width="10" height="10"/><rect class="blue" fill="green" x="10" width="10" height="10"/></g></svg>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep, err := Prepare(t.Context(), client.New(), &p)
	if err != nil || len(prep.Images) != 1 {
		t.Fatal(err)
	}
	for _, im := range prep.Images {
		r, _, _, _ := im.At(5, 5).RGBA()
		_, _, b, _ := im.At(15, 5).RGBA()
		if r != 65535 || b != 65535 {
			t.Fatal(r, b)
		}
	}
}

func TestInlineSVGGroupOpacityAndStroke(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<style>.top{opacity:0}.line{stroke:currentColor}svg{color:blue;width:100px}</style><svg viewBox="0 0 100 20"><rect width="100" height="20" fill="red"/><g class="top"><rect width="100" height="20" fill="green"/></g><path class="line" d="M50 0V20" stroke-width="4"/></svg>`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Images) != 1 {
		t.Fatal("missing SVG")
	}
	for _, img := range p.Images {
		if img.At(20, 10) != (color.RGBA{255, 0, 0, 255}) || img.At(50, 10) != (color.RGBA{0, 0, 255, 255}) {
			t.Fatal(img.At(20, 10), img.At(50, 10))
		}
	}
}

// A shape repeated by use keeps the page styles of its original.
func TestReusedSVGStyles(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<style>body{margin:0}rect:nth-of-type(1){fill:#010203}rect:nth-of-type(2){fill:#040506}circle{fill:#070809}</style>
	<svg width="60" height="20"><defs><g id="p"><rect width="20" height="20"/><rect x="20" width="20" height="20"/></g></defs><use href="#p"/><circle cx="50" cy="10" r="10"/></svg>`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Images) != 1 {
		t.Fatal("expected one image")
	}
	for _, img := range p.Images {
		for x, want := range map[int]uint8{10: 1, 30: 4, 50: 7} {
			if got := color.RGBAModel.Convert(img.At(x, 10)).(color.RGBA); got.R != want {
				t.Errorf("colour at %d is %v, want red %d", x, got, want)
			}
		}
	}
}

func TestScriptSVGDimensions(t *testing.T) {
	base, _ := url.Parse("https://example.invalid/")
	for attrs, ratio := range map[string]float64{"": 0, `viewBox="0 0 100 10"`: 10} {
		src := "data:image/svg+xml," + url.PathEscape(`<svg xmlns="http://www.w3.org/2000/svg" `+attrs+`><rect width="100%" height="100%"/></svg>`)
		size, got, fluid := ImageDimensions(t.Context(), nil, base, src)
		if size.X == 0 || !fluid || got != ratio {
			t.Errorf("SVG %s: size %v, ratio %v, fluid %v", attrs, size, got, fluid)
		}
	}
}

func TestLocalSVGMask(t *testing.T) {
	u, _ := url.Parse("https://example.test/")
	page, err := html.ParseAt([]byte(`<style>
 div{width:20px;height:10px;background:red;mask-image:url(#half)}
 #half{mask-type:alpha}
 </style><div></div><div style="width:40px"></div>
 <svg height="0"><mask id="half" maskContentUnits="objectBoundingBox">
 <rect width="50%" height="1" fill="black"/></mask></svg>`), u)
	if err != nil {
		t.Fatal(err)
	}
	l := imageLayout(t, &page)
	c, err := raster.Paint(l, l.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, cmd := range l.Commands {
		if cmd.Mask == nil {
			continue
		}
		count++
		x, y := cmd.Bounds.Min.X+cmd.Bounds.Dx()/2, cmd.Bounds.Min.Y+5
		on, off := c.Image.RGBAAt(x-2, y), c.Image.RGBAAt(x+2, y)
		if on != (color.RGBA{R: 255, A: 255}) || off != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("mask %v: got %v and %v", cmd.Bounds, on, off)
		}
	}
	if count != 2 {
		t.Fatalf("got %d masks", count)
	}
}

func TestInlineSVGMixedMask(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<style>
 .icon {mask-image:url(#right),url('data:image/svg+xml;utf8,<svg width="4" height="10"><rect width="4" height="10"/></svg>');mask-repeat:no-repeat}
 </style>
 <svg height="0"><mask id="right"><rect x="16" width="4" height="10" fill="white"/></mask></svg>
 <svg width="20" height="10"><rect class="icon" width="20" height="10" fill="red"/></svg>`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	for _, img := range p.Images {
		if img.Bounds().Size() != image.Pt(20, 10) {
			continue
		}
		for x, want := range map[int]uint32{2: 255, 10: 0, 18: 255} {
			_, _, _, a := img.At(x, 5).RGBA()
			if a>>8 != want {
				t.Errorf("alpha at %d = %d, want %d", x, a>>8, want)
			}
		}
		return
	}
	t.Fatal("missing masked SVG")
}

func TestInlineSVGInvalidMaskLayers(t *testing.T) {
	u, _ := url.Parse("https://example.invalid/")
	page, err := html.ParseAt([]byte(`<style>
 rect{width:10px;height:10px;fill:red;mask-image:url("invalid://missing")}
 .left{x:-5px}
 .right{x:10px;mask-image:url("invalid://one"),url("invalid://two")}
 </style><svg width="20" height="10"><rect class="left"/><rect class="right"/></svg>`), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Images) != 1 {
		t.Fatal("missing SVG")
	}
	for _, img := range p.Images {
		for x, want := range map[int]uint32{2: 255, 7: 0, 15: 0} {
			_, _, _, a := img.At(x, 5).RGBA()
			if a>>8 != want {
				t.Errorf("alpha at %d = %d, want %d", x, a>>8, want)
			}
		}
	}
}

// A mask in contents that are skipped hides what uses it.
func TestSkippedSVGMask(t *testing.T) {
	u, _ := url.Parse("https://example.test/")
	page, err := html.ParseAt([]byte(`<!doctype html><style>body{margin:0}
 #box{width:20px;height:20px;background:red;mask-image:url(#all)}
 #skip{content-visibility:hidden}
 </style><div id="box"></div>
 <div id="skip"><svg height="0"><mask id="all"><rect width="100" height="100" fill="white"/></mask></svg></div>`), u)
	if err != nil {
		t.Fatal(err)
	}
	l := imageLayout(t, &page)
	c, err := raster.Paint(l, l.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Image.RGBAAt(10, 10); got != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("the box shows as %v", got)
	}
}

// A picture shows the HTML in it among its shapes, at any size, but not what
// that HTML would load.
func TestHTMLInSVGImage(t *testing.T) {
	budget := 1 << 22
	img := svg.DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50" viewBox="0 0 200 100">
 <style>.a{height:50%;background:#00f}</style><script>x</script>
 <rect x="100" width="100" height="100" fill="#f00"/>
 <foreignObject width="50%" height="100"><div xmlns="http://www.w3.org/1999/xhtml" style="height:100px"><div class="a"/><img src="https://example.test/a.png"/></div></foreignObject></svg>`), &budget, budget)
	drawing, ok := img.(*svg.Scalable)
	if !ok || drawing.Bounds().Size() != image.Pt(100, 50) {
		t.Fatalf("got %v", img)
	}
	for by, pic := range map[int]*image.RGBA{1: drawing.RGBA, 3: drawing.AtSize(image.Pt(300, 150))} {
		for at, want := range map[image.Point]color.RGBA{{25, 10}: {B: 255, A: 255}, {25, 45}: {}, {75, 25}: {R: 255, A: 255}} {
			if got := pic.RGBAAt(at.X*by, at.Y*by); got != want {
				t.Errorf("by %d, %v is %v, want %v", by, at, got, want)
			}
		}
	}
	// One inside another is left out, however deep they go.
	inner := `<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><foreignObject width="9" height="9"/></svg>`
	outer := `<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><foreignObject width="9" height="9"><img xmlns="http://www.w3.org/1999/xhtml" src="data:image/svg+xml,` + url.PathEscape(inner) + `"/></foreignObject></svg>`
	if svg.DecodeImage([]byte(outer), &budget, budget) == nil {
		t.Error("the outer picture is not drawn")
	}
}

// What an element of another SVG calls the current colour is its own.
func TestSharedPatternColour(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>body{margin:0}svg{display:block}.a{color:#00f}</style><svg width="20" height="20" color="red"><rect width="10" height="20" fill="url(#p)"/><g class="a"><rect x="10" width="10" height="20" fill="currentColor"/></g></svg><div style="color:#0f0"><svg width="0" height="0"><pattern id="p" width="1" height="1"><rect width="20" height="20" fill="currentColor"/></pattern></svg></div>`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	l, err := p.Layout(100)
	if err != nil {
		t.Fatal(err)
	}
	c, err := raster.Paint(l, l.Bounds, 1)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := c.Image.RGBAAt(5, 5), c.Image.RGBAAt(15, 5); a != (color.RGBA{G: 255, A: 255}) || b != (color.RGBA{B: 255, A: 255}) {
		t.Errorf("got %v and %v", a, b)
	}
}

// A picture shows its text where an inline drawing would, at any size and in
// the colours that suit the page, but not that of a picture inside it.
func TestTextInSVGImage(t *testing.T) {
	budget := 1 << 24
	const text = `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="40"><style>text{fill:#f00}@media (prefers-color-scheme:dark){text{fill:#0f0}}</style><rect width="10" height="40" fill="#00f"/><text x="50" y="30" font-size="30">HH</text></svg>`
	v := svg.DecodeImage([]byte(text), &budget, budget).(*svg.Scalable)
	// inked gives the bounds of what is a colour, in the units of the picture.
	inked := func(img *image.RGBA, by int, want color.RGBA) (out image.Rectangle) {
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				if img.RGBAAt(x, y) == want {
					out = out.Union(image.Rect(x/by, y/by, x/by+1, y/by+1))
				}
			}
		}
		return out
	}
	red, green, blue := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}
	for by, img := range map[int]*image.RGBA{1: v.RGBA, 2: v.AtSize(image.Pt(200, 80)), 4: v.AtSize(image.Pt(400, 160))} {
		if at := inked(img, by, red); at.Min.X < 50 || at.Min.X > 55 || at.Max.X < 80 || at.Max.Y < 29 || at.Max.Y > 31 || at.Min.Y < 5 || at.Min.Y > 13 {
			t.Errorf("by %d the text is at %v", by, at)
		}
		if at := inked(img, by, blue); at != image.Rect(0, 0, 10, 40) {
			t.Errorf("by %d the shape is at %v", by, at)
		}
	}
	dark := v.Draw(svg.Drawing{Pixels: image.Pt(100, 40), Dark: true})
	if inked(dark, 1, green).Empty() || !inked(dark, 1, red).Empty() || dark.RGBAAt(20, 5).A != 0 {
		t.Error("the dark picture has the wrong colours")
	}
	outer := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="40"><text y="9">x</text><foreignObject width="100" height="40"><img xmlns="http://www.w3.org/1999/xhtml" src="data:image/svg+xml,` + url.PathEscape(text) + `"/></foreignObject></svg>`
	img := svg.DecodeImage([]byte(outer), &budget, budget).(*svg.Scalable).RGBA
	if inked(img, 1, blue).Empty() || !inked(img, 1, red).Empty() {
		t.Error("the picture inside another should have only its shapes")
	}
}
