package protocol

import (
	"net/url"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

// CanvasSources carries already loaded image data. Pixel readback must
// never expose another origin, including after a redirect, so only what is
// from the page's own origin is marked as readable. A canvas that shows
// anything else can't be read back.
type CanvasSources map[string]*content.Document

// Fit alongside a font and a shape within MaxEvent, including base64 overhead.
const MaxCanvasBytes = 256 << 10

func (sources *CanvasSources) Add(page, request *url.URL, doc *content.Document, src string, remaining *int) {
	if doc == nil || len(doc.Body) == 0 {
		return
	}
	readable := weburl.SameOrigin(page, request) && weburl.SameOrigin(page, doc.URL)
	cost, room := len(doc.Body)+len(src), *remaining
	if !readable {
		room /= 2 // Leave some for the page's own.
	}
	if cost > room || (*sources)[src] != nil {
		return
	}
	if *sources == nil {
		*sources = make(CanvasSources)
	}
	(*sources)[src] = &content.Document{MediaType: doc.MediaType, Body: doc.Body, Shared: doc.Shared, Readable: readable}
	*remaining -= cost
}
