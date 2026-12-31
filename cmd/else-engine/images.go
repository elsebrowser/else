package main

import (
	"fmt"
	"image"
	"image/draw"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/paint"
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

// Image actions follow paint order independently of DOM pointer targets.
// A transparent click catcher above a photograph must not hide its menu.
func (e *engine) imageRegion(c *paint.Command) image.Rectangle {
	if c.Image == nil || c.Node == nil || c.Node.DataAtom != atom.Img || e.prepared.Images[c.Node] == nil {
		return image.Rectangle{}
	}
	if _, blank := e.prepared.Images[c.Node].(content.Blank); blank {
		return image.Rectangle{}
	}
	for g := c.Group; g != nil; g = g.Parent {
		if g.Alpha == 0 {
			return image.Rectangle{}
		}
	}
	box := paint.ElementBox{Bounds: c.Bounds, Transform: c.Transform}
	b := box.Transformed()
	if c.Clip != nil {
		b = b.Intersect(*c.Clip)
	}
	return b
}

func (e *engine) imagePixels(r request) (event, []byte, error) {
	if e.list == nil || r.Generation != e.generation || r.LayoutID != e.layoutID || r.Pointer == nil {
		return event{}, nil, fmt.Errorf("image layout expired")
	}
	var transparent image.Image
	for _, list := range []*paint.List{e.list.Fixed, e.list} {
		if list == nil {
			continue
		}
		pt := r.Pointer.Page
		if list == e.list.Fixed {
			pt = r.Pointer.Fixed
		}
		for i := len(list.Commands) - 1; i >= 0; i-- {
			c := &list.Commands[i]
			if !pt.In(e.imageRegion(c)) {
				continue
			}
			// A transparent image can itself be the click catcher. Sample
			// the painted source, keeping the first candidate as a fallback
			// for a single PNG clicked in a transparent margin.
			offset := pt.Sub(c.Bounds.Min)
			x, y := float64(offset.X)+0.5, float64(offset.Y)+0.5
			if c.Transform != nil {
				inverse, ok := c.Transform.Inverse()
				if !ok {
					continue
				}
				x, y, _ = inverse.Apply(x, y)
			}
			if x < 0 || y < 0 || x >= float64(c.Bounds.Dx()) || y >= float64(c.Bounds.Dy()) {
				continue
			}
			src := c.ImageSource()
			sx := src.Min.X + int(x*float64(src.Dx())/float64(c.Bounds.Dx()))
			sy := src.Min.Y + int(y*float64(src.Dy())/float64(c.Bounds.Dy()))
			img := e.prepared.Images[c.Node]
			if _, _, _, alpha := c.Image.At(sx, sy).RGBA(); alpha != 0 {
				return imageReply(img)
			}
			if transparent == nil {
				transparent = img
			}
		}
	}
	if transparent != nil {
		return imageReply(transparent)
	}
	return event{}, nil, fmt.Errorf("image no longer available")
}

func imageReply(img image.Image) (event, []byte, error) {
	size := img.Bounds().Size()
	if !content.Fits(size, content.MaxImagePixels) {
		return event{}, nil, fmt.Errorf("invalid image dimensions")
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
	return event{Type: "imagePixels", Width: size.X, Height: size.Y, Bytes: len(dst.Pix)}, dst.Pix, nil
}
