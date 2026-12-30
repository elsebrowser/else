package client

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

func FuzzDocumentRequest(f *testing.F) {
	for _, s := range []string{"https://example.invalid/path?q=test#heading", "https://user:pass@example.invalid/", "http://localhost:8000", "http://[::1]/", "file:///test", "%zz", "https://other.invalid"} {
		f.Add(s, "form-action 'self'")
	}
	origin, _ := url.Parse("https://example.invalid/")
	f.Fuzz(func(t *testing.T, address, csp string) {
		if len(address)+len(csp) > 8192 {
			return
		}
		req, err := newDocumentRequest(t.Context(), http.MethodGet, address, nil)
		if err != nil {
			return
		}
		if req.URL.User != nil || req.URL.Scheme != "https" && !weburl.LocalHTTP(req.URL) {
			t.Fatal("disallowed address")
		}
		if strings.ContainsAny(DisplayURL(address), "?#") {
			t.Fatal("query or fragment in diagnostics")
		}
		var rules policy.FormActions
		rules.Add(csp)
		if rules.Allows(origin, req.URL) && !weburl.SameOrigin(origin, req.URL) {
			t.Fatal("cross-origin form action")
		}
	})
}
