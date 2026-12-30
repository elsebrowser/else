// Package memo stores repeatable calculations. A cache belongs to a single
// owner, which chooses the key, lifetime and maximum number of entries.
package memo

import (
	"crypto/sha256"
	"encoding/hex"
)

// Cache is ready for reads and writes at its zero value. Entries should be
// small and immutable. At capacity, start fresh instead of tracking recency
// on every lookup in a hot loop.
type Cache[K comparable, V any] map[K]V

func (c *Cache[K, V]) Put(key K, value V, limit int) {
	if limit <= 0 {
		return
	}
	if *c == nil {
		*c = make(Cache[K, V])
	} else if len(*c) >= limit {
		if _, exists := (*c)[key]; !exists {
			clear(*c)
		}
	}
	(*c)[key] = value
}

// Hints are the small, content-keyed results a tab can pass to a new
// renderer. Other caches (including anything with pointers) stay local.
type Hints = Cache[string, []byte]

const (
	MaxHints     = 64
	MaxHintBytes = 2048
)

// Key separates calculations by kind, context and exact input bytes.
func Key(kind string, context [32]byte, src string) string {
	body := sha256.Sum256([]byte(src))
	data := append([]byte(kind), context[:]...)
	sum := sha256.Sum256(append(data, body[:]...))
	return hex.EncodeToString(sum[:])
}

// Valid checks the bounds before accepting hints from a renderer.
func Valid(h Hints) bool {
	if len(h) > MaxHints {
		return false
	}
	for key, value := range h {
		if len(key) != 64 || len(value) > MaxHintBytes {
			return false
		}
	}
	return true
}
