package graphics

import (
	"context"
	"image"
	"iter"
	"net/url"
	"runtime"
	"sync"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/graphics/bitmap"
)

const decodeWorkers = 3

type imageDecoder struct {
	remaining *int
	width     int // of the window, in pixels of the display
	cache     map[*content.Document]image.Image
	reserved  map[*content.Document]rasterSize
	decode    func(context.Context, *content.Document, image.Point, image.Point, int) image.Image
}

type rasterSize struct {
	natural, kept image.Point
}

// A distant image still gets its pixel reservation in document order. Keep
// the dimensions until the first use that needs pixels, including another
// element or a CSS background that shares this document.
func (d *imageDecoder) image(ctx context.Context, doc *content.Document, deferPixels bool) (image.Image, bool) {
	if img, ok := d.cache[doc]; ok {
		return img, false
	}
	size, held := d.reserved[doc]
	if deferPixels && !held && doc.Pixels == nil && doc.Size.X == 0 && !content.NativeImage(doc.MediaType) {
		size.natural, size.kept, held = bitmap.Reserve(doc, d.remaining, d.width)
		if held {
			if d.reserved == nil {
				d.reserved = make(map[*content.Document]rasterSize)
			}
			d.reserved[doc] = size
		}
	}
	var img image.Image
	if held {
		if deferPixels {
			return content.NewBlank(size.natural), true
		}
		delete(d.reserved, doc)
		img = d.decode(ctx, doc, size.natural, size.kept, d.width)
	} else {
		img = decode(ctx, doc, d.remaining, d.width)
	}
	d.cache[doc] = img
	return img, false
}

func (d *imageDecoder) prefetch(ctx context.Context, r prefetchLoader, queue []resource.Transfer, images []*url.URL) {
	if len(images) == 0 {
		r.Prefetch(ctx, queue)
		return
	}
	d.parallel(ctx, len(images), func(visit func(*content.Document) bool) {
		r.PrefetchImages(ctx, queue, images, visit)
	})
}

// Read cached transfers on the owner, in the same order and with the
// same limits as LoadImage during apply. In a supervised renderer only
// the owner can read replies from the supervisor.
func (d *imageDecoder) decodeCached(ctx context.Context, r Loader, images resourceBatch) {
	d.parallel(ctx, len(images), func(visit func(*content.Document) bool) {
		for _, t := range images {
			if ctx.Err() != nil {
				return
			}
			if doc := r.LoadImage(ctx, t.u, *d.remaining); doc != nil && !visit(doc) {
				return
			}
		}
	})
}

// Reserve pixels and deduplicate on the owner before sending immutable
// data to workers. Only publish results after every worker has stopped.
func (d *imageDecoder) parallel(ctx context.Context, count int, documents iter.Seq[*content.Document]) {
	type job struct {
		doc    *content.Document
		size   image.Point
		kept   image.Point
		result image.Image
	}
	var jobs []*job
	work := make(chan *job, min(count, resource.MaxResourceRequests))
	var workers sync.WaitGroup
	// WebP decoding is CPU intensive. Use spare cores for small pictures,
	// keeping the existing limit on simultaneous large decode buffers.
	n := min(count, max(decodeWorkers, min(runtime.GOMAXPROCS(0), 6)))
	// The page budget counts retained pixels. While shrinking, workers
	// also hold full-size sources. Together they may decode as many source
	// pixels at once as the largest single supported raster.
	room := sync.NewCond(&sync.Mutex{})
	var active, pixels int
	for range n {
		workers.Go(func() {
			for j := range work {
				if ctx.Err() != nil {
					continue
				}
				area := j.size.X * j.size.Y
				// Never wait for an impossible reservation.
				if area > content.MaxShrinkPixels {
					continue
				}
				regular := j.doc.MediaType != "image/webp" || area > 1_000_000
				room.L.Lock()
				for pixels+area > content.MaxShrinkPixels || regular && active >= decodeWorkers {
					room.Wait()
				}
				pixels += area
				if regular {
					active++
				}
				room.L.Unlock()
				if ctx.Err() == nil {
					j.result = d.decode(ctx, j.doc, j.size, j.kept, d.width)
				}
				room.L.Lock()
				pixels -= area
				if regular {
					active--
				}
				room.Broadcast()
				room.L.Unlock()
			}
		})
	}
	for doc := range documents {
		if ctx.Err() != nil {
			break
		}
		if _, ok := d.cache[doc]; ok {
			continue
		}
		if doc.Size.X > 0 {
			d.cache[doc] = content.NewBlank(doc.Size)
			continue
		}
		// SVG and native decoders charge pixels during decode. Run them
		// on the owner before reserving the next raster.
		if doc.Pixels != nil || doc.MediaType == "image/svg+xml" || content.NativeImage(doc.MediaType) {
			d.cache[doc] = decode(ctx, doc, d.remaining, d.width)
			continue
		}
		held, ok := d.reserved[doc]
		size, kept := held.natural, held.kept
		if ok {
			delete(d.reserved, doc)
		} else {
			size, kept, ok = bitmap.Reserve(doc, d.remaining, d.width)
		}
		d.cache[doc] = nil
		if !ok && size.X > 0 {
			d.cache[doc] = content.NewBlank(size)
		}
		if ok {
			j := &job{doc: doc, size: size, kept: kept}
			jobs = append(jobs, j)
			work <- j
		}
	}
	close(work)
	workers.Wait()
	for _, j := range jobs {
		d.cache[j.doc] = j.result
	}
}
