package client

import (
	"crypto/sha512"
	"encoding/base64"
	"sync"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// SHA-384 of the decoded release files. Only pin immutable URLs. A digest
// never authorizes a new origin, even when two publishers serve identical JS.
const jquery371 = "1H217gwSVyLSIfaLxHbE7dRb3v4mYCKbpQvzx0cegeju1MVsGrX5xXxAvs/HgeFs"

type scriptEntry struct{ name, digest string }

var scriptCatalogue = map[string]scriptEntry{
	// jquery/jquery tag 3.7.1 dist/jquery.min.js, checked against the SRI
	// published at releases.jquery.com/jquery/ and api.cdnjs.com.
	"https://code.jquery.com/jquery-3.7.1.min.js":                       {"jQuery 3.7.1", jquery371},
	"https://cdnjs.cloudflare.com/ajax/libs/jquery/3.7.1/jquery.min.js": {"jQuery 3.7.1", jquery371},
	// OwlCarousel2/OwlCarousel2 tag 2.3.4 dist/owl.carousel.min.js,
	// checked against the SHA-512 SRI at api.cdnjs.com.
	"https://cdnjs.cloudflare.com/ajax/libs/OwlCarousel2/2.3.4/owl.carousel.min.js": {"Owl Carousel 2.3.4", "l/y5WJTphApmSlx76Ev6k4G3zxu/+19CVvn9OTKI7gs4Yu5Hm8mjpdtdr5oyhnNo"},
	// https://github.com/twbs/bootstrap/blob/v5.3.3/hugo.yml
	"https://cdn.jsdelivr.net/npm/bootstrap@5.3.3/dist/js/bootstrap.bundle.min.js": {"Bootstrap 5.3.3 bundle", "YvpcrYf0tY3lHB60NNkmXc5s9fDVZLESaAA55NDzOxhy9GkcIdslK1eN7N6jIeHz"},
	// https://getbootstrap.com/docs/5.3/getting-started/introduction/
	"https://cdn.jsdelivr.net/npm/bootstrap@5.3.9/dist/js/bootstrap.bundle.min.js": {"Bootstrap 5.3.9 bundle", "WyOxWvTyr1QaMPfiPJSv76iReVthorl5uWlFtZPyK0IEB0hGzo9y5Bp9mYanr8Bu"},
	"https://cdn.jsdelivr.net/npm/bootstrap@5.3.9/dist/js/bootstrap.min.js":        {"Bootstrap 5.3.9", "89aa4glufciPv46aKltztWQEmk+Tu9W2RhzXr6VcnUUEub7F8+06RcL2RYLCOHUq"},
}

func (c *Client) SetScriptCache(dir string) { c.scriptDir = dir }

// Resource requests run in parallel on copies of the tab client.
type libraryCounters struct {
	mu     sync.Mutex
	totals ipc.LibraryStats
}

func (s *libraryCounters) record(t *scriptTransfer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.pin.digest != "" {
		if !t.matched {
			s.totals.Blocked++
			return
		}
		s.totals.Verified++
	}
	if !t.cached {
		s.totals.Downloaded++
		return
	}
	if t.revalidated {
		s.totals.Revalidated++
	} else {
		s.totals.Reused++
	}
	s.totals.SavedBytes += t.encoded
}

// TakeLibraryStats reports each load once, even when a page is redrawn.
func (c *Client) TakeLibraryStats() *ipc.LibraryStats {
	s := c.libraryStats
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.totals == (ipc.LibraryStats{}) {
		return nil
	}
	delta := s.totals
	s.totals = ipc.LibraryStats{}
	return &delta
}

// One exchange, including its optional catalogue pin. The observer publishes
// the row on body close, after the resource checks have completed.
type scriptTransfer struct {
	pin                        scriptEntry
	encoded                    int64
	cached, revalidated        bool
	checked, matched, complete bool
}

// A cacheable body is checked before publication. Uncacheable responses
// and hits go through the same check in the loader.
func (t *scriptTransfer) check(body []byte) bool {
	if t == nil || t.pin.digest == "" {
		return true
	}
	if !t.checked {
		sum := sha512.Sum384(body)
		t.checked = true
		t.matched = base64.StdEncoding.EncodeToString(sum[:]) == t.pin.digest
	}
	return t.matched
}

func (t *scriptTransfer) describe(info *RequestInfo) {
	if t == nil || !t.complete {
		return
	}
	info.Library = t.pin.name
	if t.checked && !t.matched {
		info.Error = "Script blocked: SHA-384 mismatch"
		return
	}
	if t.cached {
		saved := t.encoded
		info.LibrarySavedBytes = &saved
		info.ScriptRevalidated = t.revalidated
	}
}
