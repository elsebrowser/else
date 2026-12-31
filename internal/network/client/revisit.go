package client

import (
	"bytes"
	"context"
	"slices"
	"time"
)

// Revalidate uses the normal page loader for stale stylesheets. If a sheet
// changes, give the new renderer that loader so it consumes the response
// once, including errors, cookie changes and the page's transfer charges.
func (r *Resources) Revalidate(ctx context.Context) (*Resources, bool) {
	if !r.currentPolicy() {
		return nil, false
	}
	sheets, ok := r.staleSheets(nil)
	if !ok || len(sheets) == 0 {
		return nil, ok
	}
	next := r.client.Resources(r.origin)
	next.Policies = r.Policies
	defer next.Close()
	ctx, cancel := context.WithTimeout(ctx, ResourceTimeout)
	defer cancel()
	next.Prefetch(ctx, sheets)
	for _, sheet := range sheets {
		doc := next.Load(ctx, sheet.URL, Sheet)
		key := resourceKey{Sheet, sheet.URL.String(), ordinary}
		old := r.cache[key]
		if doc == nil || doc.HistoryCookies == [32]byte{} || doc.URL.String() != key.address ||
			next.cache[key].bytes != old.bytes || !bytes.Equal(doc.Body, old.doc.Body) {
			return next, false
		}
	}
	// Requests can change cookies or evict other assets while in flight.
	if stale, ok := r.staleSheets(next); !ok || len(stale) != 0 || ctx.Err() != nil {
		return next, false
	}
	for key, result := range next.cache {
		// The existing layout already owns these decoded stylesheet bytes.
		result.doc.Body = r.cache[key].doc.Body
		r.cache[key] = result
	}
	return next, true
}

func (r *Resources) currentPolicy() bool {
	return r.userAgent == r.client.userAgent && slices.Equal(r.filter.denyRules, r.client.DenyRules) && slices.Equal(r.ChallengeHosts, r.client.ChallengeHosts)
}

// MatchesStartup verifies scripts and styles fetched by the new worker
// and checks freshness for everything else in the retained layout.
func (r *Resources) MatchesStartup(fresh *Resources, cookies [32]byte) bool {
	fresh.Wait()
	if !r.currentPolicy() || !r.client.HistoryCookiesMatch(r.origin, cookies) {
		return false
	}
	for key, next := range fresh.cache {
		old := r.cache[key]
		if key.mode != ordinary || next.doc == nil || old.doc == nil ||
			next.doc.URL.String() != key.address || next.doc.MediaType != old.doc.MediaType ||
			next.doc.HistoryCookies == [32]byte{} || next.doc.HistoryCookies != old.doc.HistoryCookies ||
			!bytes.Equal(next.doc.Body, old.doc.Body) {
			return false
		}
	}
	stale, ok := r.staleSheets(fresh)
	return ok && len(stale) == 0
}

// Only ordinary sheets with a known request identity can be checked
// again. Other dependencies must still have their original fresh entry.
func (r *Resources) staleSheets(checked *Resources) ([]Transfer, bool) {
	c := r.client.cache
	if c == nil || r.pool != nil || len(r.cache) != MaxResourceRequests-r.remaining {
		return nil, false
	}
	var sheets []Transfer
	for key, result := range r.cache {
		doc, ref := result.doc, result.ref
		if doc == nil || key.mode != ordinary || doc.URL.String() != key.address {
			return nil, false
		}
		if checked != nil && (key.kind == Script || key.kind == Module) {
			if _, ok := checked.cache[key]; !ok {
				return nil, false
			}
			continue
		}
		if key.kind == Sheet {
			if doc.HistoryCookies == [32]byte{} {
				return nil, false
			}
			if ref == nil && originKey(r.origin) == originKey(doc.URL) && !r.client.cookiesMatch(doc.URL, doc.HistoryCookies, false) {
				return nil, false
			}
		}
		if ref != nil {
			c := ref.cache.Value()
			if c == nil || c != r.client.cache && c != r.client.SharedAssets.cache() {
				return nil, false
			}
			if ref.key != ref.key.public() && ref.key.partition == originKey(doc.URL) && !r.client.cookiesMatch(doc.URL, ref.key.cookies, false) {
				return nil, false
			}
			c.mu.Lock()
			entry := c.entries[ref.key]
			fresh := entry != nil && entry.ref == ref && time.Now().Before(entry.until)
			c.mu.Unlock()
			if fresh {
				continue
			}
		}
		if key.kind != Sheet {
			return nil, false
		}
		if checked != nil {
			if _, ok := checked.cache[key]; ok {
				continue
			}
		}
		sheets = append(sheets, Transfer{Kind: Sheet, URL: doc.URL})
	}
	return sheets, true
}
