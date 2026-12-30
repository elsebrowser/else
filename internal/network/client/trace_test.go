package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedirectPrivacy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Referer() != "" {
			t.Error("unexpected Referer")
		}
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/final?result=secret", 302)
		case "/bad":
			w.Header().Set("Location", "https://%zz?key=secret")
			w.WriteHeader(302)
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	c := New()
	seen := 0
	c.OnRequest = func(info RequestInfo) {
		seen++
		if strings.Contains(info.URL+info.Error, "secret") {
			t.Fatal("secret in request diagnostics")
		}
	}
	doc, err := c.Fetch(srv.URL + "/?q=secret#secret")
	if err != nil || doc.URL.RawQuery != "result=secret" || seen != 2 {
		t.Fatal("redirect failed", err)
	}
	for _, address := range []string{srv.URL + "/bad?key=secret", srv.URL + "/%zz?secret"} {
		if _, err := c.Fetch(address); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe error", err)
		}
	}
	if DisplayURL("https://user:secret@site.invalid/a?secret#secret") != "https://site.invalid/a" {
		t.Error("unsafe diagnostic URL")
	}
}
