package session

import (
	"crypto/sha256"
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/content"
)

func TestSharedSource(t *testing.T) {
	var pool SourcePool
	newPage := func(text string) *Session {
		u, _ := url.Parse("https://example.test/article")
		doc := &content.Document{URL: u, MediaType: "text/html", Body: []byte(text), HistoryCookies: sha256.Sum256(nil)}
		s := &Session{page: &document.Page{Source: doc.Body, MediaType: doc.MediaType}, history: make([]entry, 1)}
		s.history[0].Source = doc
		return s
	}
	a, b := newPage("original"), newPage("original")
	key := KeyFor(a.history[0].Source)
	a.ShareSource(&pool, key)
	b.ShareSource(&pool, key)
	if &a.page.Source[0] != &b.page.Source[0] || &b.page.Source[0] != &b.history[0].Source.Body[0] || a.history[0].Source == b.history[0].Source {
		t.Fatal("only immutable bytes should be shared")
	}
	for _, hash := range [][32]byte{{}, sha256.Sum256([]byte("cookie"))} {
		c := newPage("original")
		c.history[0].Source.HistoryCookies = hash
		c.ShareSource(&pool, key)
		if &c.page.Source[0] == &b.page.Source[0] {
			t.Fatal("shared an ineligible source")
		}
	}
	changed := newPage("modified")
	changed.ShareSource(&pool, key)
	if string(changed.page.Source) != "modified" {
		t.Fatal("trusted hash without checking body")
	}
	pool.Clear()
	if len(pool.bodies) != 0 {
		t.Fatal("index survived pressure")
	}
}
