package graphics

import (
	"context"
	"net/url"
	"slices"

	"github.com/elsebrowser/else/internal/lib/resource"
)

// Sort only the network requests. Apply decoded results in document order so
// changing a transfer's priority cannot reorder CSS or fallback font faces.
type task struct {
	u           *url.URL
	kind        resource.ResourceKind
	priority    int
	apply       Finish
	decodeAhead bool // ordinary external image with a cached LoadImage reply
}

type resourceBatch []task

func (b resourceBatch) run(ctx context.Context, loader Loader, decoder *imageDecoder, slots int) bool {
	if ctx.Err() != nil {
		return false
	}
	next := len(b)
	if r, ok := loader.(batchLoader); ok && len(b) > 1 {
		var queue []task
		for _, t := range b {
			if t.kind == resource.Font {
				if slots <= 0 {
					continue
				}
				slots--
			}
			queue = append(queue, t)
		}
		slices.SortStableFunc(queue, func(a, b task) int { return b.priority - a.priority })
		transfers := make([]resource.Transfer, 0, len(queue))
		for _, t := range queue {
			if t.u != nil && t.u.Scheme == "data" {
				continue // it is already here
			}
			transfers = append(transfers, resource.Transfer{URL: t.u, Kind: t.kind, Pixels: *decoder.remaining})
		}
		next = 0
		if local, ok := r.(prefetchLoader); ok {
			// Overlap the first group with transfers. Leave reservations
			// after inline or distant images until those have been applied.
			var images []*url.URL
			for _, t := range b {
				if t.decodeAhead {
					images = append(images, t.u)
				} else if t.kind == resource.Image || t.kind == resource.SharedImage {
					break
				}
				next++
			}
			decoder.prefetch(ctx, local, transfers, images)
		} else {
			r.Prefetch(ctx, transfers)
		}
	}
	changed := false
	// Keep the requests for fonts and the pixel charges of inline images
	// in order. Only read ahead across consecutive image tasks.
	for i, t := range b {
		if ctx.Err() != nil {
			break
		}
		if i >= next && t.decodeAhead {
			next = i + 1
			for next < len(b) && b[next].decodeAhead {
				next++
			}
			if next-i > 1 {
				decoder.decodeCached(ctx, loader, b[i:next])
			}
		}
		if ctx.Err() != nil {
			break
		}
		if t.apply(ctx) {
			changed = true
		}
	}
	return changed
}

type resourcePlan struct {
	decoder           *imageDecoder
	eager, deferred   resourceBatch
	slots             func() int
	afterFonts        func()
	fontsChanged      bool
	fonts             []func()
	earlyFonts        []resource.Transfer
	view              viewport
	hints             map[hintKey]int
	staged            bool
	progressiveImages bool
	smallImages       bool
}

func (p *resourcePlan) add(t task, deferLoad bool) {
	if t.u != nil {
		if pr, ok := p.hints[hintKey{t.kind, t.u.String()}]; ok {
			t.priority = pr
			deferLoad = pr < 0
		}
	}
	// Preloads and explicitly high priority images stay in the first pass.
	progressive := p.progressiveImages && t.kind == resource.Image && t.u != nil && t.u.Scheme != "data" && t.priority < 3
	if p.staged && deferLoad || progressive {
		p.deferred = append(p.deferred, t)
	} else {
		p.eager = append(p.eager, t)
	}
}
