package client

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/policy/csp"
)

func TestResponseHeaderValidity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields http.Header
		valid  bool
	}{
		{"token and bytes", http.Header{"X-Valid_1": {"a\tb\x80", ""}}, true},
		{"empty name", http.Header{"": {"data"}}, false},
		{"space in name", http.Header{"Bad Name": {"data"}}, false},
		{"line break", http.Header{"X-Test": {"ok", "bad\r\nvalue"}}, false},
		{"nul", http.Header{"X-Test": {"\x00"}}, false},
		{"delete", http.Header{"X-Test": {"\x7f"}}, false},
		{"length", http.Header{"Content-Length": {"0005"}}, true},
		{"same length", http.Header{"Content-Length": {"5", "5"}}, true},
		{"mixed case conflict", http.Header{"Content-Type": {"text/plain"}, "content-type": {"text/html"}}, false},
		{"length conflict", http.Header{"Content-Length": {"5", "6"}}, false},
		{"negative length", http.Header{"Content-Length": {"-1"}}, false},
		{"empty length", http.Header{"Content-Length": {""}}, false},
		{"length overflow", http.Header{"Content-Length": {"9223372036854775808"}}, false},
		{"quoted comma", http.Header{"Content-Disposition": {`attachment; filename="a,b"`}}, true},
		{"multiple cookies", http.Header{"Set-Cookie": {"one=1", "two=2"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkFields(tc.fields); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, err=%v", tc.valid, err)
			}
		})
	}
}

func TestReplayedHeaderCase(t *testing.T) {
	h := http.Header{"content-type": {"text/plain"}, "x-extra": {strings.Repeat("a", int(MaxResponseHeaderBytes)-len("content-type: text/plain\r\nx-extra: \r\n"))}}
	if err := checkFields(h); err != nil || h.Get("Content-Type") != "text/plain" || h.Get("X-Extra") == "" {
		t.Fatalf("header normalization: %v", err)
	}
}

func TestResponseHeaderSemantics(t *testing.T) {
	policies := []string{"script-src 'none'", "connect-src 'none'"}
	links := []string{"</one>; rel=preload", "</two>; rel=preload"}
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(proto, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Proto != proto {
					t.Errorf("got %s", r.Proto)
				}
				h := w.Header()
				h.Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/type":
					h.Add("Content-Type", "text/plain")
				case "/disposition":
					h.Add("Content-Disposition", "inline")
					h.Add("Content-Disposition", "attachment")
				case "/location":
					h.Add("Location", "/one")
					h.Add("Location", "/two")
					w.WriteHeader(302)
					return
				case "/one", "/two":
					t.Error("followed ambiguous redirect")
				case "/ok":
					for _, v := range policies {
						h.Add("Content-Security-Policy", v)
					}
					for _, v := range links {
						h.Add("Link", v)
					}
					h.Set("Trailer", "X-Result")
					io.WriteString(w, "ok")
					h.Set("X-Result", "done")
					return
				}
				io.WriteString(w, "data")
			}))
			srv.EnableHTTP2 = proto == "HTTP/2.0"
			srv.StartTLS()
			defer srv.Close()
			c := testClient(srv)
			for _, path := range []string{"/type", "/disposition", "/location"} {
				if _, err := c.Fetch(srv.URL + path); err == nil {
					t.Errorf("accepted %s", path)
				}
			}
			doc, err := c.Fetch(srv.URL + "/ok")
			if err != nil || string(doc.Body) != "ok" || !slices.Equal(doc.Policies, policies) || !slices.Equal(doc.Links, links) {
				t.Fatalf("valid response: %v, policies %v links %v", err, doc.Policies, doc.Links)
			}
			p := csp.Parse(doc.Policies)
			if p.Script(doc.URL, doc.URL, "", false) || p.Connect(doc.URL, doc.URL) {
				t.Fatal("lost a policy")
			}
		})
	}
}

func TestCredentialedFetchHeaders(t *testing.T) {
	origin, _ := url.Parse("https://www.example.com/")
	target, _ := url.Parse("https://api.example.com/")
	r := New().Resources(origin)
	defer r.Close()
	for _, tc := range []struct {
		allow []string
		valid bool
	}{
		{[]string{"true"}, true}, {nil, false}, {[]string{"True"}, false}, {[]string{"true", "false"}, false}, {[]string{"true", "true"}, false},
	} {
		r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
			h := http.Header{"Access-Control-Allow-Origin": {"https://www.example.com"}, "Access-Control-Allow-Credentials": tc.allow}
			return &http.Response{Request: req, StatusCode: 200, Header: h, Body: http.NoBody}, nil
		})
		if got := r.SendWithCredentials(t.Context(), "GET", target, nil, nil, "include"); (got != nil) != tc.valid {
			t.Errorf("credentials %v accepted=%v", tc.allow, got != nil)
		}
	}
}

func TestResponsePoliciesAfterRevalidation(t *testing.T) {
	policies := []string{"script-src 'none'", "connect-src 'none'"}
	c := New()
	calls := 0
	c.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := http.Header{"Content-Type": {"text/html"}, "Cache-Control": {"max-age=60"}}
		h.Set("ETag", `"one"`)
		if calls == 1 {
			h.Set("Content-Security-Policy", "default-src 'self'")
			return &http.Response{Request: req, StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader("page")), ContentLength: 4}, nil
		}
		if req.Header.Get("If-None-Match") != `"one"` {
			t.Fatal("missing validator")
		}
		for _, v := range policies {
			h.Add("Content-Security-Policy", v)
		}
		return &http.Response{Request: req, StatusCode: 304, Header: h, Body: http.NoBody}, nil
	})
	for i, reload := range []bool{false, true, false} {
		c.SetCache(true, reload)
		doc, err := c.Fetch("https://localhost/")
		if err != nil || string(doc.Body) != "page" || i > 0 && !slices.Equal(doc.Policies, policies) {
			t.Fatalf("load %d: %v, policies %v", i, err, doc.Policies)
		}
	}
	if calls != 2 {
		t.Fatalf("got %d requests", calls)
	}
}

func TestMalformedHeaderRejectedBeforeConsumption(t *testing.T) {
	for _, encoding := range []string{"identity", "gzip"} {
		t.Run(encoding, func(t *testing.T) {
			src := &decoderSource{Reader: strings.NewReader("unused")}
			c := New()
			c.SetCache(true, false)
			c.OnResponse = func(*http.Response) { t.Error("published invalid headers") }
			c.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
				h := http.Header{"Content-Type": {"text/plain"}, "Content-Encoding": {encoding}, "Content-Length": {"invalid-private-value"}}
				return &http.Response{Request: req, StatusCode: 200, Header: h, Body: src, ContentLength: -1}, nil
			})
			_, err := c.Fetch("https://localhost/")
			if err == nil || strings.Contains(err.Error(), "private-value") || src.closes != 1 || src.Len() != 6 || len(c.cache.entries) != 0 {
				t.Fatalf("err=%v closes=%d remaining=%d", err, src.closes, src.Len())
			}
		})
	}
}
