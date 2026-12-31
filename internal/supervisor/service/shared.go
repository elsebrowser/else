package service

import (
	"crypto/sha256"
	"encoding/json"
	"hash"
	"slices"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

const sharedHit = "hit · shared"

// The supervisor chooses the identity. Workers can neither supply a key nor
// request a different document. Only opaque bytes cross renderer lifetimes.
type displayKey struct {
	document session.LayoutKey
	inputs   [32]byte
}

type displayEntry struct {
	key        displayKey
	data       []byte
	styles     [32]byte
	styleBytes int
}

type displayBind struct {
	pool            *layoutPool
	epoch           uint64
	digest          hash.Hash
	key             displayKey
	looked, offered bool
	styling         bool
	styles          [32]byte
	styleBytes      int
}

func (t *tab) displayBind(c *child, doc content.Document) *displayBind {
	r := t.request
	if t.layouts.pool == nil || !r.ShareSource || !r.Initial || !r.Native || r.Type != "layout" ||
		r.Submission != nil || r.RequiresFormContext || r.Format != "" ||
		len(r.Scrolled)+len(r.Uses)+len(r.Keys) != 0 || r.Pointer != nil || r.Time != 0 ||
		(r.Action != "load" && r.Action != "follow" && r.Action != "reload") ||
		doc.MediaType != "text/html" || doc.URL.User != nil || (doc.URL.Scheme != "https" && !weburl.LocalHTTP(doc.URL)) || doc.HistoryCookies != sha256.Sum256(nil) {
		return nil
	}
	p := t.layouts.pool
	p.mu.Lock()
	epoch := p.epoch
	p.mu.Unlock()
	d := &displayBind{pool: p, epoch: epoch, digest: sha256.New(), key: displayKey{document: c.layoutKey}}
	d.add(r.View(), r.DenyRules, r.UserAgent, doc.Policies, doc.Links, doc.Language, t.client.WrapTransport != nil)
	return d
}

func (d *displayBind) add(values ...any) {
	enc := json.NewEncoder(d.digest)
	for _, v := range values {
		if enc.Encode(v) != nil {
			d.pool = nil
			return
		}
	}
}

// One entry, consumed in two stages. The prefix needs the document and
// stylesheet responses. The display list also needs fonts and pictures.
func (d *displayBind) lookup(styles bool) []byte {
	if styles {
		d.styling = true
		copy(d.styles[:], d.digest.Sum(nil))
	} else {
		d.looked = true
		copy(d.key.inputs[:], d.digest.Sum(nil))
	}
	p := d.pool
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.epoch != d.epoch {
		return nil
	}
	for i, e := range p.displays {
		if styles {
			if e.key.document != d.key.document || e.styles != d.styles || e.styleBytes == 0 {
				continue
			}
		} else if e.key != d.key {
			continue
		}
		copy(p.displays[i:], p.displays[i+1:])
		p.displays[len(p.displays)-1] = e
		if styles {
			return e.data[:e.styleBytes]
		}
		d.offered = true
		return e.data[e.styleBytes:]
	}
	return nil
}

func (d *displayBind) store(data []byte) {
	p := d.pool
	if p == nil || d.styleBytes < 0 || d.styleBytes >= len(data) || len(data) > rendererpipe.MaxDisplay {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.epoch != d.epoch || p.bytes-p.displayBytes+int64(len(data)) > p.available() {
		return
	}
	for _, e := range p.displays {
		if e.key == d.key {
			return
		}
	}
	p.displays = append(p.displays, displayEntry{key: d.key, data: data, styles: d.styles, styleBytes: d.styleBytes})
	p.bytes += int64(len(data))
	p.displayBytes += int64(len(data))
	p.trimDisplays()
}

func (p *layoutPool) trimDisplays() {
	for len(p.displays) > 0 && (len(p.displays) > 64 || p.bytes > p.available()) {
		n := int64(len(p.displays[0].data))
		p.bytes -= n
		p.displayBytes -= n
		p.displays = slices.Delete(p.displays, 0, 1)
	}
}

func (p *layoutPool) clearDisplays() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.epoch++
	p.displays = nil
	p.bytes -= p.displayBytes
	p.displayBytes = 0
}
