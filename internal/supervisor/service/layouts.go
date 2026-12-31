package service

import (
	"context"
	"slices"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/network/client"
)

const (
	layoutBudget = 320 << 20
	// Leave room in the eight-worker launcher for the current and next
	// renderers, scripts, image decoding and a movie decoder.
	maxSavedLayouts = 3
	rendererPixels  = 48_000_000
)

// Oldest first. Taking a layout moves it back to the active slot, outside
// the inactive budget. It becomes the newest entry when we leave it again.
type layoutCache []savedLayout

type savedLayout struct {
	visit    *session.Snapshot
	renderer *child
	bytes    int64
}

func (cache *layoutCache) clear() { cache.trim(0, 0) }

func (cache *layoutCache) trim(count int, budget int64) {
	for _, entry := range *cache {
		budget -= entry.bytes
	}
	for len(*cache) > count || budget < 0 {
		oldest := (*cache)[0]
		*cache = slices.Delete(*cache, 0, 1)
		budget += oldest.bytes
		oldest.renderer.close()
	}
}

func (cache *layoutCache) save(ctx context.Context, c *child, v *session.Snapshot) {
	c.leave()
	// Tile replies have drained. Release painting scratch and sample the
	// renderer once, without polling or forcing GC on the navigation path.
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, c.kill)
	defer stop()
	if err := c.sendTile("park", ipc.Request{}); err != nil {
		c.close()
		return
	}
	reply, _, err := c.pipe.Receive(1024, 0)
	if !stop() || err != nil || reply.Type != "parked" || reply.Serial != c.serial || reply.MemoryBytes == 0 || reply.MemoryBytes > layoutBudget {
		c.close()
		return
	}
	// Also charge the source, resource bodies and decoded pixels on our side,
	// even if the HTTP cache shares some of that memory.
	size := int64(reply.MemoryBytes) + int64(len(v.Page.Source)) + client.MaxResourceBytes - c.remaining + 4*int64(rendererPixels-c.pixels)
	if size > layoutBudget {
		c.close()
		return
	}
	cache.trim(maxSavedLayouts-1, layoutBudget-size)
	*cache = append(*cache, savedLayout{v, c, size})
}

func (t *tab) lookupLayout(ctx context.Context, matches func(*session.Snapshot) bool) *session.Snapshot {
	r := t.request
	if !r.Native {
		return nil
	}
	history := r.Action == "back" || r.Action == "forward"
	ineligible := func(c *child, v *session.Snapshot) string {
		if v == nil {
			return "no saved document"
		}
		if !matches(v) {
			return "document policy or cookies changed"
		}
		if c.disableJavaScript != r.DisableJavaScript || c.trustedFontsOnly != r.TrustedFontsOnly || c.scriptRestrictions != r.ScriptRestrictions {
			return "settings changed"
		}
		if v.Page.MediaType == "text/html" && !slices.Equal(c.userCSS, userStyles(r, v.Page.URL)) {
			return "user styles changed"
		}
		if history {
			return ""
		}
		if c.invalidated != "" {
			return c.invalidated
		}
		if c.resources == nil {
			return "no saved resources"
		}
		if c.view.Width == 0 || c.view != r.View() {
			return "view changed"
		}
		return ""
	}
	// Reload checks the active entry first. Only it can keep native tiles.
	if c := t.current; r.Action == "reload" && c != nil && c.layout != 0 {
		v := t.session.Snapshot(r.PreviousTop, c.layoutKey)
		t.reloadMiss = ineligible(c, v)
		if t.reloadMiss == "" {
			var ok bool
			t.checked, ok = c.resources.Revalidate(ctx)
			if ok {
				return v
			}
			t.reloadMiss = "resource validation failed"
			return nil
		}
	}
	for i := len(t.layouts) - 1; i >= 0; i-- {
		entry := t.layouts[i]
		v, c := entry.visit, entry.renderer
		if ineligible(c, v) != "" {
			continue
		}
		if history {
			r.Top, r.Initial = v.Top, false
		} else {
			var ok bool
			t.checked, ok = c.resources.Revalidate(ctx)
			if !ok {
				return nil
			}
		}
		t.layouts = slices.Delete(t.layouts, i, i+1)
		f, _, err := c.call(ctx, r, &content.Document{URL: v.Page.URL}, nil)
		if err != nil || f.h.Type == "error" {
			c.close()
			return nil
		}
		if history {
			f.h.Target = min(r.Top, max(0, f.h.DocumentHeight-r.Viewport))
		}
		// Child-local layout IDs cannot authorize tiles from the page we left.
		c.layout = 0
		t.candidate, t.first, t.restored = c, f, history
		t.fromCache = true
		return v
	}
	return nil
}

// Compare only the keys already computed for navigation. Never expose
// a URL, response body, cookie or hash to the diagnostics panel.
func (t *tab) reloadResult(active bool) string {
	if active || t.fromCache {
		return "hit"
	}
	if old, next := t.current, t.candidate; old != nil && next != nil {
		if old.layoutKey.URL != next.layoutKey.URL {
			return "miss · URL changed"
		}
		if old.layoutKey.Body != next.layoutKey.Body {
			return "miss · HTML changed"
		}
	}
	if t.reloadMiss != "" {
		return "miss · " + t.reloadMiss
	}
	return "miss · no eligible layout"
}
