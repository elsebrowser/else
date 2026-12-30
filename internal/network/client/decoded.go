package client

import (
	"image"
	"weak"

	"github.com/elsebrowser/else/internal/lib/content"
)

// A reference names a specific response, not just its URL. Replacing or
// evicting the entry invalidates all its references. An open page need not
// keep a discarded tab cache alive.
type cacheRef struct {
	cache weak.Pointer[httpCache]
	key   cacheKey
}

// Pixels have their own budget so a large picture cannot evict the
// stylesheets or the encoded responses needed for later navigations.
const maxDecodedBytes = 32 << 20

type decodedImage struct {
	img          image.Image
	width, bytes int
}

func (ref *cacheRef) Lookup(width int) image.Image {
	c := ref.cache.Value()
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.entries[ref.key]; e != nil && e.ref == ref && e.decoded.width == width {
		return e.decoded.img
	}
	return nil
}

func (ref *cacheRef) Store(width int, img image.Image) {
	c := ref.cache.Value()
	if c == nil || img == nil || ref.key.kind != "Image" && ref.key.kind != "SharedImage" {
		return
	}
	if _, blank := img.(content.Blank); blank {
		return
	}
	size := content.Kept(img)
	if !content.Fits(size, content.MaxImagePixels) {
		return
	}
	cost := 4 * size.X * size.Y
	switch v := img.(type) {
	case *image.RGBA64, *image.NRGBA64:
		cost *= 2
	case *image.YCbCr:
		cost = cap(v.Y) + cap(v.Cb) + cap(v.Cr)
	case *image.NYCbCrA:
		cost = cap(v.Y) + cap(v.Cb) + cap(v.Cr) + cap(v.A)
	}
	if cost > maxDecodedBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[ref.key]
	if e == nil || e.ref != ref {
		return
	}
	c.decodedBytes -= e.decoded.bytes
	e.decoded = decodedImage{}
	for c.decodedBytes+cost > maxDecodedBytes {
		var oldest *cacheEntry
		for _, other := range c.entries {
			if other.decoded.img != nil && (oldest == nil || other.used < oldest.used) {
				oldest = other
			}
		}
		c.decodedBytes -= oldest.decoded.bytes
		oldest.decoded = decodedImage{}
	}
	e.decoded = decodedImage{img, width, cost}
	c.decodedBytes += cost
}

func (c *Client) ClearDecodedImages() {
	if h := c.cache; h != nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, entry := range h.entries {
			entry.decoded = decodedImage{}
		}
		h.decodedBytes = 0
	}
}
