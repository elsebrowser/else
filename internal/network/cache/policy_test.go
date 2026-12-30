package cache

import (
	"net/http"
	"testing"
	"time"
)

func TestPolicy(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		control, vary string
		shared, ok    bool
	}{
		{"public, max-age=30", "", true, true},
		{"public, max-age=30", "Cookie", false, true},
		{"private, public, max-age=30", "", false, true},
		{"max-age=30, max-age=60", "", false, false},
		{"no-store, max-age=30", "", false, false},
	} {
		h := http.Header{"Cache-Control": {tc.control}, "Vary": {tc.vary}, "Age": {"5"}}
		until, shared, ok := Policy(h, now)
		if shared != tc.shared || ok != tc.ok || ok && !until.Equal(now.Add(25*time.Second)) {
			t.Errorf("%+v: got %v, shared %v, cacheable %v", tc, until, shared, ok)
		}
	}
}
