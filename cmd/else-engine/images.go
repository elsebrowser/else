package main

import (
	"image"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"golang.org/x/net/html/atom"
)

type imagePage struct {
	Rows  []imageRow `json:"rows"`
	Total int        `json:"total"`
}

type imageRow struct {
	Address string `json:"address"`
	Alt     string `json:"alt"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Pixels  []byte `json:"pixels"`
}

// Inspect the retained resources in document order. Never fetch missing pixels
// or pass encoded image files to the application.
func (e *engine) pageImages(start int) imagePage {
	page := imagePage{Rows: []imageRow{}}
	p := e.prepared
	if p.Page.DOM == nil || start < 0 {
		return page
	}
	seen := map[string]bool{}
	for n := range p.Page.DOM.Descendants() {
		if n.DataAtom != atom.Img {
			continue
		}
		img, u := p.Images[n], p.ImageURLs[n]
		if img == nil || u == nil || img.Bounds().Empty() {
			continue
		}
		if _, blank := img.(content.Blank); blank {
			continue
		}
		address := u.String()
		if seen[address] {
			continue
		}
		seen[address] = true
		page.Total++
		if page.Total <= start || len(page.Rows) == 5 {
			continue
		}
		if (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || len(address) > 8192 {
			address = ""
		}
		alt, _ := state.Attr(n, "alt")
		if len(alt) > 512 {
			alt = alt[:512]
		}
		size := img.Bounds().Size()
		page.Rows = append(page.Rows, imageRow{address, strings.TrimSpace(alt), size.X, size.Y, thumbnail(img)})
	}
	return page
}

func thumbnail(img image.Image) []byte {
	const w, h = 160, 96
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	b := img.Bounds()
	scale := min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	width, height := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
	for y := range height {
		for x := range width {
			dst.Set(x+(w-width)/2, y+(h-height)/2, img.At(b.Min.X+x*b.Dx()/width, b.Min.Y+y*b.Dy()/height))
		}
	}
	return dst.Pix
}
