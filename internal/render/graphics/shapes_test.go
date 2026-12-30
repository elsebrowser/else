package graphics

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/raster"

	xhtml "golang.org/x/net/html"
)

// paintInline lays out a page 200 pixels wide and paints its top 20 rows.
func paintInline(t *testing.T, body string, u *url.URL) *image.RGBA {
	t.Helper()
	page, err := html.ParseAt([]byte("<!DOCTYPE html><style>body{margin:0;line-height:0}svg{height:20px}</style>"+body), u)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.Layout(200)
	if err != nil {
		t.Fatal(err)
	}
	c, err := raster.Paint(list, image.Rect(0, 0, 200, 20), 1)
	if err != nil {
		t.Fatal(err)
	}
	return c.Image
}

const after = `<svg width="20" height="20"><rect width="20" height="20" fill="blue"/></svg>`

// What an SVG can't show takes up its space, and the rest of it is drawn.
func TestInlineSVGKeepsItsSpace(t *testing.T) {
	blue := color.RGBA{B: 255, A: 255}
	for _, body := range []string{
		`<svg viewBox="0 0 10 10"><use href="/missing.svg#a"/></svg>`,
		`<svg viewBox="0 0 10 10"></svg>`,
		`<svg width="20"></svg>`,
		`<svg width="20"><unknown><rect width="20" height="20"/></unknown></svg>`,
		`<svg width="20"><rect width="20" height="20" fill="url(#none)"/></svg>`,
	} {
		img := paintInline(t, body+after, nil)
		if img.RGBAAt(10, 10) != (color.RGBA{255, 255, 255, 255}) || img.RGBAAt(30, 10) != blue || img.RGBAAt(45, 10) == blue {
			t.Errorf("%s: %v %v %v", body, img.RGBAAt(10, 10), img.RGBAAt(30, 10), img.RGBAAt(45, 10))
		}
	}
	if img := paintInline(t, `<svg width="20"><unknown/><rect width="20" height="20" fill="blue"/></svg>`, nil); img.RGBAAt(10, 10) != blue {
		t.Error("the rest of the drawing is missing")
	}
	if img := paintInline(t, `<svg width="0" height="0"></svg>`+after, nil); img.RGBAAt(10, 10) != blue {
		t.Error("an empty SVG has a size")
	}
}

// The marks for focus and selection don't stop an SVG from being drawn.
func TestMarkedSVG(t *testing.T) {
	page, err := html.Parse([]byte(after))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "svg" || n.Data == "rect" {
			n.Attr = append(n.Attr, xhtml.Attribute{Key: state.FocusMark, Val: "visible"}, xhtml.Attribute{Key: state.SelectionMark})
		}
	}
	p, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	drawn := false
	for n, img := range p.Images {
		_, _, blue, _ := img.At(10, 10).RGBA()
		drawn = drawn || n.Data == "svg" && blue == 0xffff
	}
	if !drawn {
		t.Fatal("the drawing is missing")
	}
}

// Without a viewBox, percentages are of the box, however wide it is.
func TestInlineSVGFillsItsBox(t *testing.T) {
	img := paintInline(t, `<svg style="width:100%"><rect x="50%" width="calc(50% - 10px)" height="100%" fill="blue"/></svg>`, nil)
	for x, want := range map[int]uint8{90: 255, 110: 0, 185: 0, 195: 255} {
		if got := img.RGBAAt(x, 10).R; got != want {
			t.Errorf("at %d red is %d", x, got)
		}
	}
}

func TestInlineSVGLineStyles(t *testing.T) {
	img := paintInline(t, `<style>line{stroke:#00f;stroke-width:10;stroke-dasharray:20px 1em;stroke-dashoffset:10px}</style><svg width="200"><line y1="10" x2="200" y2="10"/></svg>`, nil)
	for x, want := range map[int]uint8{5: 0, 15: 255, 24: 255, 30: 0, 44: 0, 50: 255} {
		if got := img.RGBAAt(x, 10).R; got != want {
			t.Errorf("at %d red is %d", x, got)
		}
	}
}

// An image element in an inline SVG shows the file that it names.
func TestInlineSVGImage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		img := image.NewRGBA(image.Rect(0, 0, 4, 4))
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
		png.Encode(w, img)
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	img := paintInline(t, `<svg width="40" height="20"><image href="/a.png" x="10" width="20" height="20"/></svg>`, u)
	if a, b := img.RGBAAt(5, 10), img.RGBAAt(20, 10); a.R != 255 || b.R != 0 || b.B != 255 {
		t.Fatal(a, b)
	}
}

func TestInlineSVGSharedShapes(t *testing.T) {
	var hits, foreign atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { foreign.Add(1) }))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><linearGradient id="g" gradientUnits="userSpaceOnUse" x2="1"><stop stop-color="#00f"/></linearGradient>
			<symbol id="a" viewBox="0 0 4 4"><path d="M0 0h4v4H0z" fill="url(#g)"/></symbol><symbol id="b" viewBox="0 0 1 1"><rect width="1" height="1"/></symbol></svg>`))
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	img := paintInline(t, `<svg style="position:absolute;width:0;height:0"><symbol id="own" viewBox="0 0 8 8"><rect width="8" height="8" fill="red"/></symbol></svg>`+
		`<svg viewBox="0 0 20 20"><use href="#own"/></svg><svg viewBox="0 0 20 20"><use href="/icons.svg#a"/></svg><svg viewBox="0 0 20 20" fill="lime"><use xlink:href="/icons.svg#b"/></svg><svg viewBox="0 0 20 20"><use href="`+other.URL+`/x.svg#a"/></svg>`, u)
	for x, want := range map[int]color.RGBA{10: {255, 0, 0, 255}, 30: {0, 0, 255, 255}, 50: {0, 255, 0, 255}, 70: {255, 255, 255, 255}} {
		if got := img.RGBAAt(x, 10); got != want {
			t.Errorf("at %d got %v", x, got)
		}
	}
	if hits.Load() != 1 || foreign.Load() != 0 {
		t.Errorf("%d requests, and %d to another site", hits.Load(), foreign.Load())
	}
}

// A shape that is used from a hidden part of the page keeps the styles it has
// there, and one in a template isn't part of the page.
func TestShapeFromAHiddenPart(t *testing.T) {
	const styles = `<style>.none{display:none}.fill{fill:currentColor}b{color:red}</style>`
	const shape = `<b><svg id="a" class="fill" viewBox="0 0 20 20" fill="none"><rect width="20" height="20"/></svg></b>`
	const use = `<svg width="20" height="20" style="color:blue"><use href="#a"/></svg>`
	blue := color.RGBA{B: 255, A: 255}
	if got := paintInline(t, styles+`<div class="none"><p>`+shape+`</p></div>`+use, nil).RGBAAt(10, 10); got != blue {
		t.Errorf("used from a hidden part: %v", got)
	}
	if got := paintInline(t, styles+`<template>`+shape+`</template>`+use, nil).RGBAAt(10, 10); got == blue {
		t.Error("used from a template")
	}
}

// Icons often use several symbols from the same external sprite.
func BenchmarkSVGWaiters(b *testing.B) {
	u := &url.URL{Scheme: "https", Host: "example.org", Path: "/icons.svg"}
	for _, count := range []int{1000, 4000, 16000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			nodes := make([]xhtml.Node, count)
			for b.Loop() {
				s := inlineShapes{waiting: map[string]*svgNodes{}}
				for i := range nodes {
					s.lookupFile(u, &nodes[i])
					s.lookupFile(u, &nodes[i])
				}
			}
		})
	}
}

func TestSVGWaiters(t *testing.T) {
	u := &url.URL{Scheme: "https", Host: "example.org", Path: "/icons.svg"}
	s := inlineShapes{waiting: map[string]*svgNodes{}}
	var nodes [32]xhtml.Node
	for i := range nodes {
		s.lookupFile(u, &nodes[i])
		s.lookupFile(u, &nodes[i/2])
	}
	got := s.waiting[u.String()].nodes
	if len(s.urls) != 1 || len(got) != len(nodes) {
		t.Fatalf("got %d files and %d icons", len(s.urls), len(got))
	}
	for i, n := range got {
		if n != &nodes[i] {
			t.Fatalf("icon %d out of order", i)
		}
	}
}
