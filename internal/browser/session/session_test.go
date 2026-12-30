package session

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/elsebrowser/else/internal/network/client"
)

func TestSession(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("/start", http.RedirectHandler("/docs/page", http.StatusFound))
	mux.HandleFunc("/docs/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>First</title><a href="next">Next</a>`)
	})
	mux.HandleFunc("/plain", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "<b>literal</b>\r\n  text")
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	c := client.New()
	s, other := New(c), New(c)
	ctx := context.Background()
	if s.Page() != nil {
		t.Fatal("new session already has a page")
	}
	if err := s.Open(ctx, server.URL+"/start"); err != nil {
		t.Fatal(err)
	}
	first := s.Page()
	if first.Title != "First" || first.DOM == nil || first.URL.Path != "/docs/page" || first.Body[0].Links[0].URL.Path != "/docs/next" {
		t.Fatalf("unexpected page: %+v", first)
	}
	if err := s.Open(ctx, server.URL+"/missing"); err == nil || s.Page() != first {
		t.Fatal("failed navigation did not preserve page")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Open(cancelled, server.URL+"/plain"); !errors.Is(err, context.Canceled) || s.Page() != first {
		t.Fatal("cancelled navigation did not preserve page")
	}
	if err := s.Open(ctx, server.URL+"/plain"); err != nil {
		t.Fatal(err)
	}
	p := s.Page()
	if p == first || p.DOM != nil || !p.Body[0].Preformatted || p.Body[0].Text != "<b>literal</b>\n  text" || p.URL.Path != "/plain" {
		t.Fatalf("unexpected plain text: %+v", p)
	}
	if other.Page() != nil || first.Title != "First" {
		t.Fatal("navigation changed another session or a previous page")
	}
}

func TestFollow(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<base href="/docs/"><a href="next">Next</a><a href="mailto:ignore">Mail</a>`)
	})
	mux.HandleFunc("/docs/next", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<title>Next</title>")
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	s := New(client.New())
	ctx := context.Background()
	if err := s.Open(ctx, server.URL+"/start"); err != nil {
		t.Fatal(err)
	}
	page := s.Page()
	links := page.Body[0].Links
	if len(links) != 2 {
		t.Fatalf("got %d links", len(links))
	}
	if err := s.Follow(ctx, links[1]); err == nil || s.Page() != page {
		t.Fatal("unsupported link changed page")
	}
	if err := s.Follow(ctx, links[0]); err != nil || s.Page().Title != "Next" {
		t.Fatalf("following link: %v", err)
	}
}

func TestMetaRefresh(t *testing.T) {
	mux := http.NewServeMux()
	page := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, body)
		})
	}
	page("/app", `<head><noscript><meta http-equiv="refresh" content="0; url=&quot;/plain?q=a%20b&quot;"><style>body{display:none}</style></noscript></head>`)
	page("/plain", `<title>Plain</title>`)
	page("/later", `<title>Later</title><meta http-equiv="Refresh" content="5;URL=/plain">`)
	page("/loop", `<title>Loop</title><meta http-equiv="refresh" content="0;URL=/loop2">`)
	page("/loop2", `<title>Loop</title><meta http-equiv="refresh" content="0,/loop">`)
	server := httptest.NewServer(mux)
	defer server.Close()
	s := New(client.New())
	ctx := context.Background()
	if err := s.Open(ctx, server.URL+"/app"); err != nil || s.Page().Title != "Plain" || s.Page().URL.RequestURI() != "/plain?q=a%20b" {
		t.Fatalf("no-script refresh: %v, at %v", err, s.Page().URL)
	}
	if err := s.Open(ctx, server.URL+"/later"); err != nil || s.Page().Title != "Later" {
		t.Fatalf("followed a refresh that waits: %v", err)
	}
	if err := s.Open(ctx, server.URL+"/loop"); err != nil || s.Page().Title != "Loop" {
		t.Fatalf("refresh loop: %v", err)
	}
}
