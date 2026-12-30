package svg

import (
	"bytes"
	"image"
	"math"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/lib/content"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// picture draws an image element: a picture that the page loaded for it, or
// else the one that its address holds. Any other draws nothing.
func (p pen) picture(dst *image.RGBA, a attrs, img image.Image, work *int) {
	if img == nil {
		img = inlinePicture(a["href"], work)
	}
	if img == nil {
		return
	}
	p.place(dst, a, img, work)
}

func inlinePicture(href string, work *int) image.Image {
	data, ok := strings.CutPrefix(strings.TrimSpace(href), "data:")
	if !ok {
		return nil
	}
	doc := content.InlineImage(&url.URL{Opaque: data})
	if doc == nil || !content.Raster(doc.MediaType) {
		return nil
	}
	size, ok := content.RasterSize(bytes.NewReader(doc.Body), doc.MediaType, *work)
	if !ok || !content.Fits(size, *work) {
		return nil
	}
	*work -= size.X * size.Y
	img, _, err := image.Decode(bytes.NewReader(doc.Body))
	if err != nil {
		return nil
	}
	return content.Turn(img, content.Orientation(doc.Body, doc.MediaType))
}

func (p pen) place(dst *image.RGBA, a attrs, img image.Image, work *int) {
	size := img.Bounds().Size()
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	// Without a width or height, it keeps its ratio.
	iw, ih := float64(size.X), float64(size.Y)
	w, h := a.value("width", math.Inf(1)), a.value("height", math.Inf(1))
	switch noWidth, noHeight := math.IsInf(w, 1), math.IsInf(h, 1); {
	case noWidth && noHeight:
		w, h = iw, ih
	case noWidth:
		w = h * iw / ih
	case noHeight:
		h = w * ih / iw
	}
	x, y := a.value("x", 0), a.value("y", 0)
	if !(w > 0 && h > 0) || math.IsNaN(x+y) {
		return
	}
	t := fit([]float64{0, 0, iw, ih}, a["preserveAspectRatio"], w, h)
	// Leave out what lies outside its area, if it fills that.
	shown := image.Rect(int(math.Round(-t.x/t.scale)), int(math.Round(-t.y/t.scaleY)), int(math.Round((w-t.x)/t.scale)), int(math.Round((h-t.y)/t.scaleY)))
	shown = shown.Add(img.Bounds().Min).Intersect(img.Bounds())
	t.x, t.y = t.x+x, t.y+y
	t = p.compose(t)
	*work -= dst.Rect.Dx() * dst.Rect.Dy()
	if shown.Empty() || *work < 0 || math.Abs(t.det()) < 1e-9 {
		return
	}
	draw.BiLinear.Transform(dst, f64.Aff3{t.scale, t.xy, t.x, t.yx, t.scaleY, t.y}, img, shown, draw.Over, nil)
}
