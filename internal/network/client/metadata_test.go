package client

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"

	"github.com/elsebrowser/else/internal/lib/policy/csp"
)

func TestFetchMetadata(t *testing.T) {
	origin, _ := url.Parse("https://a.example.org/")
	ctx := WithNavigation(t.Context(), Navigation{Activated: true})
	for _, tc := range []struct{ kind, dest, mode string }{
		{"Document", "document", "navigate"}, {"Frame", "iframe", "navigate"},
		{"Script", "script", "no-cors"}, {"Module", "script", "cors"}, {"Fetch", "empty", "cors"},
		{"Font", "font", "cors"}, {"Stylesheet", "style", "no-cors"}, {"Image", "image", "no-cors"},
		{"SharedImage", "image", "cors"}, {"VideoSize", "video", "no-cors"}, {"Video", "video", "no-cors"},
	} {
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://b.example.org/path", nil)
		setMetadata(req, tc.kind, origin)
		h := req.Header
		site := "same-site"
		if tc.kind == "Document" {
			site = "none"
		}
		if h.Get("Sec-Fetch-Site") != site || h.Get("Sec-Fetch-Mode") != tc.mode || h.Get("Sec-Fetch-Dest") != tc.dest || h.Get("Accept-Language") != "en" || (h.Get("Upgrade-Insecure-Requests") == "1") != (tc.mode == "navigate") || (h.Get("Sec-Fetch-User") == "?1") != (tc.kind == "Document") {
			t.Errorf("%s: %v", tc.kind, h)
		}
	}
	ctx = WithNavigation(t.Context(), Navigation{Source: origin})
	req, _ := http.NewRequestWithContext(ctx, "GET", origin.String(), nil)
	req.Header.Set("Accept-Language", "fr")
	setMetadata(req, "Document", nil)
	if req.Header.Get("Sec-Fetch-Site") != "same-origin" || req.Header.Get("Sec-Fetch-User") != "" || req.Header.Get("Accept-Language") != "fr" {
		t.Error(req.Header)
	}
}

func TestDocumentRedirectMetadata(t *testing.T) {
	c := New()
	origin, _ := url.Parse("https://www.example.org/")
	ctx := WithNavigation(t.Context(), Navigation{Source: origin, Activated: true})
	hops := 0
	c.WrapTransport = func(_ string, _ http.RoundTripper) http.RoundTripper {
		return cannedTransport(func(r *http.Request) (*http.Response, error) {
			want := []string{"same-origin", "same-site", "cross-site", "cross-site"}[hops]
			if r.Header.Get("Sec-Fetch-Site") != want || r.Header.Get("Sec-Fetch-User") != "?1" {
				t.Errorf("hop %d: %v", hops, r.Header)
			}
			location := []string{"https://static.example.org/", "https://other.example.net/", "https://www.example.org/back", ""}[hops]
			hops++
			resp := &http.Response{Request: r, StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("ok"))}
			if location != "" {
				resp.StatusCode = 302
				resp.Header.Set("Location", location)
			}
			return resp, nil
		})
	}
	if _, err := c.FetchContext(ctx, origin.String()); err != nil || hops != 4 {
		t.Fatal(hops, err)
	}
}

func TestContentNegotiation(t *testing.T) {
	const body = "hello there"
	for _, encoding := range []string{"gzip", "deflate", "br"} {
		t.Run(encoding, func(t *testing.T) {
			var b bytes.Buffer
			var encoder io.WriteCloser
			switch encoding {
			case "gzip":
				encoder = gzip.NewWriter(&b)
			case "deflate":
				encoder = zlib.NewWriter(&b)
			case "br":
				encoder = brotli.NewWriter(&b)
			}
			io.WriteString(encoder, body)
			if err := encoder.Close(); err != nil {
				t.Fatal(err)
			}
			for _, delta := range []int{-1, 0, 1} {
				decoded := newDecodedBody(io.NopCloser(bytes.NewReader(b.Bytes())), encoding, int64(b.Len()+delta))
				data, err := io.ReadAll(decoded)
				decoded.Close()
				if (err != nil) != (delta < 0) || err == nil && string(data) != body {
					t.Fatalf("encoded budget delta %d: %q, %v", delta, data, err)
				}
			}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "HEAD" || r.Header.Get("Range") != "" {
					if value := r.Header.Get("Accept-Encoding"); value != "" && value != "identity" {
						t.Error(value)
					}
					return
				}
				if r.Header.Get("Accept-Encoding") != "gzip, deflate, br" {
					t.Error(r.Header)
				}
				w.Header().Set("Content-Encoding", encoding)
				w.Header().Set("Content-Type", "text/html")
				if r.URL.Path == "/bad" {
					w.Write(b.Bytes()[:2])
					return
				}
				w.Write(b.Bytes())
			}))
			defer srv.Close()
			c := testClient(srv)
			doc, err := c.Fetch(srv.URL)
			if err != nil || string(doc.Body) != body || doc.Navigation.EncodedSize != b.Len() {
				t.Fatal(err, doc.Navigation)
			}
			resources := c.Resources(doc.URL)
			defer resources.Close()
			if got := resources.Fetch(t.Context(), "GET", doc.URL); got == nil || string(got.Body) != body {
				t.Fatal("script fetch decode failed")
			}
			resources.Fetch(t.Context(), "HEAD", doc.URL)
			resources.Send(t.Context(), "GET", doc.URL, [][2]string{{"Range", "bytes=0-1"}}, nil)
			if _, err = c.Fetch(srv.URL + "/bad"); err == nil {
				t.Fatal("accepted truncated stream")
			}
			c.maxBodyBytes = 5
			if _, err = c.Fetch(srv.URL); err == nil {
				t.Fatal("decoded limit ignored")
			}
		})
	}
}

func TestUpgradeBeforePolicyAndRedirect(t *testing.T) {
	origin, _ := url.Parse("https://example.org/")
	c := New()
	r := c.Resources(origin)
	defer r.Close()
	calls := 0
	r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Scheme != "https" || req.URL.Host != "example.org" {
			t.Fatal(req.URL)
		}
		resp := &http.Response{Request: req, StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok"))}
		if calls == 1 {
			resp.StatusCode = 302
			resp.Header.Set("Location", "http://example.org:80/next")
		}
		return resp, nil
	})
	u, _ := url.Parse("http://example.org:80/start")
	if r.Fetch(t.Context(), "GET", u) != nil || calls != 0 {
		t.Fatal("upgraded without a policy")
	}
	r.Policies = csp.Parse([]string{"connect-src 'none'; upgrade-insecure-requests"})
	if r.Fetch(t.Context(), "GET", u) != nil || calls != 0 {
		t.Fatal("bypassed connect-src")
	}
	r.Policies = csp.Parse([]string{"connect-src 'self'; upgrade-insecure-requests"})
	if got := r.Fetch(t.Context(), "GET", u); got == nil || got.URL != "https://example.org/next" || calls != 2 || u.Scheme != "http" {
		t.Fatalf("%+v calls=%d input=%v", got, calls, u)
	}
}
