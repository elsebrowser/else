package graphics

import (
	"context"
	"crypto/sha256"
	"slices"
	"sync"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/webfont"
)

// Session belongs to one tab's serial navigation loop. Painters retain their
// own references to immutable font data, never the cache or its eviction state.
type Session struct {
	Hints memo.Hints
	fonts []cachedFont // least recently used first
	bytes int
}

const maxCachedFonts = 32
const maxCachedFontBytes = 16 << 20

type cachedFont struct {
	origin, media string
	digest        [sha256.Size]byte
	face          *typography.WebFont
	size          int
}

func (s *Session) ClearFonts() { s.fonts = nil; s.bytes = 0 }

// Only look up bytes already approved by the page loader. Font URLs may
// change content, and an HTTP cache hit still needs a fresh page budget.
func (s *Session) font(origin string, doc *content.Document, remaining *int) *typography.WebFont {
	if s == nil || origin == "" {
		return webfont.Parse(doc, remaining)
	}
	digest := sha256.Sum256(doc.Body)
	for i, v := range s.fonts {
		if v.digest != digest || v.media != doc.MediaType || v.origin != origin {
			continue
		}
		limit := min(*remaining, webfont.MaxDecodedBytes)
		if v.size > limit || doc.MediaType == "font/woff2" && !webfont.FitsWOFF2(doc.Body, limit) {
			return nil
		}
		*remaining -= v.size
		copy(s.fonts[i:], s.fonts[i+1:])
		s.fonts[len(s.fonts)-1] = v
		return v.face
	}
	before := *remaining
	face := webfont.Parse(doc, remaining)
	s.rememberFont(cachedFont{origin, doc.MediaType, digest, face, before - *remaining})
	return face
}

func (s *Session) rememberFont(v cachedFont) {
	if v.face == nil || v.size <= 0 || v.size > maxCachedFontBytes {
		return
	}
	for len(s.fonts) >= maxCachedFonts || s.bytes+v.size > maxCachedFontBytes {
		s.bytes -= s.fonts[0].size
		s.fonts = slices.Delete(s.fonts, 0, 1)
	}
	s.fonts = append(s.fonts, v)
	s.bytes += v.size
}

// warmFonts decodes the first prefetched WOFF2 files in a fresh renderer.
// Read replies on the owner. Each worker gets a private share of the byte
// budget. Normal font selection still applies faces and charges their actual
// sizes in CSS order, including fallback sources and cache hits.
func (b *decodeBudget) warmFonts(ctx context.Context, r Loader, tasks resourceBatch) {
	s := b.session
	if s == nil || len(s.fonts) != 0 || b.origin == "" || len(tasks) < 2 || tasks[1].kind != resource.Font {
		return
	}
	if _, ok := r.(batchLoader); !ok {
		return
	}
	limit := min(b.fonts/decodeWorkers, webfont.MaxDecodedBytes)
	var workers sync.WaitGroup
	var ready [decodeWorkers]cachedFont
	seen := make(map[[sha256.Size]byte]bool)
	for i, t := range tasks[:min(len(tasks), decodeWorkers)] {
		if t.kind != resource.Font || t.u == nil || t.u.Scheme == "data" || ctx.Err() != nil {
			break
		}
		doc := r.Load(ctx, t.u, resource.Font)
		if doc == nil || doc.MediaType != "font/woff2" || !webfont.FitsWOFF2(doc.Body, limit) {
			break
		}
		digest := sha256.Sum256(doc.Body)
		if seen[digest] {
			continue
		}
		seen[digest] = true
		job := &ready[i]
		job.origin, job.media, job.digest = b.origin, doc.MediaType, digest
		workers.Go(func() {
			remaining := limit
			job.face = webfont.Parse(doc, &remaining)
			job.size = limit - remaining
		})
	}
	workers.Wait()
	for _, v := range ready {
		s.rememberFont(v)
	}
}
