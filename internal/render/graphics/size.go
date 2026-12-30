package graphics

import (
	"context"
	"image"
	"net/url"

	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/script/protocol"
)

// ImageSize loads the image at an address, and returns its own size in CSS
// pixels. The size is zero if there is no image.
func ImageSize(ctx context.Context, r Loader, base *url.URL, src string) image.Point {
	size, _, _ := ImageDimensions(ctx, r, base, src)
	return size
}

// ImageDimensions also reports the ratio of an SVG without fixed dimensions.
// Its default object size must not turn into a ratio in script layout.
func ImageDimensions(ctx context.Context, r Loader, base *url.URL, src string) (image.Point, float64, bool) {
	return ScriptImageDimensions(ctx, r, base, src, nil, nil)
}

// ScriptImageDimensions also keeps the loaded source for canvas if requested.
func ScriptImageDimensions(ctx context.Context, r Loader, base *url.URL, src string, sources *protocol.CanvasSources, remaining *int) (image.Point, float64, bool) {
	u := imageURL(base, src, false)
	if doc, img := alone(ctx, r, u, 0); img != nil {
		if sources != nil {
			sources.Add(base, u, doc, src, remaining)
		}
		size := content.TurnedSize(img.Bounds().Size(), content.Orientation(doc.Body, doc.MediaType))
		if v, ok := img.(*svg.Scalable); ok && v.Natural.Empty != [2]bool{} {
			return image.Pt(int(v.Natural.Width), int(v.Natural.Height)), v.Natural.Ratio, true
		} else if ok && (v.Ratio > 0 || v.Fluid != [2]bool{}) {
			return size, v.Ratio, true
		}
		return size, 0, false
	}
	return image.Point{}, 0, false
}

// alone loads one picture outside a page's budget.
func alone(ctx context.Context, r Loader, u *url.URL, width int) (*content.Document, image.Image) {
	if u == nil {
		return nil, nil
	}
	remaining := content.MaxImagePixels
	var doc *content.Document
	if u.Scheme == "data" {
		doc = content.InlineImage(u)
	} else {
		doc = r.LoadImage(ctx, u, remaining)
	}
	if doc == nil {
		return nil, nil
	}
	return doc, decode(ctx, doc, &remaining, width)
}

// SourceURL returns the whole address of an image that a style sheet, or the
// page itself, names.
func SourceURL(source style.ImageSource, sheets sheet.Sheets, base *url.URL, upgrade weburl.Upgrade) *url.URL {
	if sheet := sheets[source.Sheet]; sheet != nil {
		base = sheet.URL
	}
	return imageURL(base, source.Src, upgrade)
}

// ScriptShapes loads the pictures that shape-outside names in a page's styles,
// for its scripts to measure text around.
func ScriptShapes(ctx context.Context, r Loader, styles style.Map, sheets sheet.Sheets, base *url.URL) map[string]*protocol.Shape {
	var found map[string]*protocol.Shape
	for _, c := range styles {
		if c.ShapeImage == nil || c.ShapeImage.Src == "" || len(found) == protocol.MaxImages {
			continue
		}
		u := SourceURL(c.ShapeImage.ImageSource, sheets, base, false)
		if u == nil || found[u.String()] != nil {
			continue
		}
		if doc, img := alone(ctx, r, u, 0); img != nil {
			if found == nil {
				found = map[string]*protocol.Shape{}
			}
			found[u.String()] = protocol.NewShape(content.Turn(img, content.Orientation(doc.Body, doc.MediaType)))
		}
	}
	return found
}
