package graphics

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"

	xhtml "golang.org/x/net/html"
)

// watched prepares a page with a clock and lays it out, 200 pixels wide.
func watched(t testing.TB, source string, motion *style.Motion) (*layout.Prepared, *paint.List) {
	t.Helper()
	page, err := html.Parse([]byte("<!DOCTYPE html><style>body{margin:0;line-height:0;min-height:100px}</style>" + source))
	if err != nil {
		t.Fatal(err)
	}
	return prepareWatched(t, &page, motion)
}

func prepareWatched(t testing.TB, page *document.Page, motion *style.Motion) (*layout.Prepared, *paint.List) {
	t.Helper()
	p, _, err := PrepareRemote(context.Background(), remoteImages{}, page, Display{Width: 200, Height: 100, Density: 1, Motion: motion}, nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.LayoutViewport(200, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	return p, list
}

func pixels(t testing.TB, list *paint.List) []byte {
	t.Helper()
	c, err := raster.Paint(list, image.Rect(0, 0, 200, 60), 1)
	if err != nil {
		t.Fatal(err)
	}
	return c.Image.Pix
}

// A frame shows the drawings of a page as preparing it at that time would.
func TestInlineSVGMoves(t *testing.T) {
	const turn = `@keyframes k{from{rotate:0deg}to{rotate:90deg}}`
	const rect = `<svg width="60" height="40"><rect id="a" x="20" width="20" height="10" fill="blue"/></svg>`
	for name, source := range map[string]string{
		"rotate":     `<style>` + turn + `#a{animation:k 1s linear}</style>` + rect,
		"scale":      `<style>@keyframes k{from{scale:1}to{scale:2}}#a{animation:k 1s linear}</style>` + rect,
		"fill":       `<style>@keyframes k{from{fill:red}to{fill:lime}}#a{animation:k 1s linear}</style>` + rect,
		"width":      `<style>@keyframes k{from{width:5px}to{width:40px}}#a{animation:k 1s linear}</style>` + rect,
		"stroke":     `<style>@keyframes k{from{stroke-width:1px}to{stroke-width:9px}}#a{stroke:red;animation:k 1s linear}</style>` + rect,
		"group":      `<style>` + turn + `g{animation:k 1s linear}</style><svg width="60" height="40"><g><rect x="20" width="20" height="10"/></g></svg>`,
		"colour":     `<style>@keyframes k{from{color:red}to{color:lime}}div{animation:k 1s linear}</style><div><svg width="60" height="40"><rect width="20" height="10" fill="currentColor"/></svg></div>`,
		"shared":     `<style>@keyframes k{from{fill:red}to{fill:lime}}#a{animation:k 1s linear}</style><svg width="60" height="40"><rect id="a" width="20" height="10"/></svg><svg width="60" height="40"><use href="#a"/></svg>`,
		"fluid":      `<style>` + turn + `#a{animation:k 1s linear}svg{width:100%;height:50px}</style><svg><rect id="a" x="50%" width="20" height="10"/></svg>`,
		"size":       `<style>@keyframes k{from{width:20px}to{width:90px}}svg{animation:k 1s linear}</style><svg height="40"><rect width="50%" height="10"/></svg><b style="display:inline-block;width:9px;height:9px;background:red"></b>`,
		"fade in":    `<style>@keyframes k{from{opacity:0}to{opacity:1}}div{animation:k 1s linear}#a{fill:lime}</style><div>` + rect + `</div>`,
		"appear":     `<style>@keyframes k{from{display:none}to{display:block}}div{animation:k 1s linear}#a{fill:lime}</style><div>` + rect + `</div>`,
		"part shown": `<style>@keyframes k{from{display:none}to{display:inline}}g{animation:k 1s linear}#a{fill:lime}</style><svg width="60" height="40"><g><rect id="a" width="20" height="10"/></g></svg>`,
		"numbered":   `<style>@keyframes k{from{color:red}to{color:lime}}li{animation:k 1s linear}</style><ol><li><svg width="60" height="40"><rect width="20" height="10" fill="currentColor"/></svg></ol>`,
	} {
		t.Run(name, func(t *testing.T) {
			p, list := watched(t, source, &style.Motion{})
			last := pixels(t, list)
			for _, now := range []float64{0.3, 0.6, 1.5} {
				list, err := p.Advance(now, nil, 200, 100, 1)
				if err != nil || list == nil {
					t.Fatalf("no frame at %v: %v", now, err)
				}
				motion := &style.Motion{}
				fresh, _ := watched(t, source, motion)
				motion.Now = now
				_, want := prepareWatched(t, fresh.Page, motion)
				got := pixels(t, list)
				if !bytes.Equal(got, pixels(t, want)) {
					t.Errorf("at %v the frame differs from a new page", now)
				}
				if now == 0.3 && bytes.Equal(got, last) {
					t.Error("nothing moved")
				}
			}
		})
	}
}

// Only the drawing that moves is made again, and its room is given back.
func TestInlineSVGRedrawsAlone(t *testing.T) {
	const still = `<svg width="20" height="20"><rect width="9" height="9"/></svg>`
	p, _ := watched(t, `<style>
		@keyframes outside{to{transform:translateX(12px);opacity:.5}}
		svg{animation:outside 1s linear infinite}
		@keyframes k{to{rotate:360deg}}#a{animation:k 1s linear infinite}</style>`+still+
		`<svg id="moves" style="width:100%;height:1000px"><rect id="a" width="9" height="9"/></svg>`, &style.Motion{})
	if _, err := p.Advance(0.01, nil, 200, 100, 1); err != nil {
		t.Fatal(err)
	}
	before := map[*xhtml.Node]image.Image{}
	for n, img := range p.Images {
		before[n] = img
	}
	// The room for drawings must not wait for a collection.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	full := image.Rectangle{}
	for i := range 130 {
		list, err := p.Advance(float64(i+1)/60, nil, 200, 100, 1)
		if err != nil || list == nil {
			t.Fatalf("no frame: %v", err)
		}
		for _, c := range list.Commands {
			if c.Image != nil && c.Bounds.Dy() == 1000 {
				if full = c.Image.Bounds(); full.Dy() != 1000 {
					t.Fatalf("frame %d is drawn at %v", i, full)
				}
			}
		}
	}
	if full.Empty() {
		t.Fatal("the drawing is missing")
	}
	for n, img := range before {
		id, _ := state.Attr(n, "id")
		if (p.Images[n] == img) != (id != "moves") {
			t.Errorf("%q drawn again is %v", id, p.Images[n] != img)
		}
	}
}

func TestInlineSVGHover(t *testing.T) {
	p, list := watched(t, `<style>div:hover rect{fill:lime}</style><div><svg width="60" height="40"><rect width="20" height="20"/></svg></div>`, &style.Motion{})
	next, err := p.Advance(1, p.Point(list, layout.Pointer{Page: image.Pt(50, 30)}), 200, 100, 1)
	if err != nil || next == nil {
		t.Fatalf("no frame: %v", err)
	}
	if pix := pixels(t, next); pix[0] != 0 || pix[1] != 255 {
		t.Errorf("the shape is %v", pix[:4])
	}
}

func BenchmarkInlineSVGMoves(b *testing.B) {
	const icon = `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M12 2l3 7h7l-6 4 3 8-7-5-7 5 3-8-6-4h7z"/><circle cx="12" cy="12" r="3"/></svg>`
	for _, icons := range []int{0, 1000} {
		b.Run(fmt.Sprint(icons), func(b *testing.B) {
			p, _ := watched(b, `<style>@keyframes k{to{rotate:360deg}}#a{animation:k 1s linear infinite}</style><svg width="100" height="100"><rect id="a" width="50" height="50"/></svg>`+strings.Repeat(icon, icons), &style.Motion{})
			now := 0.
			for b.Loop() {
				now += 1. / 60
				if list, err := p.Advance(now, nil, 200, 100, 1); err != nil || list == nil {
					b.Fatal("no frame")
				}
			}
		})
	}
}
