package client

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDocumentTiming(t *testing.T) {
	page := "<title>page</title>" + strings.Repeat("<p>text", 500)
	const wait = 20 * time.Millisecond
	var sent int
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/from":
			time.Sleep(wait)
			http.Redirect(w, r, "/page", http.StatusFound)
			return
		case "/etag":
			w.Header().Set("ETag", `"1"`)
			if r.Header.Get("If-None-Match") != "" {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		case "/kept":
			w.Header().Set("Cache-Control", "max-age=60")
		}
		time.Sleep(wait)
		w.Header().Set("Content-Type", "text/html")
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			t.Error("gzip was not asked for")
		}
		w.Header().Set("Content-Encoding", "gzip")
		var body strings.Builder
		z := gzip.NewWriter(&body)
		io.WriteString(z, page)
		z.Close()
		sent = body.Len()
		io.WriteString(w, body.String())
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	c := testClient(srv)
	c.SetCache(true, false)

	for _, tt := range []struct {
		path             string
		redirects        int
		opened, network  bool
		transfer, status int
	}{
		{"/page", 0, true, true, 300, 200},
		{"/page", 0, false, true, 300, 200},
		{"/from", 1, false, true, 300, 200},
		{"/etag", 0, false, true, 300, 200},
		{"/kept", 0, false, true, 300, 200},
		{"/kept", 0, false, false, 0, 200},
	} {
		doc, err := c.Fetch(srv.URL + tt.path)
		if err != nil {
			t.Fatal(tt.path, err)
		}
		n := doc.Navigation
		got := fmt.Sprintf("%s %+v", tt.path, n)
		steps := []int64{0, n.RedirectEnd, n.FetchStart, n.DomainLookupStart, n.DomainLookupEnd, n.ConnectStart, n.SecureConnectionStart, n.ConnectEnd, n.RequestStart, n.ResponseStart, n.ResponseEnd}
		if !slices.IsSorted(steps) {
			t.Error("out of order:", got)
		}
		if n.BodySize != len(page) || string(doc.Body) != page || n.Status != tt.status || !n.Secure || n.RedirectCount != tt.redirects {
			t.Error("response:", got)
		}
		if tt.redirects > 0 && n.FetchStart < wait.Milliseconds() {
			t.Error("the redirect took no time:", got)
		}
		if !tt.opened && n.ConnectEnd != n.FetchStart {
			t.Error("connected again:", got)
		}
		if !tt.network {
			if n.TransferSize != 0 || n.EncodedSize != len(page) || n.Protocol != "" {
				t.Error("cached:", got)
			}
			continue
		}
		if n.EncodedSize != sent || n.TransferSize != sent+tt.transfer || n.Protocol != "h2" || n.ResponseStart-n.RequestStart < wait.Milliseconds()-1 {
			t.Error("network:", sent, got)
		}
	}
	doc, err := c.Fetch(srv.URL + "/etag")
	if n := doc.Navigation; err != nil || n.TransferSize != 300 || n.EncodedSize != len(page) || string(doc.Body) != page {
		t.Error("validated:", err, n)
	}
}

// A page isn't told of the redirects of another origin.
func TestDocumentTimingAway(t *testing.T) {
	timer := newPageTimer()
	from, _ := http.NewRequest("GET", "https://example.com/", nil)
	to, _ := http.NewRequest("GET", "http://localhost/", nil)
	timer.redirected(to, []*http.Request{from})
	timer.redirected(to, []*http.Request{from, to})
	n := timer.finish(&http.Response{Request: to, Proto: "HTTP/1.1", ProtoMajor: 1}, 7)
	if n.RedirectCount != 0 || n.RedirectEnd != 0 || n.Secure || n.Protocol != "http/1.1" {
		t.Errorf("%+v", n)
	}
}

type decoderSource struct {
	*strings.Reader
	closes int
}

func (s *decoderSource) Close() error { s.closes++; return nil }

func TestDecoderLifecycle(t *testing.T) {
	for _, encoding := range []string{"gzip", "deflate", "br"} {
		t.Run(encoding, func(t *testing.T) {
			for _, read := range []bool{false, true} {
				src := &decoderSource{Reader: strings.NewReader("\x1f")}
				b := newDecodedBody(src, encoding, 127)
				if read {
					_, err := io.ReadAll(b)
					if err == nil {
						t.Fatal("accepted incomplete stream")
					}
					if _, again := b.Read(make([]byte, 1)); again != err {
						t.Fatalf("read after failure returned %v, want %v", again, err)
					}
				}
				b.Close()
				b.Close()
				if src.closes != 1 || !read && src.Len() != 1 {
					t.Fatalf("closes=%d remaining=%d", src.closes, src.Len())
				}
				if _, err := b.Read(make([]byte, 1)); err != io.ErrClosedPipe {
					t.Fatalf("read after close: %v", err)
				}
			}
		})
	}
}
