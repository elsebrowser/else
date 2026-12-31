package service

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

const (
	layoutBudget = rendererpipe.LayoutBudget
	// Leave room in the eight-worker launcher for the current and next
	// renderers, scripts, image decoding and a movie decoder.
	maxSavedLayouts = 3
	rendererPixels  = 48_000_000
)

// Parked renderers stay with their tab. Flat snapshots are available to
// all eligible tabs and charged against the same application budget.
type layoutPool struct {
	sources      session.SourcePool
	mu           sync.Mutex
	idle         []savedLayout
	displays     []displayEntry
	displayBytes int64
	epoch        uint64
	bytes        int64 // parked renderers and shared displays
	active       int64 // current layouts, protected from cache eviction
}

type layoutCache struct {
	pool   *layoutPool
	active int64
}

// Only the owning tab updates its charge. Release it on replacement,
// discard and disconnect, even if the renderer has already exited.
func (cache *layoutCache) charge(size int64) {
	p := cache.pool
	if p == nil || size == cache.active {
		return
	}
	p.mu.Lock()
	p.active += size - cache.active
	cache.active = size
	p.rebalance(nil)
}

// Active layouts may exceed the target. Only the host knows which tabs
// are visible and safe to discard. Never evict a worker from under a call.
func (p *layoutPool) available() int64 { return max(0, layoutBudget-p.active) }

func (c *child) layoutBytes(source int, memory uint64) int64 {
	// Bound the worker's report before converting or adding supervisor costs.
	return int64(min(memory, layoutBudget)) + int64(source) + client.MaxResourceBytes - c.remaining + 4*int64(rendererPixels-c.pixels)
}

type savedLayout struct {
	owner    *layoutCache
	visit    *session.Snapshot
	renderer *child
	bytes    int64
}

// Never hold the pool lock across cookie lookups, worker I/O or teardown.
func (cache *layoutCache) entries() []savedLayout {
	p := cache.pool
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []savedLayout
	for _, e := range p.idle {
		if e.owner == cache {
			out = append(out, e)
		}
	}
	return out
}

// A lookup can race pressure or another tab parking a page. Claim the
// renderer before touching its resource client or sending commands.
func (p *layoutPool) take(entry savedLayout) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.Index(p.idle, entry)
	if i < 0 {
		return false
	}
	p.idle = slices.Delete(p.idle, i, i+1)
	p.bytes -= entry.bytes
	return true
}

func (cache *layoutCache) clear() { cache.trim(0) }
func (cache *layoutCache) trim(limit int) {
	if cache.pool != nil {
		cache.pool.update(cache, limit, savedLayout{})
	}
}

// A nil owner trims every tab. Active and claimed workers are never in idle.
func (p *layoutPool) update(owner *layoutCache, limit int, add savedLayout) {
	p.mu.Lock()
	if add.renderer != nil {
		p.idle = append(p.idle, add)
		p.bytes += add.bytes
	}
	count := 0
	for _, e := range p.idle {
		if owner == nil || e.owner == owner {
			count++
		}
	}
	var victims []*child
	p.idle = slices.DeleteFunc(p.idle, func(e savedLayout) bool {
		if count <= limit || owner != nil && e.owner != owner {
			return false
		}
		count--
		p.bytes -= e.bytes
		victims = append(victims, e.renderer)
		return true
	})
	p.rebalance(victims)
}

// Called with mu held. Drop flat snapshots first and close workers unlocked.
func (p *layoutPool) rebalance(victims []*child) {
	p.trimDisplays()
	for p.bytes > p.available() {
		oldest := p.idle[0]
		p.bytes -= oldest.bytes
		victims = append(victims, oldest.renderer)
		p.idle = slices.Delete(p.idle, 0, 1)
	}
	p.mu.Unlock()
	for _, c := range victims {
		c.close()
	}
}

func (cache *layoutCache) save(ctx context.Context, c *child, v *session.Snapshot) {
	c.leave()
	// Tile replies have drained. Release painting scratch and sample the
	// memory the renderer still holds before admitting it to the pool.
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
	size := c.layoutBytes(len(v.Page.Source), reply.MemoryBytes)
	if size > layoutBudget {
		c.close()
		return
	}
	if cache.pool == nil {
		cache.pool = new(layoutPool)
	}
	cache.pool.update(cache, maxSavedLayouts, savedLayout{cache, v, c, size})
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
		if c.disableJavaScript != scriptsDisabled(r, v.Page.URL) || c.trustedFontsOnly != r.TrustedFontsOnly || c.scriptRestrictions != r.ScriptRestrictions {
			return "settings changed"
		}
		if v.Page.MediaType == "text/html" && !slices.Equal(c.userCSS, userStyles(r, v.Page.URL)) {
			return "user styles changed"
		}
		if history {
			return ""
		}
		if c.declared != nil && (c != t.current || r.Action != "reload" || c.scripts == nil) {
			return "JavaScript requested"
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
			if c.scripts != nil {
				// The fresh startup fetches scripts and sheets under the new
				// navigation's policy. Validate their actual responses before reuse.
				t.scriptReload = true
				t.reloadMiss = "JavaScript changed document"
				return nil
			}
			var ok bool
			t.checked, ok = c.resources.Revalidate(ctx)
			if ok {
				return v
			}
			t.reloadMiss = "resource validation failed"
			return nil
		}
	}
	for _, entry := range slices.Backward(t.layouts.entries()) {
		v, c := entry.visit, entry.renderer
		if ineligible(c, v) != "" || !t.layouts.pool.take(entry) {
			continue
		}
		if history {
			r.Top, r.Initial = v.Top, false
		} else {
			var ok bool
			t.checked, ok = c.resources.Revalidate(ctx)
			if !ok {
				c.close()
				return nil
			}
		}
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

// Explain the decision after navigation has finished. Never expose
// a URL, response body, cookie or hash to the diagnostics panel.
func (t *tab) reloadResult(active bool, previous []byte) string {
	if active || t.fromCache {
		return "hit"
	}
	if old, next := t.current, t.candidate; old != nil && next != nil {
		if old.layoutKey.URL != next.layoutKey.URL {
			return "miss · URL changed"
		}
		if old.layoutKey.Body != next.layoutKey.Body {
			if page := t.session.Page(); len(previous) > 0 && page != nil && page.MediaType == "text/html" && !page.FromForm {
				return "miss · HTML changed · " + htmlChange(previous, page.Source)
			}
			return "miss · HTML changed"
		}
	}
	if t.reloadMiss != "" {
		return "miss · " + t.reloadMiss
	}
	return "miss · no eligible layout"
}

// Diagnostic only. A changed time label still invalidates a layout.
var relativeTime = regexp.MustCompile(`^>[0-9]+ (second|minute|hour|day|week|month|year)s? ago<`)

// Skip pairs of differing relative times to find the first other difference.
// Match complete labels, with bounded lookbehind and no copies of either page.
func htmlChange(before, after []byte) string {
	old, next := before, after
	labels := 0
	for {
		i := 0
		for i < len(old) && i < len(next) && old[i] == next[i] {
			i++
		}
		if i == len(old) && i == len(next) {
			return fmt.Sprintf("only relative times changed (%d)", labels)
		}
		start := max(0, i-32)
		if j := bytes.LastIndexByte(old[start:i], '>'); j >= 0 {
			start += j
			a := relativeTime.Find(old[start:min(len(old), start+32)])
			b := relativeTime.Find(next[start:min(len(next), start+32)])
			if len(a) > i-start && len(b) > i-start {
				old, next = old[start+len(a):], next[start+len(b):]
				labels++
				continue
			}
		}
		offset := len(after) - len(next) + i
		location := fmt.Sprintf("line %d, byte %d", 1+bytes.Count(after[:offset], []byte{'\n'}), offset+1)
		if labels > 0 {
			return fmt.Sprintf("%d relative time changes, then %s", labels, location)
		}
		return "first difference at " + location
	}
}
