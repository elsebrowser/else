package session

import (
	"bytes"
	"crypto/sha256"
	"sync"
	"weak"

	"github.com/elsebrowser/else/internal/lib/memo"
)

// SourcePool deduplicates immutable HTML already fetched by each tab.
// The index alone keeps no response alive. Never share page state or headers.
type SourcePool struct {
	mu     sync.Mutex
	bodies memo.Cache[LayoutKey, weak.Pointer[[]byte]]
}

func (p *SourcePool) Clear() {
	p.mu.Lock()
	p.bodies = nil
	p.mu.Unlock()
}

// ShareSource runs after commit. Only cookie-free, history-eligible GET
// responses can participate. A key match alone cannot supply any bytes.
func (s *Session) ShareSource(p *SourcePool, key LayoutKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cursor < 0 || s.page == nil || s.page.FromForm || s.page.MediaType != "text/html" {
		return
	}
	doc := s.history[s.cursor].Source
	if doc == nil || doc.HistoryCookies != sha256.Sum256(nil) || len(doc.Body) == 0 || doc.URL == nil ||
		doc.URL.Scheme != "https" || doc.URL.User != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if prior := p.bodies[key].Value(); prior != nil && prior != &doc.Body && bytes.Equal(*prior, doc.Body) {
		doc.Body = (*prior)[:len(*prior):len(*prior)]
		s.page.Source = doc.Body
	}
	p.bodies.Put(key, weak.Make(&doc.Body), historyLimit)
}
