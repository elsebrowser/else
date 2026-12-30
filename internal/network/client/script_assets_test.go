package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestScriptAssetCredentials(t *testing.T) {
	page, _ := url.Parse("https://site.example/")
	c := New()
	c.SetCookies(true, nil)
	c.SetCache(true, false)
	c.cookies.store(page, []*http.Cookie{{Name: "sid", Value: "private", Secure: true, Path: "/"}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Host != page.Host {
			t.Error("followed a foreign script-created request")
		}
		private := req.Header.Get("Cookie") == "sid=private"
		if req.URL.Path != "/style" && ((private && req.URL.Path != "/script" && req.URL.Path != "/module") || req.Header.Get("Referer") != "") {
			t.Error("sent credentials or referrer", req.URL.Path)
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		if !private {
			w.Header().Set("Set-Cookie", "sid=replaced; Secure; Path=/")
		}
		switch req.URL.Path {
		case "/redirect":
			http.Redirect(w, req, "/style", 302)
			return
		case "/away":
			http.Redirect(w, req, "https://other.example/style", 302)
			return
		case "/script", "/module":
			w.Header().Set("Content-Type", "text/javascript")
		default:
			w.Header().Set("Content-Type", "text/css")
		}
		fmt.Fprint(w, private)
	}))
	defer srv.Close()
	local, _ := url.Parse(srv.URL)
	for _, reverse := range []bool{false, true} {
		r := c.Resources(page)
		r.http.Transport = fixtureTransport{local}
		for _, anonymous := range []bool{reverse, !reverse} {
			var body string
			u := page.JoinPath("style")
			if anonymous {
				doc := r.LoadScriptAsset(t.Context(), u, Sheet, 0)
				if doc == nil {
					t.Fatal("missing anonymous sheet")
				}
				body = string(doc.Body)
			} else {
				doc := r.Load(t.Context(), u, Sheet)
				if doc == nil {
					t.Fatal("missing declared sheet")
				}
				body = string(doc.Body)
			}
			if body != fmt.Sprint(!anonymous) {
				t.Fatalf("request cache crossed credential boundary, anonymous=%v, private response=%s", anonymous, body)
			}
		}
		for _, kind := range []ResourceKind{Script, Module} {
			doc := r.Load(t.Context(), page.JoinPath(strings.ToLower(resourceNames[kind])), kind)
			if doc == nil || string(doc.Body) != "true" {
				t.Fatalf("script credentials for kind %d", kind)
			}
		}
		if doc := r.LoadScriptAsset(t.Context(), page.JoinPath("redirect"), Sheet, 0); doc == nil || string(doc.Body) != "false" {
			t.Error("redirect lost anonymous mode")
		}
		if r.LoadScriptAsset(t.Context(), page.JoinPath("away"), Sheet, 0) != nil {
			t.Error("cross-origin redirect")
		}
		r.Close()
	}
	if got := c.cookies[originKey(page)].all.Cookies(page); len(got) != 1 || got[0].Value != "private" {
		t.Fatal("anonymous response changed the session")
	}
}
