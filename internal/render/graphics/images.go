package graphics

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"io"
	"iter"
	"math"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/graphics/bitmap"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var MaxPagePixels = 48_000_000

// decode shrinks a large raster to width, in pixels of the display. It gives
// only the size of one if width is zero.
func decode(ctx context.Context, doc *content.Document, remaining *int, width int) image.Image {
	if doc.Size.X > 0 {
		return content.NewBlank(doc.Size)
	}
	if doc.MediaType == "image/svg+xml" {
		return svg.DecodeView(doc.Body, remaining, content.MaxImagePixels, "", nested(ctx))
	}
	if doc.Pixels != nil || content.NativeImage(doc.MediaType) {
		img := doc.Pixels
		if img == nil {
			img = doc.DecodeNative(ctx, max(0, min(*remaining, content.MaxImagePixels)), width)
		}
		if img == nil {
			return nil
		}
		if _, blank := img.(content.Blank); blank {
			return img
		}
		size := content.Kept(img)
		if !content.Fits(size, *remaining) {
			return nil
		}
		*remaining -= size.X * size.Y
		return img
	}
	size, kept, ok := bitmap.Reserve(doc, remaining, width)
	if !ok {
		if size.X > 0 {
			return content.NewBlank(size)
		}
		return nil
	}
	return bitmap.Decode(ctx, doc, size, kept, width)
}

// Stop serialising inline SVG once it exceeds the external SVG limit.
// Expose only Write so html.Render cannot bypass it via WriteString.
type svgBuffer struct{ data bytes.Buffer }

func (b *svgBuffer) Write(p []byte) (int, error) {
	if len(p) > content.MaxSVGBytes-b.data.Len() {
		return 0, io.ErrShortWrite
	}
	return b.data.Write(p)
}

// imageURL resolves the address of an image, which can hold the image itself.
func imageURL(base *url.URL, src string, upgrade weburl.Upgrade) *url.URL {
	if u := weburl.DataURL(strings.TrimSpace(src)); u != nil {
		return u
	}
	return upgrade.Resolve(base, src)
}

// Leave images whose size depends on their contents in the initial
// layout. A placeholder for one of those could move text as we scroll.
func sizedImage(n *html.Node, c style.Computed) bool {
	// Absolute positioning resolves both percentages against the final
	// containing block. In normal flow a percentage height can become auto.
	absolute := c.Position == "absolute" && c.Width.Set && c.Height.Set &&
		c.MinWidth.Keyword == 0 && c.MaxWidth.Keyword == 0 && c.MinHeight.Keyword == 0 && c.MaxHeight.Keyword == 0
	fixed := func(attr string, length style.Length) bool {
		if length.Keyword != 0 {
			return false
		}
		if length.Set {
			return !length.Auto && (absolute || !length.DependsOnBase())
		}
		raw, _ := state.Attr(cmp.Or(c.Sized, n), attr)
		v, err := value.WholeNumber(raw)
		return err == nil && v > 0
	}
	return fixed("width", c.Width) && fixed("height", c.Height)
}

// A long table can repeat a spacer in every row. Avoid a second layout
// for the same few icons, including a CSS background shared by the rows.
func (b resourceBatch) repeatedImages(origin *url.URL) bool {
	if len(b) <= 32 {
		return false
	}
	seen := make(map[string]bool)
	for _, t := range b {
		if t.kind != resource.Image || !weburl.SameOrigin(origin, t.u) {
			return false
		}
		seen[t.u.String()] = true
		if len(seen) > 3 {
			return false
		}
	}
	return true
}

func loadImages(ctx context.Context, r Loader, p *layout.Prepared, plan *resourcePlan, remaining *int, density float64, updates *PageResources) {
	width := p.Width
	if density > 0 {
		width = int(math.Ceil(float64(width) * density))
	}
	decoder := &imageDecoder{remaining: remaining, width: width, cache: make(map[*content.Document]image.Image), decode: bitmap.Decode}
	plan.decoder = decoder
	p.Images = map[*html.Node]image.Image{}
	p.ImageURLs = make(map[*html.Node]*url.URL)
	p.ImageDensity = make(map[*html.Node]float64)
	p.Broken = map[*html.Node]bool{}
	shapes := inlineShapes{page: p, remaining: remaining, files: map[string]map[string]*html.Node{}, waiting: map[string]*svgNodes{}, drawn: map[*html.Node]*drawing{}, users: map[*html.Node]*svgNodes{}, pictures: map[shapePicture]image.Image{}, shows: map[shapePicture]*svgNodes{}}
	if p.Page.Scripted {
		p.Draw = func(n *html.Node) bool {
			waiting := len(shapes.urls)
			if inlineSVG(p, n) {
				shapes.draw(n)
			}
			return len(shapes.urls) == waiting
		}
	}
	if p.Page.DOM != nil {
		for n := range p.Page.DOM.Descendants() {
			if n.DataAtom == atom.Canvas {
				if data, ok := state.Attr(n, state.CanvasMark); ok {
					if body, err := base64.StdEncoding.DecodeString(data); err == nil {
						p.Images[n] = decode(ctx, &content.Document{MediaType: "image/png", Body: body}, remaining, width)
					}
				}
			}
			if n.DataAtom == atom.Video && updates != nil && updates.videos == nil {
				updates.videos = &videoResources{loader: r, remaining: remaining}
			}
			if n.DataAtom != atom.Svg || n.Namespace != "svg" {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			if inlineSVG(p, n) {
				shapes.draw(n)
			}
		}
		for _, u := range shapes.urls {
			plan.add(task{u: u, kind: resource.Image, apply: func(ctx context.Context) bool {
				doc := r.LoadImage(ctx, u, *remaining)
				if doc == nil || doc.MediaType != "image/svg+xml" || doc.URL != nil && !weburl.SameOrigin(doc.URL, p.Page.URL) || !shapes.add(u, doc.Body) {
					return false
				}
				for _, n := range shapes.waiting[u.String()].nodes {
					shapes.draw(n)
				}
				return true
			}}, false)
		}
	}
	visible := func(n *html.Node) bool {
		root := n
		for ; n != nil; n = n.Parent {
			if p.Styles[n].Display == style.None || n != root && n.DataAtom == atom.Video {
				return false
			}
		}
		return true
	}
	inline := map[string]*content.Document{}
	turned := map[*content.Document]image.Image{}
	fetch := func(ctx context.Context, u *url.URL) *content.Document {
		if u == nil {
			return nil
		}
		var doc *content.Document
		if u.Scheme != "data" {
			doc = r.LoadImage(ctx, u, *remaining)
		} else if doc = inline[u.Opaque]; doc == nil {
			doc = content.InlineImage(u)
			inline[u.Opaque] = doc
		}
		return doc
	}
	show := func(ctx context.Context, doc *content.Document, unturned, shared, deferPixels bool) (image.Image, bool) {
		if doc == nil {
			return nil, false
		}
		img, deferred := decoder.image(ctx, doc, deferPixels)
		orientation := content.Orientation(doc.Body, doc.MediaType)
		// A page can't learn how a picture from elsewhere was turned.
		if orientation == 1 || unturned && (doc.URL == nil || shared && doc.Shared || weburl.SameOrigin(doc.URL, p.Page.URL)) {
			return img, deferred
		}
		if deferred {
			return content.Turn(img, orientation), true
		}
		if _, ok := turned[doc]; !ok {
			turned[doc] = content.Turn(img, orientation)
		}
		return turned[doc], false
	}
	load := func(ctx context.Context, u *url.URL, unturned, shared, deferPixels bool) (image.Image, bool) {
		return show(ctx, fetch(ctx, u), unturned, shared, deferPixels)
	}

	// foreign is whether a picture is a mask that its own site must let us use.
	foreign := func(source style.ImageSource, u *url.URL) bool {
		return source.Mask && u != nil && u.Scheme != "data" && !weburl.SameOrigin(p.Page.URL, u)
	}
	resolve := func(source style.ImageSource) *url.URL {
		return SourceURL(source, p.Sheets, p.Page.BaseURL, p.Page.Upgrade)
	}
	// layer also reports whether the page may read the picture, as it can by
	// taking a shape from it. Only one from its own origin can be read.
	layer := func(ctx context.Context, u *url.URL, source style.ImageSource) (img image.Image, readable bool) {
		var doc *content.Document
		if foreign(source, u) {
			doc = r.Load(ctx, u, resource.SharedImage)
		} else {
			doc = fetch(ctx, u)
		}
		if doc != nil && doc.MediaType == "image/svg+xml" && u.Fragment != "" {
			img = svg.DecodeView(doc.Body, remaining, content.MaxImagePixels, u.Fragment, nested(ctx))
		} else {
			img, _ = show(ctx, doc, source.Unturned, false, false)
		}
		if _, blank := img.(content.Blank); blank || img == nil {
			return nil, false
		}
		return img, u.Scheme == "data" || doc.URL != nil && weburl.SameOrigin(doc.URL, p.Page.URL)
	}

	var placeholder image.Image
	if updates != nil && len(plan.view.distant) > 0 {
		updates.distant = make(distantImages)
		placeholder = image.NewRGBA(image.Rect(0, 0, 300, 150))
	}
	failures, _ := r.(interface{ DecodeFailed(*url.URL) bool })
	meta := csp.Parse(p.Page.MetaPolicies)
	for _, picture := range shapes.asked {
		u, err := url.Parse(picture.url)
		if err != nil || !meta.Load(p.Page.URL, u, "img-src", "default-src") {
			continue
		}
		plan.add(task{u: u, kind: resource.Image, apply: func(ctx context.Context) bool {
			img, _ := load(ctx, u, picture.unturned, picture.shared, false)
			if _, blank := img.(content.Blank); blank || img == nil {
				return false
			}
			shapes.pictures[picture] = img
			for _, n := range shapes.shows[picture].nodes {
				shapes.draw(n)
			}
			return true
		}, decodeAhead: true}, false)
	}
	var responsive []func(*resourcePlan, Display)
	for _, ref := range p.Page.Images {
		if ctx.Err() != nil {
			return
		}
		source := ref.Node
		parent := source.Parent
		picture := parent != nil && parent.DataAtom == atom.Picture
		if picture {
			parent = parent.Parent
		}
		if source.DataAtom == atom.Img && parent != nil && parent.DataAtom == atom.Video {
			if videoFallback(parent) != source {
				continue
			}
			ref.Node = parent
		}
		parked := false
		var current srcset.Candidate
		var currentCSS, failedCSS style.ImageSource
		schedule := func(batch *resourcePlan, d Display) {
			if !visible(ref.Node) {
				return
			}
			// CSS content replaces the selected picture, including when a
			// parked image comes into range. Only fetch HTML on failure.
			var cssImage style.ImageSource
			if ref.Node.DataAtom == atom.Img || ref.Node.DataAtom == atom.Input {
				if pic := p.Styles[ref.Node].Picture; pic.Src != "" && pic != failedCSS {
					cssImage = pic
				}
			}
			candidate := srcset.Candidate{URL: cssImage.Src, Density: 1}
			if cssImage.Src == "" {
				candidate = srcset.Source(source, ref.Src, d.Width, d.Height, d.Density)
			}
			unchanged := candidate == current && cssImage == currentCSS
			if !parked && unchanged {
				return
			}
			bounds, tracked := batch.view.distant[ref.Node]
			wasParked := parked
			reselect := false
			if parked {
				// Group nearby images on scroll. A distant responsive image may
				// need a new natural size after a resize, even before it is painted.
				bounds = updates.distant[ref.Node]
				if !nearImage(bounds, d, 3) {
					if current.URL == "" || unchanged {
						return
					}
					reselect = true
				}
				delete(updates.distant, ref.Node)
				parked = false
			}
			var u *url.URL
			if cssImage.Src != "" {
				u = resolve(cssImage)
			} else if candidate.URL != "" {
				u = imageURL(p.Page.BaseURL, candidate.URL, p.Page.Upgrade)
			}
			if u != nil && (source.DataAtom == atom.Img || source.DataAtom == atom.Input) && !meta.Load(p.Page.URL, u, "img-src", "default-src") {
				delete(p.Images, ref.Node)
				delete(p.ImageURLs, ref.Node)
				delete(p.ImageDensity, ref.Node)
				delete(p.Broken, ref.Node)
				return
			}
			pr := priority(source)
			mode, _ := state.Attr(source, "loading")
			inView := batch.view.images[ref.Node]
			lazy := strings.EqualFold(mode, "lazy")
			deferLoad := lazy
			if batch.view.images != nil {
				// Offscreen eager images lead the second stage, without delaying
				// display of the first viewport. Visible lazy images are now needed.
				deferLoad = !inView
			}
			if pr > 0 && !lazy {
				deferLoad = false
			}
			distant := tracked && placeholder != nil && deferLoad && u != nil &&
				batch.hints[hintKey{resource.Image, u.String()}] <= 0 && !nearImage(bounds, updates.display, 1)
			if distant && (batch.staged || sizedImage(ref.Node, p.Styles[ref.Node])) {
				parked = true
				updates.distant[ref.Node] = bounds
				p.ImageBoxes = true
				p.Images[ref.Node] = placeholder
				return
			}
			// Keep the transfer when layout depends on the natural size. The
			// renderer can read the header without sending the body to a worker.
			external := u != nil && u.Scheme != "data"
			deferPixels := (distant || reselect) && ref.Node.DataAtom == atom.Img && external
			if deferPixels {
				parked = true
			}
			if pr == 0 {
				switch {
				case inView:
					pr = 2
				case strings.EqualFold(mode, "eager"):
					pr = 1
				case lazy:
					pr = -2
				}
			}
			apply := func(ctx context.Context) bool {
				if candidate.URL == "" {
					delete(p.Images, ref.Node)
					delete(p.ImageURLs, ref.Node)
					delete(p.ImageDensity, ref.Node)
					delete(p.Broken, ref.Node)
				} else {
					unturned := p.Styles[ref.Node].Unturned
					_, shared := state.Attr(ref.Node, "crossorigin")
					img, deferred := load(ctx, u, unturned, shared, deferPixels)
					if cssImage.Src != "" && img == nil && ctx.Err() == nil {
						// Keep the fallback responsive on subsequent resizes.
						failedCSS, cssImage = cssImage, style.ImageSource{}
						candidate = srcset.Source(source, ref.Src, d.Width, d.Height, d.Density)
						if candidate.URL != "" {
							u = imageURL(p.Page.BaseURL, candidate.URL, p.Page.Upgrade)
							img, deferred = load(ctx, u, unturned, shared, deferPixels)
						}
					}
					// A typed source can be advertised before the helper has ever run.
					// Continue in document order if the helper rejects this image.
					for img == nil && candidate.Source != nil && failures != nil && failures.DecodeFailed(u) && ctx.Err() == nil {
						candidate = srcset.SourceAfter(source, ref.Src, d.Width, d.Height, d.Density, candidate.Source)
						if candidate.URL == "" {
							break
						}
						u = imageURL(p.Page.BaseURL, candidate.URL, p.Page.Upgrade)
						img, deferred = load(ctx, u, unturned, shared, deferPixels)
					}
					parked = deferred
					if img == nil {
						if ctx.Err() != nil || ref.Node.DataAtom != atom.Img || !wasParked && p.Images[ref.Node] != nil || p.Broken[ref.Node] {
							return false
						}
						delete(p.Images, ref.Node)
						delete(p.ImageURLs, ref.Node)
						delete(p.ImageDensity, ref.Node)
						p.Broken[ref.Node] = true
						return true
					}
					delete(p.Broken, ref.Node)
					p.Images[ref.Node] = img
					p.ImageURLs[ref.Node] = u
					p.ImageDensity[ref.Node] = candidate.Density
					if deferred {
						updates.distant[ref.Node] = bounds
						p.ImageBoxes = true
					}
				}
				current, currentCSS = candidate, cssImage
				return true
			}
			batch.add(task{u: u, kind: resource.Image, priority: pr, apply: apply, decodeAhead: external && !deferPixels}, deferLoad)
		}
		schedule(plan, Display{Width: p.Width, Density: density})
		// A media query can replace even a plain src on resize.
		if updates != nil && (ref.Node.DataAtom == atom.Img || parked) {
			responsive = append(responsive, schedule)
		}
	}
	if p.Page.DOM != nil {
		sizeVideos(r, p, plan, visible)
		p.Backgrounds = make(map[style.ImageSource]image.Image)
		p.Shapes = make(map[style.ImageSource]image.Image)
		// Queue each CSS layer once, after the element images, so both
		// use the same raster workers and page pixel budget.
		visitCSSImages(p, visible, func(_ *html.Node, source style.ImageSource) {
			if _, seen := p.Backgrounds[source]; seen || source.Src == "" {
				return
			}
			p.Backgrounds[source] = nil
			u := resolve(source)
			if u == nil {
				return
			}
			apply := func(ctx context.Context) bool {
				img, readable := layer(ctx, u, source)
				p.Backgrounds[source] = img
				if readable {
					p.Shapes[source] = img
				}
				return p.Backgrounds[source] != nil
			}
			next := task{u: u, kind: resource.Image, priority: -3, decodeAhead: u.Scheme != "data", apply: apply}
			if foreign(source, u) {
				next.kind, next.decodeAhead = resource.SharedImage, false
			}
			if plan.progressiveImages && next.kind == resource.Image {
				plan.add(next, false)
			} else {
				plan.eager = append(plan.eager, next)
			}
		})
	}
	if plan.progressiveImages && plan.smallImages && plan.deferred.repeatedImages(p.Page.URL) {
		plan.eager = append(plan.eager, plan.deferred...)
		plan.deferred = nil
	}
	plan.eager.run(ctx, r, decoder, plan.slots())
	if plan.afterFonts != nil {
		// SVG geometry may use the metrics of a newly bound face.
		if len(shapes.drawn) > 0 {
			p.Redraw = shapes.redraw
		}
		plan.afterFonts()
	}
	if len(responsive) > 0 {
		updates.refresh = func(ctx context.Context, d Display) bool {
			ctx, cancel := context.WithTimeout(ctx, resource.ResourceTimeout)
			defer cancel()
			if resources, ok := r.(prefetchLoader); ok {
				defer resources.Close()
			}
			p.EnsureViewport(d.Width, d.Height)
			var batch resourcePlan
			for _, schedule := range responsive {
				if ctx.Err() != nil {
					return false
				}
				schedule(&batch, d)
			}
			return batch.eager.run(ctx, r, decoder, 0)
		}
	}
	if p.Page.DOM == nil {
		return
	}
	// Binding fonts can recompute styles and replace generated nodes.
	// Apply images to the current nodes, even if their URLs were prefetched.
	visitCSSImages(p, visible, func(n *html.Node, source style.ImageSource) {
		if source.Src == "" {
			return
		}
		img, loaded := p.Backgrounds[source]
		if !loaded {
			var readable bool
			img, readable = layer(ctx, resolve(source), source)
			p.Backgrounds[source] = img
			if readable {
				p.Shapes[source] = img
			}
		}
		if n != nil && img != nil {
			p.Images[n] = img
		}
	})
	shapes.ready = true
	for _, n := range shapes.deferred.nodes {
		shapes.draw(n)
	}
	if p.Motion != nil {
		p.Redraw = shapes.redraw
	} else if !plan.staged {
		p.Redraw = nil
	}
	for n, c := range p.Styles {
		b := c.Illustration
		if b == nil || c.Display == style.None {
			continue
		}
		base := p.Page.BaseURL
		if sheet := p.Sheets[b.Sheet]; sheet != nil {
			base = sheet.URL
		}
		u := p.Page.Upgrade.Resolve(base, b.Src)
		if u == nil {
			continue
		}
		doc := r.LoadImage(ctx, u, *remaining)
		if doc == nil {
			continue
		}
		var img image.Image
		if doc.MediaType == "image/svg+xml" && b.Width.Set && !b.Width.Auto {
			img = svg.DecodeWidth(doc.Body, remaining, content.MaxImagePixels, b.Width.Pixels(p.Width))
		} else {
			img, _ = decoder.image(ctx, doc, false)
		}
		if _, blank := img.(content.Blank); blank || img == nil {
			continue
		}
		img = content.Turn(img, content.Orientation(doc.Body, doc.MediaType))
		faded := image.NewRGBA(img.Bounds())
		draw.DrawMask(faded, img.Bounds(), img, img.Bounds().Min, image.NewUniform(color.Alpha{A: b.Alpha}), image.Point{}, draw.Src)
		p.Background = faded
		p.BackgroundNode = n
		p.BackgroundSource = b.Src
		break
	}
}

// visitCSSImages visits backgrounds, masks and CSS content in document order.
// Only a picture that supplies the node's content needs a node of its own.
func visitCSSImages(p *layout.Prepared, visible func(*html.Node) bool, visit func(*html.Node, style.ImageSource)) {
	visitImagesOf(p, p.Page.DOM.Descendants(), visible, visit)
}

func visitImagesOf(p *layout.Prepared, nodes iter.Seq[*html.Node], visible func(*html.Node) bool, visit func(*html.Node, style.ImageSource)) {
	layers := func(c *style.Computed) {
		if c.BorderImage != nil {
			visit(nil, c.BorderImage.ImageSource)
		}
		for _, im := range c.Backgrounds.Images {
			if im.Mix != nil {
				for _, input := range im.Mix.Sources {
					visit(nil, input)
				}
				continue
			}
			visit(nil, im.ImageSource)
		}
		if c.ShapeImage != nil {
			visit(nil, c.ShapeImage.ImageSource)
		}
		for _, f := range c.Filters {
			if f.Reference != "" && !strings.HasPrefix(f.Reference, "#") {
				visit(nil, style.ImageSource{Src: f.Reference, Sheet: f.Sheet})
			}
		}
		if c.ClipPath != nil {
			visit(nil, c.ClipPath.File)
		}
		if c.Mask != nil {
			for _, im := range c.Mask.Images {
				if strings.HasPrefix(im.Src, "#") {
					continue
				}
				visit(nil, im.ImageSource)
			}
		}
	}
	for n := range nodes {
		c := p.Styles[n]
		if c.BorderImage == nil && len(c.Backgrounds.Images) == 0 && c.Mask == nil && c.ClipPath == nil && len(c.Filters) == 0 && c.ShapeImage == nil && c.Picture.Src == "" && c.Before == nil && c.After == nil && c.FirstLetter == nil && c.FirstLine == nil && c.OnFirstLine == nil && c.Marker == nil || !visible(n) {
			continue
		}
		layers(&c)
		if c.FirstLine != nil {
			layers(c.FirstLine)
		}
		if c.OnFirstLine != nil {
			layers(c.OnFirstLine)
		}
		if n.DataAtom != atom.Img { // Scheduled with the element above.
			visit(n, c.Picture)
		}
		for _, pseudo := range []*html.Node{c.Before, c.After, c.FirstLetter, c.Marker} {
			if pseudo != nil {
				own := p.Styles[pseudo]
				layers(&own)
				for child := range pseudo.ChildNodes() {
					visit(child, p.Styles[child].Picture)
				}
			}
		}
	}
}
